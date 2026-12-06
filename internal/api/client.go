package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	ErrNetwork      = errors.New("backend api unreachable")
	ErrUnauthorized = errors.New("unauthorized: check credentials or api token")
	ErrRateLimited  = errors.New("rate limit exceeded")
	ErrUpstream     = errors.New("backend translation error")
)

// Config configures the backend API client. It only stores the user's bearer token
// and backend URL; third-party translation keys never reside in the desktop client.
type Config struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

// TranslateResult mirrors the Laravel backend /api/v1/translate response payload.
type TranslateResult struct {
	OriginalText   string `json:"original_text"`
	TranslatedText string `json:"translated_text"`
	Cached         bool   `json:"cached"`
}

// UserInfo represents the authenticated user returned by /api/v1/auth/login.
type UserInfo struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// LoginResult mirrors the Laravel backend /api/v1/auth/login response payload.
type LoginResult struct {
	Token string   `json:"token"`
	User  UserInfo `json:"user"`
}

type translateRequest struct {
	Text       string `json:"text"`
	TargetLang string `json:"target_lang"`
	SourceLang string `json:"source_lang,omitempty"`
}

type loginRequest struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name,omitempty"`
}

type apiEnvelope[T any] struct {
	Success bool          `json:"success"`
	Data    T             `json:"data"`
	Error   *apiErrorBody `json:"error,omitempty"`
	Message string        `json:"message,omitempty"`
}

type apiErrorBody struct {
	Message string `json:"message"`
}

// Client communicates exclusively with the Laravel backend REST API.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewClient validates cfg and returns a pooled low-latency HTTP client.
func NewClient(cfg Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("backend base URL is required")
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("backend API token is required")
	}
	return &Client{
		baseURL:    baseURL,
		token:      token,
		httpClient: newHTTPClient(cfg.Timeout),
	}, nil
}

func newHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			MaxIdleConns:        10,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     60 * time.Second,
		},
	}
}

// Login authenticates against POST /api/v1/auth/login and returns an API bearer token.
func Login(ctx context.Context, baseURL, email, password, deviceName string, timeout time.Duration) (LoginResult, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return LoginResult{}, errors.New("backend base URL is required")
	}
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return LoginResult{}, errors.New("email and password are required")
	}
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		deviceName = "desktop-client"
	}

	return postJSON[loginRequest, LoginResult](
		ctx,
		newHTTPClient(timeout),
		baseURL+"/api/v1/auth/login",
		"",
		loginRequest{
			Email:      email,
			Password:   password,
			DeviceName: deviceName,
		},
	)
}

// Logout revokes the current API bearer token via POST /api/v1/auth/logout.
// An already-expired or unauthorized token (HTTP 401) is treated as already logged out.
func Logout(ctx context.Context, baseURL, token string, timeout time.Duration) error {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	token = strings.TrimSpace(token)
	if baseURL == "" || token == "" {
		return nil
	}

	_, err := postJSON[struct{}, map[string]any](
		ctx,
		newHTTPClient(timeout),
		baseURL+"/api/v1/auth/logout",
		token,
		struct{}{},
	)
	if errors.Is(err, ErrUnauthorized) {
		return nil
	}
	return err
}

// Translate sends extracted OCR text to POST /api/v1/translate on the Laravel backend.
func (c *Client) Translate(ctx context.Context, text, targetLang, sourceLang string) (TranslateResult, error) {
	return postJSON[translateRequest, TranslateResult](
		ctx,
		c.httpClient,
		c.baseURL+"/api/v1/translate",
		c.token,
		translateRequest{
			Text:       text,
			TargetLang: strings.TrimSpace(targetLang),
			SourceLang: strings.TrimSpace(sourceLang),
		},
	)
}

func postJSON[Req any, Res any](ctx context.Context, httpClient *http.Client, url, bearerToken string, payload Req) (Res, error) {
	var zero Res

	body, err := json.Marshal(payload)
	if err != nil {
		return zero, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return zero, fmt.Errorf("build request: %w", err)
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return zero, err
		}
		return zero, fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return zero, fmt.Errorf("%w: read body: %v", ErrNetwork, err)
	}

	var env apiEnvelope[Res]
	_ = json.Unmarshal(raw, &env)

	switch resp.StatusCode {
	case http.StatusOK:
		if !env.Success {
			return zero, fmt.Errorf("%w: backend returned success=false", ErrUpstream)
		}
		return env.Data, nil
	case http.StatusUnauthorized:
		return zero, ErrUnauthorized
	case http.StatusTooManyRequests:
		return zero, ErrRateLimited
	default:
		msg := resp.Status
		if env.Error != nil && env.Error.Message != "" {
			msg = env.Error.Message
		} else if env.Message != "" {
			msg = env.Message
		}
		return zero, fmt.Errorf("%w: %s", ErrUpstream, msg)
	}
}
