package pipeline

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"screen-translator/internal/api"
	"screen-translator/internal/capture"
)

type fakeCapturer struct {
	mu    sync.Mutex
	frame image.Image
}

func (f *fakeCapturer) SetSizeColor(w, h int, c color.RGBA) {
	f.mu.Lock()
	defer f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.SetRGBA(0, 0, c)
	f.frame = img
}

func (f *fakeCapturer) SetColor(c color.RGBA) {
	f.SetSizeColor(16, 16, c)
}

func (f *fakeCapturer) Capture(_ capture.Region) (image.Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frame, nil
}

type fakeRecognizer struct {
	mu       sync.Mutex
	text     string
	lastSize image.Point
	calls    atomic.Int32
}

func (f *fakeRecognizer) SetText(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = s
}

func (f *fakeRecognizer) SetLanguage(_ string) {}

func (f *fakeRecognizer) Recognize(_ context.Context, img image.Image) (string, error) {
	f.calls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if img != nil {
		f.lastSize = img.Bounds().Size()
	}
	return f.text, nil
}

func (f *fakeRecognizer) Close() error { return nil }

type fakeTranslator struct {
	mu      sync.Mutex
	failErr error
	texts   []string
	calls   atomic.Int32
}

func (f *fakeTranslator) SetErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failErr = err
}

func (f *fakeTranslator) Translate(_ context.Context, text, targetLang, _ string) (api.TranslateResult, error) {
	f.calls.Add(1)
	f.mu.Lock()
	err := f.failErr
	f.texts = append(f.texts, text)
	f.mu.Unlock()
	if err != nil {
		return api.TranslateResult{}, err
	}
	return api.TranslateResult{
		OriginalText:   text,
		TranslatedText: "[" + targetLang + "] " + text,
	}, nil
}

func TestRunnerDeduplicatesAndRecoversFromNetworkDrop(t *testing.T) {
	capFake := &fakeCapturer{}
	capFake.SetColor(color.RGBA{R: 10, G: 10, B: 10, A: 255})
	ocrFake := &fakeRecognizer{text: "Hello   world"}
	txFake := &fakeTranslator{}
	txFake.SetErr(api.ErrNetwork)

	var (
		mu       sync.Mutex
		updates  []Update
		statuses []Status
	)

	runner, err := NewRunner(
		capFake,
		ocrFake,
		txFake,
		Config{
			Region:     capture.Region{Width: 16, Height: 16},
			TargetLang: "id",
			Interval:   20 * time.Millisecond,
		},
		func(u Update) {
			mu.Lock()
			updates = append(updates, u)
			mu.Unlock()
		},
		func(s Status) {
			mu.Lock()
			statuses = append(statuses, s)
			mu.Unlock()
		},
	)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	// Wait for offline status while network is down.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		gotOffline := len(statuses) > 0 && statuses[len(statuses)-1].State == "offline"
		mu.Unlock()
		if gotOffline {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Restore network; same text should now succeed once.
	txFake.SetErr(nil)

	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(updates)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Unchanged frame & text should not trigger extra translations.
	time.Sleep(80 * time.Millisecond)
	callsAfterFirst := txFake.calls.Load()

	// New visual frame with identical normalized text should still skip translation.
	capFake.SetColor(color.RGBA{R: 200, G: 200, B: 200, A: 255})
	ocrFake.SetText("Hello world")
	time.Sleep(60 * time.Millisecond)
	if txFake.calls.Load() != callsAfterFirst {
		t.Fatalf("expected identical normalized text to skip translation (before=%d, after=%d)", callsAfterFirst, txFake.calls.Load())
	}

	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(updates) != 1 {
		t.Fatalf("expected 1 update, got %d", len(updates))
	}
	if updates[0].TranslatedText != "[id] Hello world" {
		t.Fatalf("unexpected translation: %+v", updates[0])
	}
}

func TestRunnerTypewriterDebounce(t *testing.T) {
	capFake := &fakeCapturer{}
	capFake.SetColor(color.RGBA{R: 40, G: 40, B: 40, A: 255})
	ocrFake := &fakeRecognizer{text: "He"}
	txFake := &fakeTranslator{}

	runner, err := NewRunner(
		capFake,
		ocrFake,
		txFake,
		Config{
			Region:     capture.Region{Width: 16, Height: 16},
			TargetLang: "id",
			Interval:   20 * time.Millisecond,
			Debounce:   70 * time.Millisecond,
		},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	time.Sleep(25 * time.Millisecond)
	ocrFake.SetText("Hello")
	capFake.SetColor(color.RGBA{R: 100, G: 100, B: 100, A: 255})

	time.Sleep(25 * time.Millisecond)
	ocrFake.SetText("Hello world!")
	capFake.SetColor(color.RGBA{R: 200, G: 200, B: 200, A: 255})

	time.Sleep(160 * time.Millisecond)
	cancel()
	<-done

	txFake.mu.Lock()
	defer txFake.mu.Unlock()
	if len(txFake.texts) != 1 || txFake.texts[0] != "Hello world!" {
		t.Fatalf("expected single debounced translation of 'Hello world!', got %v", txFake.texts)
	}
}

func TestRunnerQuotaExceededDoesNotSpam(t *testing.T) {
	capFake := &fakeCapturer{}
	capFake.SetColor(color.RGBA{R: 10, G: 10, B: 10, A: 255})
	ocrFake := &fakeRecognizer{text: "Once upon a time"}
	txFake := &fakeTranslator{}
	txFake.SetErr(api.ErrQuotaExceeded)

	var (
		mu       sync.Mutex
		statuses []Status
	)

	runner, err := NewRunner(
		capFake,
		ocrFake,
		txFake,
		Config{
			Region:     capture.Region{Width: 16, Height: 16},
			TargetLang: "id",
			Interval:   20 * time.Millisecond,
		},
		nil,
		func(s Status) {
			mu.Lock()
			statuses = append(statuses, s)
			mu.Unlock()
		},
	)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	time.Sleep(120 * time.Millisecond)
	cancel()
	<-done

	if calls := txFake.calls.Load(); calls != 1 {
		t.Fatalf("expected quota_exceeded to be sent only once, got %d calls", calls)
	}

	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, s := range statuses {
		if strings.Contains(strings.ToLower(s.Message), "quota") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected quota status message, got %+v", statuses)
	}
}

func TestRunnerPreprocessEnabled(t *testing.T) {
	capFake := &fakeCapturer{}
	capFake.SetSizeColor(32, 16, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	ocrFake := &fakeRecognizer{text: "Hi"}
	txFake := &fakeTranslator{}

	runner, err := NewRunner(
		capFake,
		ocrFake,
		txFake,
		Config{
			Region:     capture.Region{Width: 32, Height: 16},
			TargetLang: "id",
			Interval:   50 * time.Millisecond,
			Preprocess: true,
		},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done

	ocrFake.mu.Lock()
	size := ocrFake.lastSize
	ocrFake.mu.Unlock()
	if size.X != 64 || size.Y != 32 {
		t.Fatalf("expected preprocessed image size 64x32, got %dx%d", size.X, size.Y)
	}
}
