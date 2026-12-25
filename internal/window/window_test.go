package window

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestVirtualScreenBounds(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only screen metrics test")
	}
	if os.Getenv("CI") != "" {
		t.Skip("skipping interactive Win32 desktop test on headless CI")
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
	if os.Getenv("CI") != "" {
		t.Skip("skipping interactive Win32 desktop test on headless CI")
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

func TestListenGlobalHotkeysMultiple(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only global hotkey test")
	}
	if os.Getenv("CI") != "" {
		t.Skip("skipping interactive Win32 desktop test on headless CI")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errs := ListenGlobalHotkeys(ctx, []HotkeyBinding{
		{ID: 997, Modifiers: ModControl | ModAlt | ModShift | ModNoRepeat, VK: VkT},
		{ID: 998, Modifiers: ModControl | ModAlt | ModShift | ModNoRepeat, VK: VkS},
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("binding %d failed: %v", i, err)
		}
	}

	cancel()
	time.Sleep(30 * time.Millisecond)
}
