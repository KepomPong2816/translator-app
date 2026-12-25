package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAuthStorageRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ScreenDialogTranslator", "auth.dat")
	want := AuthState{
		BaseURL: "https://api.example.com/",
		Token:   "secret-bearer-token-98765",
	}

	if err := SaveAuthToPath(path, want); err != nil {
		t.Fatalf("SaveAuthToPath failed: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved auth file: %v", err)
	}
	if runtime.GOOS == "windows" && bytes.Contains(raw, []byte(want.Token)) {
		t.Fatal("expected DPAPI-encrypted auth file not to contain plaintext token")
	}

	got, err := LoadAuthFromPath(path)
	if err != nil {
		t.Fatalf("LoadAuthFromPath failed: %v", err)
	}
	if got.BaseURL != "https://api.example.com" || got.Token != want.Token {
		t.Fatalf("unexpected auth state: got %+v", got)
	}

	if err := ClearAuthAtPath(path); err != nil {
		t.Fatalf("ClearAuthAtPath failed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected auth file to be removed, got err=%v", err)
	}

	empty, err := LoadAuthFromPath(path)
	if err != nil {
		t.Fatalf("expected nil error for missing auth file, got %v", err)
	}
	if empty.BaseURL != "" || empty.Token != "" {
		t.Fatalf("expected empty AuthState after clear, got %+v", empty)
	}
}
