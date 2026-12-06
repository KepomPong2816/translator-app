package ocr

import (
	"context"
	"image"
	"strings"
)

// Recognizer extracts text from a captured screen image.
type Recognizer interface {
	Recognize(ctx context.Context, img image.Image) (string, error)
	Close() error
}

// NormalizeText trims surrounding whitespace and collapses consecutive whitespace
// so minor OCR spacing jitter does not trigger redundant API calls.
func NormalizeText(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return strings.Join(fields, " ")
}

// HasTextChanged compares a newly normalized string against the previous normalized string.
// Empty text never counts as a new dialog update.
func HasTextChanged(prevNormalized, nextNormalized string) bool {
	if nextNormalized == "" {
		return false
	}
	return nextNormalized != prevNormalized
}
