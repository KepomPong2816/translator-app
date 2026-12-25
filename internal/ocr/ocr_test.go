package ocr

import (
	"context"
	"image"
	"image/color"
	"runtime"
	"testing"
	"time"
)

func TestNormalizeAndHasTextChanged(t *testing.T) {
	a := NormalizeText("  Hello   world!\r\n  Next line  ")
	b := NormalizeText("Hello world! Next line")
	if a != b {
		t.Fatalf("expected normalized strings to match: %q != %q", a, b)
	}

	if HasTextChanged("Hello", "") {
		t.Fatal("expected empty string not to count as changed")
	}
	if HasTextChanged("Hello world! Next line", b) {
		t.Fatal("expected unchanged string not to trigger change")
	}
	if !HasTextChanged("Hello", b) {
		t.Fatal("expected different text to report changed")
	}
}

func TestAvailableLanguages(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows native OCR test only runs on Windows")
	}

	langs, err := AvailableLanguages()
	if err != nil {
		t.Fatalf("AvailableLanguages failed: %v", err)
	}
	if len(langs) == 0 {
		t.Fatal("expected at least one installed Windows OCR language")
	}
	for _, l := range langs {
		if l.Tag == "" || l.DisplayName == "" {
			t.Fatalf("expected non-empty tag and display name, got %+v", l)
		}
	}
}

func TestWindowsRecognizerLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows native OCR test only runs on Windows")
	}

	langs, err := AvailableLanguages()
	if err != nil {
		t.Fatalf("AvailableLanguages failed: %v", err)
	}
	if len(langs) == 0 {
		t.Fatal("expected at least one installed Windows OCR language")
	}

	rec, err := NewRecognizer()
	if err != nil {
		t.Fatalf("NewRecognizer failed: %v", err)
	}
	defer func() {
		if err := rec.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	}()

	img := image.NewRGBA(image.Rect(0, 0, 120, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rec.SetLanguage(langs[0].Tag)
	if _, err := rec.Recognize(ctx, img); err != nil {
		t.Fatalf("Recognize with explicit lang %q failed: %v", langs[0].Tag, err)
	}

	rec.SetLanguage("")
	if _, err := rec.Recognize(ctx, img); err != nil {
		t.Fatalf("Recognize with default lang failed: %v", err)
	}
}
