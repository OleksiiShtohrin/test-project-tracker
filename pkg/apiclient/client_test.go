package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewClientInvalidBaseURL(t *testing.T) {
	badURLs := []string{"", "not-a-url", "ftp://localhost:8080", "http://", "://bad"}
	for _, raw := range badURLs {
		t.Run(raw, func(t *testing.T) {
			if _, err := New(raw, time.Second); err == nil {
				t.Errorf("New(%q) expected error, got nil", raw)
			}
		})
	}
}

func TestClientAllOperationsAndAPIErrors(t *testing.T) {
	const userID = "11111111-1111-1111-1111-111111111111"
	const sampleUserJSON = `{"id":"11111111-1111-1111-1111-111111111111","username":"ana","email":"ana@example.com","displayName":"Ana","registeredAt":"2026-12-19T00:00:00Z","updatedAt":"2026-12-19T00:01:00Z"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","database":"ok","time":"2026-12-19T00:00:00Z"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/registrations":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(sampleUserJSON))
		case r.Method == http.MethodGet && r.URL.Path == "/users":
			if r.URL.Query().Get("limit") == "-1" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":"BAD_REQUEST","message":"invalid limit","requestId":"11111111-1111-1111-1111-111111111111","details":[]}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[` + sampleUserJSON + `],"limit":10,"offset":0,"total":1}`))
		case r.Method == http.MethodHead && r.URL.Path == "/users":
			w.Header().Set("X-Total-Count", "7")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodOptions && r.URL.Path == "/users":
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/users/"+userID:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(sampleUserJSON))
		case r.Method == http.MethodPut && r.URL.Path == "/users/"+userID:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(sampleUserJSON))
		case r.Method == http.MethodPatch && r.URL.Path == "/users/"+userID:
			if r.Header.Get("Content-Type") != "application/merge-patch+json" {
				t.Errorf("PATCH Content-Type = %q, want application/merge-patch+json", r.Header.Get("Content-Type"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(sampleUserJSON))
		case r.Method == http.MethodDelete && r.URL.Path == "/users/"+userID:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"code":"VALIDATION_ERROR","message":"Input validation failed","requestId":"11111111-1111-1111-1111-111111111111","details":[{"field":"email","message":"must be a valid email address"}]}`))
		}
	}))
	defer srv.Close()

	client, err := New(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	ctx := context.Background()

	if h, err := client.Health(ctx); err != nil || h.Status != "ok" {
		t.Fatalf("Health() = (%+v, %v)", h, err)
	}
	if u, err := client.Register(ctx, RegisterRequest{"ana", "ana@example.com", "Ana"}); err != nil || u.ID != userID {
		t.Fatalf("Register() = (%+v, %v)", u, err)
	}
	if list, err := client.ListUsers(ctx, 10, 0); err != nil || list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("ListUsers() = (%+v, %v)", list, err)
	}
	if _, err := client.ListUsers(ctx, -1, -5); err == nil {
		t.Fatalf("ListUsers(-1, -5) expected 400 error, got nil")
	}
	if total, err := client.HeadUsers(ctx); err != nil || total != 7 {
		t.Fatalf("HeadUsers() = (%d, %v)", total, err)
	}
	if allow, err := client.OptionsUsers(ctx); err != nil || allow != "GET, HEAD, OPTIONS" {
		t.Fatalf("OptionsUsers() = (%q, %v)", allow, err)
	}
	if u, err := client.GetUser(ctx, userID); err != nil || u.Username != "ana" {
		t.Fatalf("GetUser() = (%+v, %v)", u, err)
	}
	if u, err := client.ReplaceUser(ctx, userID, RegisterRequest{"ana", "ana@example.com", "Ana"}); err != nil || u.ID != userID {
		t.Fatalf("ReplaceUser() = (%+v, %v)", u, err)
	}
	newName := "Ana"
	if u, err := client.PatchUser(ctx, userID, PatchRequest{DisplayName: &newName}); err != nil || u.ID != userID {
		t.Fatalf("PatchUser() = (%+v, %v)", u, err)
	}
	if err := client.DeleteUser(ctx, userID); err != nil {
		t.Fatalf("DeleteUser() error = %v", err)
	}

	// Verify APIError includes field-level details in Error() output.
	_, err = client.GetUser(ctx, "22222222-2222-2222-2222-222222222222")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 APIError, got %v", err)
	}
	if !strings.Contains(apiErr.Error(), "email: must be a valid email address") {
		t.Errorf("APIError.Error() = %q, expected field details", apiErr.Error())
	}
}
