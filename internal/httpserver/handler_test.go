package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/repository"
	"github.com/OleksiiShtohrin/test-project-tracker/internal/service"
)

func setupTestServer(t *testing.T) (http.Handler, *repository.SQLiteUserRepository) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "http_test.db")
	repo, err := repository.NewSQLiteUserRepository(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteUserRepository() error: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := service.NewUserService(repo)
	return NewHandler(svc, logger, 5*time.Second), repo
}

func TestFullUserLifecycleHTTP(t *testing.T) {
	h, _ := setupTestServer(t)

	// 1. GET /health -> 200 OK
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", rec.Code)
	}

	// 2. POST /registrations -> 201 Created + Location header
	body := `{"username":"ana.garcia","email":"ana@example.com","displayName":"Ana García"}`
	req := httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /registrations = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var created domain.User
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode created user: %v", err)
	}
	if rec.Header().Get("Location") != "/users/"+created.ID {
		t.Errorf("Location = %q, want %q", rec.Header().Get("Location"), "/users/"+created.ID)
	}

	// 3. Duplicate POST -> 409 Conflict
	req = httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate POST = %d, want 409", rec.Code)
	}

	// 4. HEAD /users -> 200 OK, X-Total-Count: 1, empty body
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/users", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Total-Count") != "1" || rec.Body.Len() != 0 {
		t.Errorf("HEAD /users = code:%d count:%q bodyLen:%d", rec.Code, rec.Header().Get("X-Total-Count"), rec.Body.Len())
	}

	// 5. OPTIONS /users -> 204 No Content + Allow header
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, "/users", nil))
	if rec.Code != http.StatusNoContent || rec.Header().Get("Allow") != "GET, HEAD, OPTIONS" {
		t.Errorf("OPTIONS /users = code:%d allow:%q", rec.Code, rec.Header().Get("Allow"))
	}

	// 6. GET /users/{id} -> 200 OK with full user fields
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/"+created.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users/{id} = %d, want 200", rec.Code)
	}
	var fetched domain.User
	if err := json.NewDecoder(rec.Body).Decode(&fetched); err != nil {
		t.Fatalf("decode GET user: %v", err)
	}
	if fetched.ID != created.ID || fetched.Username != "ana.garcia" || fetched.Email != "ana@example.com" {
		t.Errorf("GET /users/{id} = %+v", fetched)
	}

	// 7. PATCH /users/{id} with application/merge-patch+json -> 200 OK
	req = httptest.NewRequest(http.MethodPatch, "/users/"+created.ID, bytes.NewBufferString(`{"displayName":"Ana G."}`))
	req.Header.Set("Content-Type", "application/merge-patch+json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var patched domain.User
	if err := json.NewDecoder(rec.Body).Decode(&patched); err != nil {
		t.Fatalf("decode PATCH user: %v", err)
	}
	if patched.DisplayName != "Ana G." || patched.Username != "ana.garcia" || !patched.RegisteredAt.Equal(created.RegisteredAt) {
		t.Errorf("PATCH body = %+v", patched)
	}

	// 8. PUT /users/{id} -> 200 OK
	req = httptest.NewRequest(http.MethodPut, "/users/"+created.ID, bytes.NewBufferString(`{"username":"ana.new","email":"ana.new@example.com","displayName":"Ana New"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var replaced domain.User
	if err := json.NewDecoder(rec.Body).Decode(&replaced); err != nil {
		t.Fatalf("decode PUT user: %v", err)
	}
	if replaced.Username != "ana.new" || replaced.Email != "ana.new@example.com" || replaced.DisplayName != "Ana New" || !replaced.RegisteredAt.Equal(created.RegisteredAt) {
		t.Errorf("PUT body = %+v", replaced)
	}

	// 9. DELETE /users/{id} -> 204 No Content, then GET -> 404 Not Found
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/users/"+created.ID, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d, want 204", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/"+created.ID, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET after DELETE = %d, want 404", rec.Code)
	}
}

func TestHTTPErrorCasesAndDBOutage503(t *testing.T) {
	h, repo := setupTestServer(t)

	// 415 Unsupported Media Type
	req := httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain POST = %d, want 415", rec.Code)
	}

	// 400 Bad Request (malformed JSON)
	req = httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(`{bad json`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("malformed JSON = %d, want 400", rec.Code)
	}

	// 422 Unprocessable Entity (valid JSON, invalid data)
	req = httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(`{"username":"x","email":"bad","displayName":""}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid fields = %d, want 422", rec.Code)
	}

	// 503 Service Unavailable (simulate DB failure)
	_ = repo.Close()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("GET /health after DB close = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("GET /users after DB close = %d, want 503", rec.Code)
	}
}

func TestHTTPEdgeCasesTable(t *testing.T) {
	h, _ := setupTestServer(t)

	// Seed one user so we can test PATCH/PUT/GET edge cases on a real UUID.
	seedReq := httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(`{"username":"seed.user","email":"seed@example.com","displayName":"Seed User"}`))
	seedReq.Header.Set("Content-Type", "application/json")
	seedRec := httptest.NewRecorder()
	h.ServeHTTP(seedRec, seedReq)
	var seeded domain.User
	if err := json.NewDecoder(seedRec.Body).Decode(&seeded); err != nil {
		t.Fatalf("decode seeded user: %v", err)
	}

	tests := []struct {
		name        string
		method      string
		target      string
		contentType string
		body        string
		wantStatus  int
	}{
		{name: "invalid UUID on GET", method: http.MethodGet, target: "/users/not-a-uuid", wantStatus: http.StatusBadRequest},
		{name: "unknown JSON field on POST", method: http.MethodPost, target: "/registrations", contentType: "application/json", body: `{"username":"u2","email":"u2@example.com","displayName":"U2","extra":"boom"}`, wantStatus: http.StatusBadRequest},
		{name: "trailing garbage after JSON", method: http.MethodPost, target: "/registrations", contentType: "application/json", body: `{"username":"u2","email":"u2@example.com","displayName":"U2"}{"x":1}`, wantStatus: http.StatusBadRequest},
		{name: "null body on POST", method: http.MethodPost, target: "/registrations", contentType: "application/json", body: `null`, wantStatus: http.StatusBadRequest},
		{name: "PATCH with explicit null field", method: http.MethodPatch, target: "/users/" + seeded.ID, contentType: "application/json", body: `{"username":"valid.new","displayName":null}`, wantStatus: http.StatusUnprocessableEntity},
		{name: "PATCH with wrong field type", method: http.MethodPatch, target: "/users/" + seeded.ID, contentType: "application/json", body: `{"displayName":123}`, wantStatus: http.StatusBadRequest},
		{name: "PATCH with empty object", method: http.MethodPatch, target: "/users/" + seeded.ID, contentType: "application/json", body: `{}`, wantStatus: http.StatusUnprocessableEntity},
		{name: "invalid limit query param", method: http.MethodGet, target: "/users?limit=999", wantStatus: http.StatusBadRequest},
		{name: "negative offset query param", method: http.MethodGet, target: "/users?offset=-1", wantStatus: http.StatusBadRequest},
		{name: "valid pagination query", method: http.MethodGet, target: "/users?limit=1&offset=0", wantStatus: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, bytes.NewBufferString(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Errorf("%s: got status %d (%s), want %d", tc.name, rec.Code, rec.Body.String(), tc.wantStatus)
			}
		})
	}
}

func TestRecoverMiddlewareReturns500(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	panicking := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	h := requestIDMiddleware(loggingMiddleware(logger)(recoverMiddleware(logger)(panicking)))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic recovery status = %d, want 500", rec.Code)
	}
}

func TestHTTPConflictPaginationAndRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "restart_http.db")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	repo1, err := repository.NewSQLiteUserRepository(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open repo1: %v", err)
	}
	h1 := NewHandler(service.NewUserService(repo1), logger, 5*time.Second)

	register := func(h http.Handler, payload string) domain.User {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/registrations", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /registrations = %d (%s), want 201", rec.Code, rec.Body.String())
		}
		var u domain.User
		if err := json.NewDecoder(rec.Body).Decode(&u); err != nil {
			t.Fatalf("decode user: %v", err)
		}
		return u
	}

	u1 := register(h1, `{"username":"first.user","email":"first@example.com","displayName":"First"}`)
	u2 := register(h1, `{"username":"second.user","email":"second@example.com","displayName":"Second"}`)

	// PUT conflict -> 409
	req := httptest.NewRequest(http.MethodPut, "/users/"+u1.ID, bytes.NewBufferString(`{"username":"first.user","email":"second@example.com","displayName":"First"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h1.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("PUT conflict = %d, want 409", rec.Code)
	}

	// PATCH conflict -> 409
	req = httptest.NewRequest(http.MethodPatch, "/users/"+u1.ID, bytes.NewBufferString(`{"username":"second.user"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h1.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("PATCH conflict = %d, want 409", rec.Code)
	}

	// Pagination body check across both pages (deterministic regardless of OS clock granularity).
	fetchPage := func(target string) userListResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		h1.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", target, rec.Code)
		}
		var page userListResponse
		if err := json.NewDecoder(rec.Body).Decode(&page); err != nil {
			t.Fatalf("decode %s: %v", target, err)
		}
		return page
	}

	page1 := fetchPage("/users?limit=1&offset=0")
	page2 := fetchPage("/users?limit=1&offset=1")
	if page1.Total != 2 || page1.Limit != 1 || page1.Offset != 0 || len(page1.Items) != 1 {
		t.Fatalf("page1 = %+v", page1)
	}
	if page2.Total != 2 || page2.Limit != 1 || page2.Offset != 1 || len(page2.Items) != 1 {
		t.Fatalf("page2 = %+v", page2)
	}
	gotIDs := map[string]bool{page1.Items[0].ID: true, page2.Items[0].ID: true}
	if !gotIDs[u1.ID] || !gotIDs[u2.ID] {
		t.Errorf("expected users %s and %s across pages, got %s and %s", u1.ID, u2.ID, page1.Items[0].ID, page2.Items[0].ID)
	}

	// Simulate full server restart with same SQLite file.
	if err := repo1.Close(); err != nil {
		t.Fatalf("close repo1: %v", err)
	}
	repo2, err := repository.NewSQLiteUserRepository(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("reopen repo2: %v", err)
	}
	defer func() { _ = repo2.Close() }()
	h2 := NewHandler(service.NewUserService(repo2), logger, 5*time.Second)

	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users after restart = %d, want 200", rec.Code)
	}
	var afterRestart userListResponse
	if err := json.NewDecoder(rec.Body).Decode(&afterRestart); err != nil {
		t.Fatalf("decode afterRestart: %v", err)
	}
	if afterRestart.Total != 2 || len(afterRestart.Items) != 2 {
		t.Errorf("after restart = %+v, want 2 persisted users", afterRestart)
	}
}
