package window

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestVirtualScreenBounds(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only screen metrics test")
	}

	b := VirtualScreenBounds()
	if b.Width <= 0 || b.Height <= 0 {
		t.Fatalf("expected positive virtual screen bounds, got %+v", b)
	}
}

func TestListenGlobalHotkeyLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only global hotkey test")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Use an uncommon combo + high ID to avoid colliding with real desktop shortcuts.
	if err := ListenGlobalHotkey(ctx, 999, ModControl|ModAlt|ModShift|ModNoRepeat, VkT, nil); err != nil {
		t.Fatalf("ListenGlobalHotkey failed: %v", err)
	}

	cancel()
	time.Sleep(30 * time.Millisecond)
}
