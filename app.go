package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"screen-translator/internal/api"
	"screen-translator/internal/capture"
	"screen-translator/internal/ocr"
	"screen-translator/internal/pipeline"
	"screen-translator/internal/window"
)

const appWindowTitle = "Screen Dialog Translator"

// StartRequest defines the parameters sent from the overlay UI to start capturing.
type StartRequest struct {
	BaseURL    string         `json:"base_url"`
	Token      string         `json:"token"`
	TargetLang string         `json:"target_lang"`
	SourceLang string         `json:"source_lang"`
	IntervalMs int            `json:"interval_ms"`
	Region     capture.Region `json:"region"`
}

// LoginRequest defines email/password credentials submitted from the overlay Settings panel.
type LoginRequest struct {
	BaseURL  string `json:"base_url"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LogoutRequest defines the backend URL and token to revoke when signing out.
type LogoutRequest struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
}

// App exposes Wails-bound methods to the overlay frontend.
type App struct {
	ctx          context.Context
	mu           sync.Mutex
	recognizer   ocr.Recognizer
	cancelLoop   context.CancelFunc
	loopDone     chan struct{}
	hotkeyCancel context.CancelFunc
	clickThrough bool
	savedRect    *window.Rect
}

// NewApp creates a new App instance.
func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	go a.applyExcludeFromCaptureWithRetry()

	hotkeyCtx, hotkeyCancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.hotkeyCancel = hotkeyCancel
	a.mu.Unlock()

	if err := window.ListenGlobalHotkey(
		hotkeyCtx,
		1,
		window.ModControl|window.ModAlt|window.ModNoRepeat,
		window.VkT,
		func() {
			_, _ = a.ToggleClickThrough()
		},
	); err != nil && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "translation:status", pipeline.Status{
			State:   "idle",
			Message: "Hotkey Ctrl+Alt+T unavailable",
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

// Login authenticates with the Laravel backend and returns the API bearer token and user profile.
func (a *App) Login(req LoginRequest) (api.LoginResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return api.Login(ctx, req.BaseURL, req.Email, req.Password, "desktop-client", 5*time.Second)
}

// Logout stops active capture and revokes the current API bearer token on the backend.
func (a *App) Logout(req LogoutRequest) error {
	_ = a.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return api.Logout(ctx, req.BaseURL, req.Token, 5*time.Second)
}

// Start launches the background capture/OCR/translation loop without blocking the UI.
func (a *App) Start(req StartRequest) error {
	if err := req.Region.Validate(); err != nil {
		return err
	}

	client, err := api.NewClient(api.Config{
		BaseURL: req.BaseURL,
		Token:   req.Token,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}

	rec, err := a.ensureRecognizer()
	if err != nil {
		return fmt.Errorf("init ocr: %w", err)
	}

	_ = window.SetExcludeFromCapture(appWindowTitle, true)

	interval := time.Duration(req.IntervalMs) * time.Millisecond
	if interval <= 0 {
		interval = 350 * time.Millisecond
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
		},
		func(update pipeline.Update) {
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "translation:update", update)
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
