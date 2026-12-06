//go:build windows

package window

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ModAlt      uint32 = 0x0001
	ModControl  uint32 = 0x0002
	ModShift    uint32 = 0x0004
	ModNoRepeat uint32 = 0x4000
	VkT         uint32 = 0x54

	wmQuit   = 0x0012
	wmHotkey = 0x0312
)

type point struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

var (
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadId = kernel32.NewProc("GetCurrentThreadId")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
)

// ListenGlobalHotkey registers a Windows system-wide hotkey and invokes onTrigger until ctx is cancelled.
func ListenGlobalHotkey(ctx context.Context, id int, modifiers, vk uint32, onTrigger func()) error {
	ready := make(chan error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		threadID, _, _ := procGetCurrentThreadId.Call()
		ret, _, callErr := procRegisterHotKey.Call(0, uintptr(id), uintptr(modifiers), uintptr(vk))
		if ret == 0 {
			ready <- fmt.Errorf("register hotkey %d: %w", id, callErr)
			return
		}
		defer func() {
			_, _, _ = procUnregisterHotKey.Call(0, uintptr(id))
		}()

		ready <- nil

		stopDone := make(chan struct{})
		defer close(stopDone)
		go func() {
			select {
			case <-ctx.Done():
				_, _, _ = procPostThreadMessageW.Call(threadID, wmQuit, 0, 0)
			case <-stopDone:
			}
		}()

		var msg winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			if msg.Message == wmHotkey && int(msg.WParam) == id && onTrigger != nil {
				go onTrigger()
			}
		}
	}()

	return <-ready
}
