package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// User mirrors the OpenAPI User schema.
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"displayName"`
	RegisteredAt time.Time `json:"registeredAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// RegisterRequest is used for POST /registrations and PUT /users/{userId}.
type RegisterRequest struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

// PatchRequest is used for PATCH /users/{userId}. Nil fields are omitted.
type PatchRequest struct {
	Username    *string `json:"username,omitempty"`
	Email       *string `json:"email,omitempty"`
	DisplayName *string `json:"displayName,omitempty"`
}

// UserListResponse mirrors the OpenAPI UserListResponse schema.
type UserListResponse struct {
	Items  []User `json:"items"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
	Total  int    `json:"total"`
}

// HealthResponse mirrors the OpenAPI HealthResponse schema.
type HealthResponse struct {
	Status   string    `json:"status"`
	Database string    `json:"database"`
	Time     time.Time `json:"time"`
}

// APIError represents an HTTP error response returned by the server.
type APIError struct {
	StatusCode int              `json:"-"`
	Code       string           `json:"code"`
	Message    string           `json:"message"`
	RequestID  string           `json:"requestId"`
	Details    []map[string]any `json:"details"`
}

func (e *APIError) Error() string {
	base := fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
	if e.Code != "" {
		base = fmt.Sprintf("HTTP %d (%s): %s [requestId=%s]", e.StatusCode, e.Code, e.Message, e.RequestID)
	}
	if len(e.Details) == 0 {
		return base
	}
	parts := make([]string, 0, len(e.Details))
	for _, d := range e.Details {
		if field, ok := d["field"]; ok {
			if msg, ok := d["message"]; ok {
				parts = append(parts, fmt.Sprintf("%v: %v", field, msg))
				continue
			}
		}
		if raw, err := json.Marshal(d); err == nil {
			parts = append(parts, string(raw))
		}
	}
	return fmt.Sprintf("%s details=[%s]", base, strings.Join(parts, "; "))
}

// Client communicates exclusively with the presence server via HTTP/JSON.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// New validates baseURL and creates a new API client.
func New(baseURL string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid baseURL %q: must be a valid http(s) URL", baseURL)
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		baseURL: strings.TrimRight(u.String(), "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

func (c *Client) Health(ctx context.Context) (HealthResponse, error) {
	var res HealthResponse
	if err := c.doJSON(ctx, http.MethodGet, "/health", "", nil, &res); err != nil {
		return HealthResponse{}, err
	}
	return res, nil
}

func (c *Client) Register(ctx context.Context, input RegisterRequest) (User, error) {
	var user User
	if err := c.doJSON(ctx, http.MethodPost, "/registrations", "application/json", input, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (c *Client) ListUsers(ctx context.Context, limit, offset int) (UserListResponse, error) {
	q := url.Values{}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset != 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	path := "/users"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}

	var res UserListResponse
	if err := c.doJSON(ctx, http.MethodGet, path, "", nil, &res); err != nil {
		return UserListResponse{}, err
	}
	return res, nil
}

func (c *Client) HeadUsers(ctx context.Context) (int, error) {
	resp, err := c.doRaw(ctx, http.MethodHead, "/users", "", nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return 0, parseAPIError(resp)
	}
	raw := resp.Header.Get("X-Total-Count")
	total, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid X-Total-Count header %q: %w", raw, err)
	}
	return total, nil
}

func (c *Client) OptionsUsers(ctx context.Context) (string, error) {
	resp, err := c.doRaw(ctx, http.MethodOptions, "/users", "", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return "", parseAPIError(resp)
	}
	return resp.Header.Get("Allow"), nil
}

func (c *Client) GetUser(ctx context.Context, userID string) (User, error) {
	var user User
	path := "/users/" + url.PathEscape(userID)
	if err := c.doJSON(ctx, http.MethodGet, path, "", nil, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (c *Client) ReplaceUser(ctx context.Context, userID string, input RegisterRequest) (User, error) {
	var user User
	path := "/users/" + url.PathEscape(userID)
	if err := c.doJSON(ctx, http.MethodPut, path, "application/json", input, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (c *Client) PatchUser(ctx context.Context, userID string, patch PatchRequest) (User, error) {
	var user User
	path := "/users/" + url.PathEscape(userID)
	if err := c.doJSON(ctx, http.MethodPatch, path, "application/merge-patch+json", patch, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (c *Client) DeleteUser(ctx context.Context, userID string) error {
	path := "/users/" + url.PathEscape(userID)
	return c.doJSON(ctx, http.MethodDelete, path, "", nil, nil)
}

func (c *Client) doRaw(ctx context.Context, method, path, contentType string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	return resp, nil
}

func (c *Client) doJSON(ctx context.Context, method, path, contentType string, body any, out any) error {
	resp, err := c.doRaw(ctx, method, path, contentType, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return parseAPIError(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func parseAPIError(resp *http.Response) error {
	apiErr := &APIError{
		StatusCode: resp.StatusCode,
		Message:    http.StatusText(resp.StatusCode),
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || len(data) == 0 {
		return apiErr
	}
	_ = json.Unmarshal(data, apiErr)
	apiErr.StatusCode = resp.StatusCode
	return apiErr
}
