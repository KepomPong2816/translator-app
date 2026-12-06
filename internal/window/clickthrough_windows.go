//go:build windows

package window

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gwlExStyle      = -20
	wsExTransparent = 0x00000020
	wsExLayered     = 0x00080000

	wdaNone               = 0x00000000
	wdaExcludeFromCapture = 0x00000011

	hwndTopmost   = ^uintptr(0)
	swpNoActivate = 0x0010
	swpShowWindow = 0x0040

	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procGetWindowLongPtr         = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtr         = user32.NewProc("SetWindowLongPtrW")
	procSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
)

func findWindow(windowTitle string) (uintptr, error) {
	titlePtr, err := syscall.UTF16PtrFromString(windowTitle)
	if err != nil {
		return 0, err
	}
	hwnd, _, callErr := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd == 0 {
		return 0, fmt.Errorf("window %q not found: %v", windowTitle, callErr)
	}
	return hwnd, nil
}

// SetClickThrough toggles WS_EX_TRANSPARENT | WS_EX_LAYERED on the window matching windowTitle
// so mouse events pass through the overlay to underlying games/apps.
func SetClickThrough(windowTitle string, enabled bool) error {
	hwnd, err := findWindow(windowTitle)
	if err != nil {
		return err
	}

	idx := int32(gwlExStyle)
	style, _, _ := procGetWindowLongPtr.Call(hwnd, uintptr(idx))
	if enabled {
		style |= wsExLayered | wsExTransparent
	} else {
		style &^= wsExTransparent
	}

	ret, _, setErr := procSetWindowLongPtr.Call(hwnd, uintptr(idx), style)
	if ret == 0 && setErr != nil && setErr != windows.ERROR_SUCCESS {
		return fmt.Errorf("set window style: %w", setErr)
	}
	return nil
}

// SetExcludeFromCapture prevents screen capture APIs from capturing the overlay window itself.
func SetExcludeFromCapture(windowTitle string, exclude bool) error {
	hwnd, err := findWindow(windowTitle)
	if err != nil {
		return err
	}

	affinity := uintptr(wdaNone)
	if exclude {
		affinity = uintptr(wdaExcludeFromCapture)
	}
	ret, _, callErr := procSetWindowDisplayAffinity.Call(hwnd, affinity)
	if ret == 0 {
		return fmt.Errorf("set window display affinity: %w", callErr)
	}
	return nil
}

// GetWindowRect returns the current physical screen bounds of the named window.
func GetWindowRect(windowTitle string) (Rect, error) {
	hwnd, err := findWindow(windowTitle)
	if err != nil {
		return Rect{}, err
	}

	var r winRect
	ret, _, callErr := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ret == 0 {
		return Rect{}, fmt.Errorf("get window rect: %w", callErr)
	}
	return Rect{
		X:      int(r.Left),
		Y:      int(r.Top),
		Width:  int(r.Right - r.Left),
		Height: int(r.Bottom - r.Top),
	}, nil
}

// SetWindowBounds moves and resizes the named topmost window in physical screen coordinates.
func SetWindowBounds(windowTitle string, rect Rect, activate bool) error {
	hwnd, err := findWindow(windowTitle)
	if err != nil {
		return err
	}

	flags := uintptr(swpShowWindow)
	if !activate {
		flags |= uintptr(swpNoActivate)
	}

	ret, _, callErr := procSetWindowPos.Call(
		hwnd,
		hwndTopmost,
		uintptr(int32(rect.X)),
		uintptr(int32(rect.Y)),
		uintptr(int32(rect.Width)),
		uintptr(int32(rect.Height)),
		flags,
	)
	if ret == 0 {
		return fmt.Errorf("set window pos: %w", callErr)
	}
	return nil
}

// VirtualScreenBounds returns the combined bounds of all active monitors in physical pixels.
func VirtualScreenBounds() Rect {
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)

	width := int(int32(w))
	height := int(int32(h))
	if width <= 0 || height <= 0 {
		pw, _, _ := procGetSystemMetrics.Call(smCXScreen)
		ph, _, _ := procGetSystemMetrics.Call(smCYScreen)
		return Rect{X: 0, Y: 0, Width: int(int32(pw)), Height: int(int32(ph))}
	}

	return Rect{
		X:      int(int32(x)),
		Y:      int(int32(y)),
		Width:  width,
		Height: height,
	}
}
