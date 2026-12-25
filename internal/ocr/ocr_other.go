//go:build !windows

package ocr

import "errors"

// AvailableLanguages returns nil on non-Windows platforms.
func AvailableLanguages() ([]LanguageInfo, error) {
	return nil, nil
}

// NewRecognizer returns an error on non-Windows platforms.
func NewRecognizer() (Recognizer, error) {
	return nil, errors.New("native Windows OCR is only supported on Windows")
}
