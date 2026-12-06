//go:build !windows

package ocr

import "errors"

// NewRecognizer returns an error on non-Windows platforms.
func NewRecognizer() (Recognizer, error) {
	return nil, errors.New("native Windows OCR is only supported on Windows")
}
