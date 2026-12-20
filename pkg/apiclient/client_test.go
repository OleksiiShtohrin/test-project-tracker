package apiclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

func TestClientRequestsAndAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/users":
			w.Header().Set("X-Total-Count", "7")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodOptions && r.URL.Path == "/users":
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/users/11111111-1111-1111-1111-111111111111":
			if r.Header.Get("Content-Type") != "application/merge-patch+json" {
				t.Errorf("PATCH Content-Type = %q, want application/merge-patch+json", r.Header.Get("Content-Type"))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"11111111-1111-1111-1111-111111111111","username":"ana","email":"ana@example.com","displayName":"Ana New","registeredAt":"2026-12-19T00:00:00Z","updatedAt":"2026-12-19T00:01:00Z"}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"USER_NOT_FOUND","message":"User not found","requestId":"11111111-1111-1111-1111-111111111111","details":[]}`))
		}
	}))
	defer srv.Close()

	client, err := New(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	total, err := client.HeadUsers(context.Background())
	if err != nil || total != 7 {
		t.Fatalf("HeadUsers() = (%d, %v), want (7, nil)", total, err)
	}

	allow, err := client.OptionsUsers(context.Background())
	if err != nil || allow != "GET, HEAD, OPTIONS" {
		t.Fatalf("OptionsUsers() = (%q, %v), want (GET, HEAD, OPTIONS, nil)", allow, err)
	}

	newName := "Ana New"
	patched, err := client.PatchUser(context.Background(), "11111111-1111-1111-1111-111111111111", PatchRequest{DisplayName: &newName})
	if err != nil || patched.DisplayName != "Ana New" {
		t.Fatalf("PatchUser() = (%+v, %v)", patched, err)
	}

	_, err = client.GetUser(context.Background(), "22222222-2222-2222-2222-222222222222")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || apiErr.Code != "USER_NOT_FOUND" {
		t.Fatalf("GetUser() err = %v, want 404 USER_NOT_FOUND", err)
	}
}
