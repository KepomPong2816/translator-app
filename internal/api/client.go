package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

var (
	ErrNetwork        = errors.New("backend api unreachable")
	ErrUnauthorized   = errors.New("unauthorized: check credentials or api token")
	ErrRateLimited    = errors.New("rate limit exceeded")
	ErrQuotaExceeded  = errors.New("daily translation quota exceeded")
	ErrInvalidLicense = errors.New("license key not found")
	ErrLicenseUsed    = errors.New("license key has already been redeemed")
	ErrValidation     = errors.New("validation failed")
	ErrUpstream       = errors.New("backend translation error")
)

// Config configures the backend API client. It only stores the user's bearer token
// and backend URL; third-party translation keys never reside in the desktop client.
type Config struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

// TranslateResult mirrors the backend /api/v1/translate response payload.
type TranslateResult struct {
	OriginalText   string `json:"original_text"`
	TranslatedText string `json:"translated_text"`
	Cached         bool   `json:"cached"`
}

// UserInfo represents the authenticated user returned by auth endpoints.
type UserInfo struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Plan          string     `json:"plan"`
	PlanExpiresAt *time.Time `json:"plan_expires_at"`
}

// UsageInfo represents the user's effective plan limits and today's cache-miss usage.
type UsageInfo struct {
	Plan               string     `json:"plan"`
	PlanExpiresAt      *time.Time `json:"plan_expires_at"`
	Date               string     `json:"date"`
	RequestsUsed       int        `json:"requests_used"`
	RequestsLimit      int        `json:"requests_limit"`
	CharactersUsed     int        `json:"characters_used"`
	CharactersLimit    int        `json:"characters_limit"`
	MaxDevices         int        `json:"max_devices"`
	RateLimitPerMinute int        `json:"rate_limit_per_minute"`
}

// LoginResult mirrors /api/v1/auth/login and /api/v1/auth/register response payloads.
type LoginResult struct {
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
	User      UserInfo   `json:"user"`
	Usage     UsageInfo  `json:"usage"`
}

// AccountResult mirrors /api/v1/auth/me response payload.
type AccountResult struct {
	User  UserInfo  `json:"user"`
	Usage UsageInfo `json:"usage"`
}

// RedeemResult mirrors /api/v1/license/redeem response payload.
type RedeemResult struct {
	Plan          string     `json:"plan"`
	PlanExpiresAt *time.Time `json:"plan_expires_at"`
	Usage         UsageInfo  `json:"usage"`
}

// VersionInfo mirrors /api/v1/version response payload.
type VersionInfo struct {
	APIVersion          string `json:"api_version"`
	LatestClientVersion string `json:"latest_client_version"`
	DownloadURL         string `json:"download_url"`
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

type registerRequest struct {
	Name       string `json:"name"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name,omitempty"`
}

type redeemRequest struct {
	Code string `json:"code"`
}

type apiEnvelope[T any] struct {
	Success bool          `json:"success"`
	Data    T             `json:"data"`
	Error   *apiErrorBody `json:"error,omitempty"`
	Message string        `json:"message,omitempty"`
}

type apiErrorBody struct {
	Code    string              `json:"code,omitempty"`
	Message string              `json:"message"`
	Fields  map[string][]string `json:"fields,omitempty"`
}

// Client communicates exclusively with the Laravel for Go backend REST API.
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

// Register creates a new user account via POST /api/v1/auth/register and returns an API bearer token.
func Register(ctx context.Context, baseURL, name, email, password, deviceName string, timeout time.Duration) (LoginResult, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return LoginResult{}, errors.New("backend base URL is required")
	}
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if name == "" || email == "" || password == "" {
		return LoginResult{}, errors.New("name, email, and password are required")
	}
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		deviceName = "desktop-client"
	}

	req := registerRequest{
		Name:       name,
		Email:      email,
		Password:   password,
		DeviceName: deviceName,
	}
	return doJSON[registerRequest, LoginResult](
		ctx,
		newHTTPClient(timeout),
		http.MethodPost,
		baseURL+"/api/v1/auth/register",
		"",
		&req,
	)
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

	req := loginRequest{
		Email:      email,
		Password:   password,
		DeviceName: deviceName,
	}
	return doJSON[loginRequest, LoginResult](
		ctx,
		newHTTPClient(timeout),
		http.MethodPost,
		baseURL+"/api/v1/auth/login",
		"",
		&req,
	)
}

// Me retrieves the authenticated user profile and daily quota usage via GET /api/v1/auth/me.
func Me(ctx context.Context, baseURL, token string, timeout time.Duration) (AccountResult, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	token = strings.TrimSpace(token)
	if baseURL == "" {
		return AccountResult{}, errors.New("backend base URL is required")
	}
	if token == "" {
		return AccountResult{}, ErrUnauthorized
	}

	return doJSON[struct{}, AccountResult](
		ctx,
		newHTTPClient(timeout),
		http.MethodGet,
		baseURL+"/api/v1/auth/me",
		token,
		nil,
	)
}

// RedeemLicense redeems a Pro license key via POST /api/v1/license/redeem.
func RedeemLicense(ctx context.Context, baseURL, token, code string, timeout time.Duration) (RedeemResult, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	token = strings.TrimSpace(token)
	code = strings.TrimSpace(code)
	if baseURL == "" {
		return RedeemResult{}, errors.New("backend base URL is required")
	}
	if token == "" {
		return RedeemResult{}, ErrUnauthorized
	}
	if code == "" {
		return RedeemResult{}, errors.New("license key is required")
	}

	req := redeemRequest{Code: code}
	return doJSON[redeemRequest, RedeemResult](
		ctx,
		newHTTPClient(timeout),
		http.MethodPost,
		baseURL+"/api/v1/license/redeem",
		token,
		&req,
	)
}

// CheckVersion fetches API and latest desktop client version metadata via GET /api/v1/version.
func CheckVersion(ctx context.Context, baseURL string, timeout time.Duration) (VersionInfo, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return VersionInfo{}, errors.New("backend base URL is required")
	}

	return doJSON[struct{}, VersionInfo](
		ctx,
		newHTTPClient(timeout),
		http.MethodGet,
		baseURL+"/api/v1/version",
		"",
		nil,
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

	empty := struct{}{}
	_, err := doJSON[struct{}, map[string]any](
		ctx,
		newHTTPClient(timeout),
		http.MethodPost,
		baseURL+"/api/v1/auth/logout",
		token,
		&empty,
	)
	if errors.Is(err, ErrUnauthorized) {
		return nil
	}
	return err
}

// Translate sends extracted OCR text to POST /api/v1/translate on the backend.
func (c *Client) Translate(ctx context.Context, text, targetLang, sourceLang string) (TranslateResult, error) {
	req := translateRequest{
		Text:       text,
		TargetLang: strings.TrimSpace(targetLang),
		SourceLang: strings.TrimSpace(sourceLang),
	}
	return doJSON[translateRequest, TranslateResult](
		ctx,
		c.httpClient,
		http.MethodPost,
		c.baseURL+"/api/v1/translate",
		c.token,
		&req,
	)
}

func doJSON[Req any, Res any](ctx context.Context, httpClient *http.Client, method, url, bearerToken string, payload *Req) (Res, error) {
	var zero Res

	var bodyReader io.Reader
	if payload != nil {
		body, err := json.Marshal(payload)
		if err != nil {
			return zero, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return zero, fmt.Errorf("build request: %w", err)
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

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

	msg := resp.Status
	code := ""
	if env.Error != nil {
		code = env.Error.Code
		if env.Error.Message != "" {
			msg = env.Error.Message
		}
	} else if env.Message != "" {
		msg = env.Message
	}

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		if !env.Success {
			return zero, fmt.Errorf("%w: backend returned success=false", ErrUpstream)
		}
		return env.Data, nil
	case http.StatusUnauthorized:
		return zero, ErrUnauthorized
	case http.StatusForbidden:
		if code == "quota_exceeded" {
			return zero, fmt.Errorf("%w: %s", ErrQuotaExceeded, msg)
		}
		return zero, fmt.Errorf("%w: %s", ErrUpstream, msg)
	case http.StatusNotFound:
		if code == "invalid_license_key" {
			return zero, fmt.Errorf("%w: %s", ErrInvalidLicense, msg)
		}
		return zero, fmt.Errorf("%w: %s", ErrUpstream, msg)
	case http.StatusConflict:
		if code == "license_key_used" {
			return zero, fmt.Errorf("%w: %s", ErrLicenseUsed, msg)
		}
		return zero, fmt.Errorf("%w: %s", ErrUpstream, msg)
	case http.StatusUnprocessableEntity:
		detail := firstValidationMessage(env.Error, msg)
		return zero, fmt.Errorf("%w: %s", ErrValidation, detail)
	case http.StatusTooManyRequests:
		return zero, ErrRateLimited
	default:
		return zero, fmt.Errorf("%w: %s", ErrUpstream, msg)
	}
}

func firstValidationMessage(errBody *apiErrorBody, fallback string) string {
	if errBody == nil || len(errBody.Fields) == 0 {
		return fallback
	}
	keys := make([]string, 0, len(errBody.Fields))
	for k := range errBody.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if msgs := errBody.Fields[k]; len(msgs) > 0 && msgs[0] != "" {
			return msgs[0]
		}
	}
	return fallback
}
