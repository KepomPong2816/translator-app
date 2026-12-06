//go:build !windows

package window

import "context"

const (
	ModAlt      uint32 = 0x0001
	ModControl  uint32 = 0x0002
	ModShift    uint32 = 0x0004
	ModNoRepeat uint32 = 0x4000
	VkT         uint32 = 0x54
)

// ListenGlobalHotkey is a no-op on non-Windows platforms.
func ListenGlobalHotkey(_ context.Context, _ int, _, _ uint32, _ func()) error {
	return nil
}
