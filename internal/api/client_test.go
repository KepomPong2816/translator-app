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

func TestClientTranslateQuotaExceeded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"error":{"code":"quota_exceeded","message":"Daily translation quota exceeded."}}`))
	}))
	defer srv.Close()

	client, _ := NewClient(Config{BaseURL: srv.URL, Token: "tok", Timeout: time.Second})
	_, err := client.Translate(context.Background(), "Hi", "id", "")
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}
}

func TestRegisterSuccessAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/register" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["email"] == "taken@example.com" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":"validation_error","message":"The given data was invalid.","fields":{"email":["The email has already been taken."]}}}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"token": "reg-token-456",
				"user": map[string]any{
					"id":    2,
					"name":  body["name"],
					"email": body["email"],
					"plan":  "free",
				},
				"usage": map[string]any{
					"plan":             "free",
					"requests_used":    0,
					"requests_limit":   100,
					"characters_used":  0,
					"characters_limit": 25000,
				},
			},
		})
	}))
	defer srv.Close()

	res, err := Register(context.Background(), srv.URL, "New User", "new@example.com", "password123", "pc", 2*time.Second)
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if res.Token != "reg-token-456" || res.User.Plan != "free" || res.Usage.RequestsLimit != 100 {
		t.Fatalf("unexpected register result: %+v", res)
	}

	_, err = Register(context.Background(), srv.URL, "Dup", "taken@example.com", "password123", "pc", 2*time.Second)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}

func TestMeSuccessAndUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/auth/me" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer valid-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":"unauthenticated","message":"Unauthenticated."}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"user": map[string]any{
					"id":    1,
					"name":  "Demo User",
					"email": "demo@example.com",
					"plan":  "pro",
				},
				"usage": map[string]any{
					"plan":           "pro",
					"requests_used":  12,
					"requests_limit": 5000,
				},
			},
		})
	}))
	defer srv.Close()

	acc, err := Me(context.Background(), srv.URL, "valid-tok", 2*time.Second)
	if err != nil {
		t.Fatalf("Me failed: %v", err)
	}
	if acc.User.Plan != "pro" || acc.Usage.RequestsUsed != 12 {
		t.Fatalf("unexpected account result: %+v", acc)
	}

	if _, err := Me(context.Background(), srv.URL, "bad-tok", 2*time.Second); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestRedeemLicenseResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/license/redeem" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["code"] {
		case "PRO-GOOD-KEY":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"plan": "pro",
					"usage": map[string]any{
						"plan":           "pro",
						"requests_limit": 5000,
					},
				},
			})
		case "PRO-USED-KEY":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":"license_key_used","message":"License key has already been redeemed."}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"error":{"code":"invalid_license_key","message":"License key not found."}}`))
		}
	}))
	defer srv.Close()

	res, err := RedeemLicense(context.Background(), srv.URL, "tok", "PRO-GOOD-KEY", 2*time.Second)
	if err != nil || res.Plan != "pro" {
		t.Fatalf("expected pro redeem success, got res=%+v err=%v", res, err)
	}
	if _, err := RedeemLicense(context.Background(), srv.URL, "tok", "PRO-USED-KEY", 2*time.Second); !errors.Is(err, ErrLicenseUsed) {
		t.Fatalf("expected ErrLicenseUsed, got %v", err)
	}
	if _, err := RedeemLicense(context.Background(), srv.URL, "tok", "PRO-NOPE-KEY", 2*time.Second); !errors.Is(err, ErrInvalidLicense) {
		t.Fatalf("expected ErrInvalidLicense, got %v", err)
	}
}

func TestCheckVersionSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/version" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"api_version":           "1.0.0",
				"latest_client_version": "0.3.0",
				"download_url":          "https://example.com/download",
			},
		})
	}))
	defer srv.Close()

	info, err := CheckVersion(context.Background(), srv.URL, 2*time.Second)
	if err != nil {
		t.Fatalf("CheckVersion failed: %v", err)
	}
	if info.LatestClientVersion != "0.3.0" || info.DownloadURL != "https://example.com/download" {
		t.Fatalf("unexpected version info: %+v", info)
	}
}
