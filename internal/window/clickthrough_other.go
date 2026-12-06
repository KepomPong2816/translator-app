//go:build !windows

package window

// SetClickThrough is a no-op on non-Windows platforms.
func SetClickThrough(_ string, _ bool) error {
	return nil
}

// SetExcludeFromCapture is a no-op on non-Windows platforms.
func SetExcludeFromCapture(_ string, _ bool) error {
	return nil
}

// GetWindowRect returns an empty rect on non-Windows platforms.
func GetWindowRect(_ string) (Rect, error) {
	return Rect{}, nil
}

// SetWindowBounds is a no-op on non-Windows platforms.
func SetWindowBounds(_ string, _ Rect, _ bool) error {
	return nil
}

// VirtualScreenBounds returns an empty rect on non-Windows platforms.
func VirtualScreenBounds() Rect {
	return Rect{}
}
