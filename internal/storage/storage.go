package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AuthState stores the backend base URL and bearer token encrypted at rest on Windows.
type AuthState struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
}

// DefaultAuthPath returns the default per-user credential path (%APPDATA%\ScreenDialogTranslator\auth.dat on Windows).
func DefaultAuthPath() (string, error) {
	base := strings.TrimSpace(os.Getenv("APPDATA"))
	if base == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve config dir: %w", err)
		}
		base = dir
	}
	return filepath.Join(base, "ScreenDialogTranslator", "auth.dat"), nil
}

// SaveAuth persists state to the default per-user auth file.
func SaveAuth(state AuthState) error {
	path, err := DefaultAuthPath()
	if err != nil {
		return err
	}
	return SaveAuthToPath(path, state)
}

// LoadAuth reads state from the default per-user auth file.
func LoadAuth() (AuthState, error) {
	path, err := DefaultAuthPath()
	if err != nil {
		return AuthState{}, err
	}
	return LoadAuthFromPath(path)
}

// ClearAuth removes the default per-user auth file if it exists.
func ClearAuth() error {
	path, err := DefaultAuthPath()
	if err != nil {
		return err
	}
	return ClearAuthAtPath(path)
}

// SaveAuthToPath encrypts (via Windows DPAPI on Windows) and writes state to path.
// If state.Token is empty, any existing file at path is removed.
func SaveAuthToPath(path string, state AuthState) error {
	state.BaseURL = strings.TrimRight(strings.TrimSpace(state.BaseURL), "/")
	state.Token = strings.TrimSpace(state.Token)
	if state.Token == "" {
		return ClearAuthAtPath(path)
	}

	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal auth state: %w", err)
	}

	encrypted, err := protect(raw)
	if err != nil {
		return fmt.Errorf("protect auth state: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create auth dir: %w", err)
	}
	if err := os.WriteFile(path, encrypted, 0600); err != nil {
		return fmt.Errorf("write auth file: %w", err)
	}
	return nil
}

// LoadAuthFromPath reads and decrypts state from path. Missing files return an empty AuthState and nil error.
func LoadAuthFromPath(path string) (AuthState, error) {
	ciphertext, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AuthState{}, nil
		}
		return AuthState{}, fmt.Errorf("read auth file: %w", err)
	}
	if len(ciphertext) == 0 {
		return AuthState{}, nil
	}

	raw, err := unprotect(ciphertext)
	if err != nil {
		return AuthState{}, fmt.Errorf("unprotect auth state: %w", err)
	}

	var state AuthState
	if err := json.Unmarshal(raw, &state); err != nil {
		return AuthState{}, fmt.Errorf("unmarshal auth state: %w", err)
	}
	state.BaseURL = strings.TrimRight(strings.TrimSpace(state.BaseURL), "/")
	state.Token = strings.TrimSpace(state.Token)
	return state, nil
}

// ClearAuthAtPath deletes path if it exists.
func ClearAuthAtPath(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove auth file: %w", err)
	}
	return nil
}
