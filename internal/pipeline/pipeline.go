package pipeline

import (
	"context"
	"errors"
	"image"
	"time"

	"screen-translator/internal/api"
	"screen-translator/internal/capture"
	"screen-translator/internal/ocr"
)

// Capturer abstracts screen region grabbing for testability.
type Capturer interface {
	Capture(region capture.Region) (image.Image, error)
}

// Translator abstracts backend API translation calls.
type Translator interface {
	Translate(ctx context.Context, text, targetLang, sourceLang string) (api.TranslateResult, error)
}

// Config configures the background capture, OCR, and translation loop.
type Config struct {
	Region     capture.Region
	TargetLang string
	SourceLang string
	Interval   time.Duration
	Preprocess bool
	Debounce   time.Duration
}

// Update holds the latest translated dialog emitted to the overlay UI.
type Update struct {
	OriginalText   string    `json:"original_text"`
	TranslatedText string    `json:"translated_text"`
	Cached         bool      `json:"cached"`
	Timestamp      time.Time `json:"timestamp"`
}

// Status reports the current state of the background translation pipeline.
type Status struct {
	State   string `json:"state"`
	Message string `json:"message"`
}

// Runner coordinates non-blocking capture -> quantized image-hash dedup -> optional OCR preprocess ->
// OCR -> text dedup -> typewriter debounce -> backend API translation.
type Runner struct {
	capturer   Capturer
	recognizer ocr.Recognizer
	translator Translator
	cfg        Config
	onUpdate   func(Update)
	onStatus   func(Status)
}

// NewRunner builds a Runner with validated defaults.
func NewRunner(
	capturer Capturer,
	recognizer ocr.Recognizer,
	translator Translator,
	cfg Config,
	onUpdate func(Update),
	onStatus func(Status),
) (*Runner, error) {
	if capturer == nil || recognizer == nil || translator == nil {
		return nil, errors.New("capturer, recognizer, and translator are required")
	}
	if err := cfg.Region.Validate(); err != nil {
		return nil, err
	}
	if cfg.TargetLang == "" {
		return nil, errors.New("target language is required")
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 350 * time.Millisecond
	}
	return &Runner{
		capturer:   capturer,
		recognizer: recognizer,
		translator: translator,
		cfg:        cfg,
		onUpdate:   onUpdate,
		onStatus:   onStatus,
	}, nil
}

// Run executes the non-blocking capture/OCR/translation loop until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	r.emitStatus("running", "Watching selected region")

	var (
		hasLastHash  bool
		lastHash     uint64
		lastText     string
		pendingText  string
		pendingSince time.Time
		inError      bool
	)

	processFrame := func() {
		img, err := r.capturer.Capture(r.cfg.Region)
		if err != nil {
			inError = true
			r.emitStatus("error", "Capture failed: "+err.Error())
			return
		}

		frameHash := capture.ImageHash(img)
		frameChanged := !hasLastHash || frameHash != lastHash || inError

		if frameChanged {
			ocrImg := img
			if r.cfg.Preprocess {
				if processed := capture.PreprocessForOCR(img); processed != nil {
					ocrImg = processed
				}
			}

			rawText, err := r.recognizer.Recognize(ctx, ocrImg)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				inError = true
				r.emitStatus("error", "OCR failed: "+err.Error())
				return
			}

			hasLastHash = true
			lastHash = frameHash

			normalized := ocr.NormalizeText(rawText)
			if !ocr.HasTextChanged(lastText, normalized) {
				pendingText = ""
				if inError {
					inError = false
					r.emitStatus("running", "Watching selected region")
				}
				return
			}

			if r.cfg.Debounce > 0 {
				if normalized != pendingText {
					pendingText = normalized
					pendingSince = time.Now()
					return
				}
				if time.Since(pendingSince) < r.cfg.Debounce {
					return
				}
			} else {
				pendingText = normalized
			}
		} else {
			// Flush debounced text once it stays stable on a stationary frame.
			if pendingText == "" || time.Since(pendingSince) < r.cfg.Debounce {
				return
			}
		}

		textToTranslate := pendingText
		res, err := r.translator.Translate(ctx, textToTranslate, r.cfg.TargetLang, r.cfg.SourceLang)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, api.ErrQuotaExceeded) {
				// Advance lastText so we don't spam 403 every poll tick for the same line.
				lastText = textToTranslate
				pendingText = ""
				inError = false
				r.emitStatus("error", "Daily quota exceeded — upgrade to Pro in Settings")
				return
			}
			inError = true
			switch {
			case errors.Is(err, api.ErrNetwork):
				r.emitStatus("offline", "Network offline — retrying automatically")
			case errors.Is(err, api.ErrUnauthorized):
				r.emitStatus("error", "Session expired — please sign in again")
			default:
				r.emitStatus("error", err.Error())
			}
			// Do not advance lastText so the dialog retries cleanly when connectivity returns.
			return
		}

		lastText = textToTranslate
		pendingText = ""
		if inError {
			inError = false
			r.emitStatus("running", "Watching selected region")
		}

		if r.onUpdate != nil {
			r.onUpdate(Update{
				OriginalText:   res.OriginalText,
				TranslatedText: res.TranslatedText,
				Cached:         res.Cached,
				Timestamp:      time.Now(),
			})
		}
	}

	// Process immediately on start, then on each tick.
	processFrame()

	ticker := time.NewTicker(r.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			r.emitStatus("idle", "Stopped")
			return
		case <-ticker.C:
			processFrame()
		}
	}
}

func (r *Runner) emitStatus(state, message string) {
	if r.onStatus != nil {
		r.onStatus(Status{State: state, Message: message})
	}
}
