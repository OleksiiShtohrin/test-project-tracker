package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/service"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// Handler exposes the HTTP/JSON API defined in api/openapi.yaml.
type Handler struct {
	svc     *service.UserService
	logger  *slog.Logger
	timeout time.Duration
}

// NewHandler constructs the root HTTP handler with routes and middleware.
func NewHandler(svc *service.UserService, logger *slog.Logger, timeout time.Duration) http.Handler {
	h := &Handler{
		svc:     svc,
		logger:  logger,
		timeout: timeout,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.getHealth)
	mux.HandleFunc("POST /registrations", h.registerUser)
	mux.HandleFunc("GET /users", h.listUsers)
	mux.HandleFunc("HEAD /users", h.headUsers)
	mux.HandleFunc("OPTIONS /users", h.optionsUsers)
	mux.HandleFunc("GET /users/{userId}", h.getUser)
	mux.HandleFunc("PUT /users/{userId}", h.replaceUser)
	mux.HandleFunc("PATCH /users/{userId}", h.patchUser)
	mux.HandleFunc("DELETE /users/{userId}", h.deleteUser)

	// Wrap routes in middleware (outermost runs first).
	var root http.Handler = mux
	root = timeoutMiddleware(timeout)(root)
	root = recoverMiddleware(logger)(root)
	root = loggingMiddleware(logger)(root)
	root = requestIDMiddleware(root)
	return root
}

// --- DTOs matching api/openapi.yaml ---

type userRegistrationRequest struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type userListResponse struct {
	Items  []domain.User `json:"items"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
	Total  int           `json:"total"`
}

type healthResponse struct {
	Status   string    `json:"status"`
	Database string    `json:"database"`
	Time     time.Time `json:"time"`
}

type errorResponse struct {
	Code      string           `json:"code"`
	Message   string           `json:"message"`
	RequestID string           `json:"requestId"`
	Details   []map[string]any `json:"details"`
}

// --- Route Handlers ---

func (h *Handler) getHealth(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Health(r.Context()); err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{
		Status:   "ok",
		Database: "ok",
		Time:     time.Now().UTC(),
	})
}

func (h *Handler) registerUser(w http.ResponseWriter, r *http.Request) {
	if !hasMediaType(r, "application/json") {
		writeError(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json", nil)
		return
	}

	var req userRegistrationRequest
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error(), nil)
		return
	}

	user, err := h.svc.Register(r.Context(), service.RegisterInput{
		Username:    req.Username,
		Email:       req.Email,
		DisplayName: req.DisplayName,
	})
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}

	w.Header().Set("Location", "/users/"+user.ID)
	writeJSON(w, http.StatusCreated, user)
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := parsePagination(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error(), nil)
		return
	}

	items, total, err := h.svc.List(r.Context(), domain.UserFilter{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	if items == nil {
		items = make([]domain.User, 0)
	}

	writeJSON(w, http.StatusOK, userListResponse{
		Items:  items,
		Limit:  limit,
		Offset: offset,
		Total:  total,
	})
}

func (h *Handler) headUsers(w http.ResponseWriter, r *http.Request) {
	total, err := h.svc.Count(r.Context())
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) optionsUsers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", "GET, HEAD, OPTIONS")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r)
	if !ok {
		return
	}

	user, err := h.svc.GetByID(r.Context(), id)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) replaceUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r)
	if !ok {
		return
	}
	if !hasMediaType(r, "application/json") {
		writeError(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json", nil)
		return
	}

	var req userRegistrationRequest
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error(), nil)
		return
	}

	user, err := h.svc.Replace(r.Context(), id, service.RegisterInput{
		Username:    req.Username,
		Email:       req.Email,
		DisplayName: req.DisplayName,
	})
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) patchUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r)
	if !ok {
		return
	}
	if !hasMediaType(r, "application/json", "application/merge-patch+json") {
		writeError(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json or application/merge-patch+json", nil)
		return
	}

	patch, err := decodeStrictPatch(w, r)
	if err != nil {
		var valErr *domain.ValidationError
		if errors.As(err, &valErr) {
			h.writeDomainError(w, r, err)
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error(), nil)
		return
	}

	user, err := h.svc.Patch(r.Context(), id, patch)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r)
	if !ok {
		return
	}

	if err := h.svc.Delete(r.Context(), id); err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Helpers ---

func parseUUIDParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("userId")
	if _, err := uuid.Parse(id); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_USER_ID", "userId must be a valid UUID", nil)
		return "", false
	}
	return id, true
}

func parsePagination(r *http.Request) (int, int, error) {
	limit := 20
	offset := 0

	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			return 0, 0, errors.New("limit must be an integer between 1 and 100")
		}
		limit = v
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return 0, 0, errors.New("offset must be an integer >= 0")
		}
		offset = v
	}
	return limit, offset, nil
}

func hasMediaType(r *http.Request, allowed ...string) bool {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	for _, a := range allowed {
		if mediaType == a {
			return true
		}
	}
	return false
}

func readSingleJSONObject(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)

	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("request body must not be empty")
		}
		return nil, fmt.Errorf("invalid JSON payload: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("request body must contain a single JSON object")
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("request body must be a JSON object")
	}
	return trimmed, nil
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	raw, err := readSingleJSONObject(w, r)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON payload: %w", err)
	}
	return nil
}

func decodeStrictPatch(w http.ResponseWriter, r *http.Request) (domain.UserPatch, error) {
	raw, err := readSingleJSONObject(w, r)
	if err != nil {
		return domain.UserPatch{}, err
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return domain.UserPatch{}, fmt.Errorf("invalid JSON payload: %w", err)
	}

	var patch domain.UserPatch
	var nullErrs []domain.FieldError

	for key, val := range fields {
		switch key {
		case "username", "email", "displayName":
		default:
			return domain.UserPatch{}, fmt.Errorf("unknown field %q", key)
		}

		if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			nullErrs = append(nullErrs, domain.FieldError{
				Field:   key,
				Message: "must not be null",
			})
			continue
		}

		var s string
		if err := json.Unmarshal(val, &s); err != nil {
			return domain.UserPatch{}, fmt.Errorf("field %q must be a string", key)
		}
		switch key {
		case "username":
			patch.Username = &s
		case "email":
			patch.Email = &s
		case "displayName":
			patch.DisplayName = &s
		}
	}

	if len(nullErrs) > 0 {
		return domain.UserPatch{}, &domain.ValidationError{Fields: nullErrs}
	}
	return patch, nil
}

func (h *Handler) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *domain.ValidationError
	if errors.As(err, &valErr) {
		details := make([]map[string]any, 0, len(valErr.Fields))
		for _, f := range valErr.Fields {
			details = append(details, map[string]any{
				"field":   f.Field,
				"message": f.Message,
			})
		}
		writeError(w, r, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Input validation failed", details)
		return
	}

	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "USER_NOT_FOUND", "User not found", nil)
	case errors.Is(err, domain.ErrConflict):
		writeError(w, r, http.StatusConflict, "CONFLICT", "Username or email already exists", nil)
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, r, http.StatusUnauthorized, "INVALID_TOKEN", "Missing, expired, or invalid JWT token", nil)
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "FORBIDDEN", "Operation not allowed for another user", nil)
	case errors.Is(err, domain.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		h.logger.Error("persistence unavailable",
			slog.String("request_id", RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		writeError(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Persistence service is unavailable", nil)
	default:
		h.logger.Error("internal error",
			slog.String("request_id", RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details []map[string]any) {
	if details == nil {
		details = make([]map[string]any, 0)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(errorResponse{
		Code:      code,
		Message:   message,
		RequestID: RequestIDFromContext(r.Context()),
		Details:   details,
	})
}