package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"screen-translator/internal/api"
	"screen-translator/internal/capture"
	"screen-translator/internal/ocr"
	"screen-translator/internal/pipeline"
	"screen-translator/internal/storage"
	"screen-translator/internal/window"
)

const appWindowTitle = "Screen Dialog Translator"

// StartRequest defines the parameters sent from the overlay UI to start capturing.
type StartRequest struct {
	BaseURL    string         `json:"base_url"`
	Token      string         `json:"token"`
	TargetLang string         `json:"target_lang"`
	SourceLang string         `json:"source_lang"`
	OCRLang    string         `json:"ocr_lang"`
	Preprocess bool           `json:"preprocess"`
	DebounceMs int            `json:"debounce_ms"`
	IntervalMs int            `json:"interval_ms"`
	Region     capture.Region `json:"region"`
}

// LoginRequest defines email/password credentials submitted from the overlay Settings panel.
type LoginRequest struct {
	BaseURL  string `json:"base_url"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RegisterRequest defines new account credentials submitted from the overlay Settings panel.
type RegisterRequest struct {
	BaseURL  string `json:"base_url"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// AppInfo exposes build metadata and installed Windows OCR language packs to the frontend.
type AppInfo struct {
	Version           string             `json:"version"`
	DefaultBackendURL string             `json:"default_backend_url"`
	OCRLanguages      []ocr.LanguageInfo `json:"ocr_languages"`
}

// AuthSession represents the authenticated state exposed to the overlay frontend.
// The raw bearer token is stored only in Go memory and DPAPI storage — never returned to JS.
type AuthSession struct {
	Authenticated bool           `json:"authenticated"`
	BaseURL       string         `json:"base_url"`
	ExpiresAt     *time.Time     `json:"expires_at,omitempty"`
	User          *api.UserInfo  `json:"user,omitempty"`
	Usage         *api.UsageInfo `json:"usage,omitempty"`
	Offline       bool           `json:"offline,omitempty"`
	Message       string         `json:"message,omitempty"`
}

// UpdateCheckResult describes whether a newer desktop client release is available.
type UpdateCheckResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	DownloadURL     string `json:"download_url"`
	UpdateAvailable bool   `json:"update_available"`
}

// App exposes Wails-bound methods to the overlay frontend.
type App struct {
	ctx             context.Context
	mu              sync.Mutex
	recognizer      ocr.Recognizer
	cancelLoop      context.CancelFunc
	loopDone        chan struct{}
	hotkeyCancel    context.CancelFunc
	clickThrough    bool
	savedRect       *window.Rect
	authBaseURL     string
	authToken       string
	usageRefreshing atomic.Bool
}

// NewApp creates a new App instance.
func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	if state, err := storage.LoadAuth(); err == nil && state.Token != "" {
		a.mu.Lock()
		a.authBaseURL = state.BaseURL
		a.authToken = state.Token
		a.mu.Unlock()
	}

	go a.applyExcludeFromCaptureWithRetry()

	hotkeyCtx, hotkeyCancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.hotkeyCancel = hotkeyCancel
	a.mu.Unlock()

	errs := window.ListenGlobalHotkeys(hotkeyCtx, []window.HotkeyBinding{
		{
			ID:        1,
			Modifiers: window.ModControl | window.ModAlt | window.ModNoRepeat,
			VK:        window.VkT,
			OnTrigger: func() {
				_, _ = a.ToggleClickThrough()
			},
		},
		{
			ID:        2,
			Modifiers: window.ModControl | window.ModAlt | window.ModNoRepeat,
			VK:        window.VkS,
			OnTrigger: func() {
				if a.isRunning() {
					_ = a.Stop()
					return
				}
				if a.ctx != nil {
					runtime.EventsEmit(a.ctx, "overlay:start-requested", nil)
				}
			},
		},
	})

	var unavailable []string
	if len(errs) > 0 && errs[0] != nil {
		unavailable = append(unavailable, "Ctrl+Alt+T")
	}
	if len(errs) > 1 && errs[1] != nil {
		unavailable = append(unavailable, "Ctrl+Alt+S")
	}
	if len(unavailable) > 0 && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "translation:status", pipeline.Status{
			State:   "idle",
			Message: "Hotkey unavailable: " + strings.Join(unavailable, ", "),
		})
	}
}

func (a *App) applyExcludeFromCaptureWithRetry() {
	for i := 0; i < 20; i++ {
		if err := window.SetExcludeFromCapture(appWindowTitle, true); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (a *App) shutdown(_ context.Context) {
	a.mu.Lock()
	hotkeyCancel := a.hotkeyCancel
	a.hotkeyCancel = nil
	a.mu.Unlock()

	if hotkeyCancel != nil {
		hotkeyCancel()
	}

	_ = a.Stop()

	a.mu.Lock()
	rec := a.recognizer
	a.recognizer = nil
	a.mu.Unlock()

	if rec != nil {
		_ = rec.Close()
	}
}

// GetAppInfo returns build metadata and available Windows OCR recognizer languages.
func (a *App) GetAppInfo() AppInfo {
	langs, err := ocr.AvailableLanguages()
	if err != nil {
		langs = []ocr.LanguageInfo{}
	}
	return AppInfo{
		Version:           appVersion,
		DefaultBackendURL: defaultBackendURL,
		OCRLanguages:      langs,
	}
}

// LoadAuth loads any DPAPI-encrypted session from disk and validates it against /api/v1/auth/me.
func (a *App) LoadAuth() AuthSession {
	state, err := storage.LoadAuth()
	if err != nil {
		return AuthSession{
			Authenticated: false,
			BaseURL:       defaultBackendURL,
			Message:       "Failed to read saved session",
		}
	}

	baseURL := state.BaseURL
	if baseURL == "" {
		baseURL = defaultBackendURL
	}
	if state.Token == "" {
		return AuthSession{
			Authenticated: false,
			BaseURL:       baseURL,
		}
	}

	a.mu.Lock()
	a.authBaseURL = baseURL
	a.authToken = state.Token
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	acc, err := api.Me(ctx, baseURL, state.Token, 5*time.Second)
	if err != nil {
		if errors.Is(err, api.ErrUnauthorized) {
			a.clearAuthState()
			return AuthSession{
				Authenticated: false,
				BaseURL:       baseURL,
				Message:       "Session expired — please sign in again",
			}
		}
		return AuthSession{
			Authenticated: true,
			BaseURL:       baseURL,
			Offline:       true,
			Message:       "Offline — using saved session",
		}
	}

	return AuthSession{
		Authenticated: true,
		BaseURL:       baseURL,
		User:          &acc.User,
		Usage:         &acc.Usage,
	}
}

// Login authenticates with the backend and persists the bearer token via DPAPI.
func (a *App) Login(req LoginRequest) (AuthSession, error) {
	baseURL := normalizeBaseURL(req.BaseURL)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	res, err := api.Login(ctx, baseURL, req.Email, req.Password, "desktop-client", 8*time.Second)
	if err != nil {
		return AuthSession{}, err
	}

	if err := a.saveAuthState(baseURL, res.Token); err != nil {
		return AuthSession{}, err
	}

	return AuthSession{
		Authenticated: true,
		BaseURL:       baseURL,
		ExpiresAt:     res.ExpiresAt,
		User:          &res.User,
		Usage:         &res.Usage,
	}, nil
}

// Register creates a new account on the backend and persists the bearer token via DPAPI.
func (a *App) Register(req RegisterRequest) (AuthSession, error) {
	baseURL := normalizeBaseURL(req.BaseURL)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	res, err := api.Register(ctx, baseURL, req.Name, req.Email, req.Password, "desktop-client", 8*time.Second)
	if err != nil {
		return AuthSession{}, err
	}

	if err := a.saveAuthState(baseURL, res.Token); err != nil {
		return AuthSession{}, err
	}

	return AuthSession{
		Authenticated: true,
		BaseURL:       baseURL,
		ExpiresAt:     res.ExpiresAt,
		User:          &res.User,
		Usage:         &res.Usage,
	}, nil
}

// RefreshAccount fetches the latest user profile and daily quota usage using the stored session.
func (a *App) RefreshAccount() (AuthSession, error) {
	baseURL, token := a.currentAuth()
	if token == "" {
		return AuthSession{Authenticated: false, BaseURL: baseURL}, api.ErrUnauthorized
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	acc, err := api.Me(ctx, baseURL, token, 5*time.Second)
	if err != nil {
		if errors.Is(err, api.ErrUnauthorized) {
			a.clearAuthState()
			return AuthSession{
				Authenticated: false,
				BaseURL:       baseURL,
				Message:       "Session expired — please sign in again",
			}, err
		}
		return AuthSession{}, err
	}

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "account:usage", acc.Usage)
	}
	return AuthSession{
		Authenticated: true,
		BaseURL:       baseURL,
		User:          &acc.User,
		Usage:         &acc.Usage,
	}, nil
}

// Logout stops active capture, revokes the stored token on the backend, and clears DPAPI storage.
func (a *App) Logout() error {
	_ = a.Stop()
	baseURL, token := a.currentAuth()
	a.clearAuthState()

	if baseURL == "" || token == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return api.Logout(ctx, baseURL, token, 5*time.Second)
}

// RedeemLicense activates a Pro license key for the signed-in user.
func (a *App) RedeemLicense(code string) (api.RedeemResult, error) {
	baseURL, token := a.currentAuth()
	if token == "" {
		return api.RedeemResult{}, errors.New("please sign in first")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	res, err := api.RedeemLicense(ctx, baseURL, token, code, 8*time.Second)
	if err != nil {
		return api.RedeemResult{}, err
	}

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "account:usage", res.Usage)
	}
	return res, nil
}

// CheckForUpdate queries GET /api/v1/version and compares against the compiled appVersion.
func (a *App) CheckForUpdate(baseURL string) (UpdateCheckResult, error) {
	resolved := normalizeBaseURL(baseURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	info, err := api.CheckVersion(ctx, resolved, 5*time.Second)
	if err != nil {
		return UpdateCheckResult{}, err
	}

	return UpdateCheckResult{
		CurrentVersion:  appVersion,
		LatestVersion:   info.LatestClientVersion,
		DownloadURL:     info.DownloadURL,
		UpdateAvailable: isNewerVersion(appVersion, info.LatestClientVersion),
	}, nil
}

// OpenExternalURL safely opens an http/https link in the default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		return errors.New("only http and https URLs are allowed")
	}
	if a.ctx == nil {
		return errors.New("application runtime unavailable")
	}
	runtime.BrowserOpenURL(a.ctx, trimmed)
	return nil
}

// Start launches the background capture/OCR/translation loop without blocking the UI.
func (a *App) Start(req StartRequest) error {
	if err := req.Region.Validate(); err != nil {
		return err
	}

	storedBaseURL, storedToken := a.currentAuth()
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		baseURL = storedBaseURL
	}
	if baseURL == "" {
		baseURL = defaultBackendURL
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		token = storedToken
	}
	if token == "" {
		return errors.New("please sign in first")
	}

	client, err := api.NewClient(api.Config{
		BaseURL: baseURL,
		Token:   token,
		Timeout: 8 * time.Second,
	})
	if err != nil {
		return err
	}

	rec, err := a.ensureRecognizer()
	if err != nil {
		return fmt.Errorf("init ocr: %w", err)
	}
	rec.SetLanguage(req.OCRLang)

	_ = window.SetExcludeFromCapture(appWindowTitle, true)

	interval := time.Duration(req.IntervalMs) * time.Millisecond
	if interval <= 0 {
		interval = 350 * time.Millisecond
	}
	var debounce time.Duration
	if req.DebounceMs > 0 {
		debounce = time.Duration(req.DebounceMs) * time.Millisecond
	}

	runner, err := pipeline.NewRunner(
		capture.NewScreenCapturer(),
		rec,
		client,
		pipeline.Config{
			Region:     req.Region,
			TargetLang: req.TargetLang,
			SourceLang: req.SourceLang,
			Interval:   interval,
			Preprocess: req.Preprocess,
			Debounce:   debounce,
		},
		func(update pipeline.Update) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "translation:update", update)
			}
			if !update.Cached {
				a.refreshUsageAsync(baseURL, token)
			}
		},
		func(status pipeline.Status) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "translation:status", status)
			}
		},
	)
	if err != nil {
		return err
	}

	_ = a.Stop()

	loopCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	a.mu.Lock()
	a.cancelLoop = cancel
	a.loopDone = done
	a.mu.Unlock()

	go func() {
		defer close(done)
		runner.Run(loopCtx)
	}()

	return nil
}

// Stop gracefully cancels the active capture/OCR/translation loop.
func (a *App) Stop() error {
	a.mu.Lock()
	cancel := a.cancelLoop
	done := a.loopDone
	a.cancelLoop = nil
	a.loopDone = nil
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	return nil
}

// SetClickThrough toggles click-through transparency on the overlay window.
func (a *App) SetClickThrough(enabled bool) error {
	a.mu.Lock()
	selecting := a.savedRect != nil
	a.mu.Unlock()
	if enabled && selecting {
		return nil
	}

	if err := window.SetClickThrough(appWindowTitle, enabled); err != nil {
		return err
	}
	a.mu.Lock()
	a.clickThrough = enabled
	a.mu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "overlay:clickthrough", map[string]any{"enabled": enabled})
	}
	return nil
}

// ToggleClickThrough flips the overlay click-through lock state.
func (a *App) ToggleClickThrough() (bool, error) {
	a.mu.Lock()
	next := !a.clickThrough
	a.mu.Unlock()

	if err := a.SetClickThrough(next); err != nil {
		return !next, err
	}
	return next, nil
}

// BeginRegionSelect expands the overlay across the virtual desktop so the user can drag-select a capture region.
func (a *App) BeginRegionSelect() (window.Rect, error) {
	a.mu.Lock()
	wasClickThrough := a.clickThrough
	a.mu.Unlock()

	if wasClickThrough {
		_ = a.SetClickThrough(false)
	}

	currentRect, err := window.GetWindowRect(appWindowTitle)
	if err == nil && currentRect.Width > 0 && currentRect.Height > 0 {
		a.mu.Lock()
		a.savedRect = &currentRect
		a.mu.Unlock()
	}

	vs := window.VirtualScreenBounds()
	if err := window.SetWindowBounds(appWindowTitle, vs, true); err != nil {
		return window.Rect{}, err
	}
	return vs, nil
}

// EndRegionSelect restores the overlay window size and position after region selection.
func (a *App) EndRegionSelect() error {
	a.mu.Lock()
	saved := a.savedRect
	a.savedRect = nil
	a.mu.Unlock()

	if saved == nil {
		return nil
	}
	return window.SetWindowBounds(appWindowTitle, *saved, true)
}

// GetDisplays returns the active display bounds to help configure the capture region.
func (a *App) GetDisplays() []capture.DisplayInfo {
	return capture.ActiveDisplays()
}

func (a *App) isRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cancelLoop != nil
}

func (a *App) currentAuth() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	baseURL := a.authBaseURL
	if baseURL == "" {
		baseURL = defaultBackendURL
	}
	return baseURL, a.authToken
}

func (a *App) saveAuthState(baseURL, token string) error {
	if err := storage.SaveAuth(storage.AuthState{BaseURL: baseURL, Token: token}); err != nil {
		return err
	}
	a.mu.Lock()
	a.authBaseURL = baseURL
	a.authToken = token
	a.mu.Unlock()
	return nil
}

func (a *App) clearAuthState() {
	_ = storage.ClearAuth()
	a.mu.Lock()
	a.authBaseURL = ""
	a.authToken = ""
	a.mu.Unlock()
}

func (a *App) refreshUsageAsync(baseURL, token string) {
	if !a.usageRefreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.usageRefreshing.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		acc, err := api.Me(ctx, baseURL, token, 4*time.Second)
		if err != nil {
			return
		}
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "account:usage", acc.Usage)
		}
	}()
}

func (a *App) ensureRecognizer() (ocr.Recognizer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.recognizer != nil {
		return a.recognizer, nil
	}
	rec, err := ocr.NewRecognizer()
	if err != nil {
		return nil, err
	}
	a.recognizer = rec
	return rec, nil
}

func normalizeBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return strings.TrimRight(strings.TrimSpace(defaultBackendURL), "/")
	}
	return trimmed
}

func isNewerVersion(current, latest string) bool {
	curParts := parseVersionParts(current)
	latParts := parseVersionParts(latest)
	if len(latParts) == 0 {
		return false
	}
	maxLen := len(curParts)
	if len(latParts) > maxLen {
		maxLen = len(latParts)
	}
	for i := 0; i < maxLen; i++ {
		c := 0
		if i < len(curParts) {
			c = curParts[i]
		}
		l := 0
		if i < len(latParts) {
			l = latParts[i]
		}
		if l > c {
			return true
		}
		if l < c {
			return false
		}
	}
	return false
}

func parseVersionParts(v string) []int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if v == "" {
		return nil
	}
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	rawParts := strings.Split(v, ".")
	parts := make([]int, 0, len(rawParts))
	for _, p := range rawParts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	return parts
}
