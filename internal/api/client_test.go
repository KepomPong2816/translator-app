package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientTranslateSuccessAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/translate" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"original_text":   "Hello world",
				"translated_text": "Halo dunia",
				"cached":          true,
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL, Token: "test-token", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	res, err := client.Translate(context.Background(), "Hello world", "id", "en")
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if res.TranslatedText != "Halo dunia" || !res.Cached {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestClientTranslateErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, want: ErrUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, want: ErrRateLimited},
		{name: "upstream", status: http.StatusBadGateway, want: ErrUpstream},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"success":false,"error":{"message":"boom"}}`))
			}))
			defer srv.Close()

			client, _ := NewClient(Config{BaseURL: srv.URL, Token: "tok", Timeout: time.Second})
			_, err := client.Translate(context.Background(), "Hi", "id", "")
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

func TestClientTranslateNetworkTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client, _ := NewClient(Config{BaseURL: srv.URL, Token: "tok", Timeout: 30 * time.Millisecond})
	_, err := client.Translate(context.Background(), "Hi", "id", "")
	if !errors.Is(err, ErrNetwork) {
		t.Fatalf("expected ErrNetwork on timeout, got %v", err)
	}
}

func TestLoginSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/login" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["email"] != "demo@example.com" || body["password"] != "password" {
			t.Fatalf("unexpected credentials payload: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"token": "api-token-123",
				"user": map[string]any{
					"id":    1,
					"name":  "Demo User",
					"email": "demo@example.com",
				},
			},
		})
	}))
	defer srv.Close()

	res, err := Login(context.Background(), srv.URL, "demo@example.com", "password", "desktop-client", 2*time.Second)
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if res.Token != "api-token-123" || res.User.Email != "demo@example.com" {
		t.Fatalf("unexpected login result: %+v", res)
	}
}

func TestLoginInvalidCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"success":false,"error":{"message":"Invalid credentials."}}`))
	}))
	defer srv.Close()

	_, err := Login(context.Background(), srv.URL, "demo@example.com", "wrong", "", time.Second)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestLoginTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_, err := Login(context.Background(), srv.URL, "demo@example.com", "password", "", 30*time.Millisecond)
	if !errors.Is(err, ErrNetwork) {
		t.Fatalf("expected ErrNetwork on login timeout, got %v", err)
	}
}

func TestLogoutSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/logout" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			t.Fatalf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"message":"Logged out successfully."}}`))
	}))
	defer srv.Close()

	if err := Logout(context.Background(), srv.URL, "tok-123", 2*time.Second); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
}

func TestLogoutAlreadyUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	if err := Logout(context.Background(), srv.URL, "expired-tok", time.Second); err != nil {
		t.Fatalf("expected nil on 401 logout, got %v", err)
	}
}
