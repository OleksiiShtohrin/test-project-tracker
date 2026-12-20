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
			if _, err := New(raw, "", time.Second); err == nil {
				t.Errorf("New(%q) expected error, got nil", raw)
			}
		})
	}
}

func TestClientAuthHeaderAndAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-jwt-token" {
			t.Errorf("Authorization = %q, want Bearer test-jwt-token", r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodHead && r.URL.Path == "/users" {
			w.Header().Set("X-Total-Count", "7")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"USER_NOT_FOUND","message":"User not found","requestId":"11111111-1111-1111-1111-111111111111","details":[]}`))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "test-jwt-token", 5*time.Second)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	total, err := client.HeadUsers(context.Background())
	if err != nil || total != 7 {
		t.Fatalf("HeadUsers() = (%d, %v), want (7, nil)", total, err)
	}

	_, err = client.GetUser(context.Background(), "11111111-1111-1111-1111-111111111111")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || apiErr.Code != "USER_NOT_FOUND" {
		t.Fatalf("GetUser() err = %v, want 404 USER_NOT_FOUND", err)
	}
}