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
	VkS         uint32 = 0x53
	VkT         uint32 = 0x54

	wmQuit   = 0x0012
	wmHotkey = 0x0312
)

// HotkeyBinding defines a single global Windows hotkey registration.
type HotkeyBinding struct {
	ID        int
	Modifiers uint32
	VK        uint32
	OnTrigger func()
}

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

// ListenGlobalHotkeys registers all bindings on one locked OS thread so each
// shortcut operates independently until ctx is cancelled. It returns a per-binding
// error slice aligned with bindings.
func ListenGlobalHotkeys(ctx context.Context, bindings []HotkeyBinding) []error {
	if len(bindings) == 0 {
		return nil
	}

	ready := make(chan []error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		threadID, _, _ := procGetCurrentThreadId.Call()
		errs := make([]error, len(bindings))
		handlers := make(map[int]func(), len(bindings))
		registered := make([]int, 0, len(bindings))

		for i, b := range bindings {
			ret, _, callErr := procRegisterHotKey.Call(0, uintptr(b.ID), uintptr(b.Modifiers), uintptr(b.VK))
			if ret == 0 {
				errs[i] = fmt.Errorf("register hotkey %d: %w", b.ID, callErr)
				continue
			}
			registered = append(registered, b.ID)
			if b.OnTrigger != nil {
				handlers[b.ID] = b.OnTrigger
			}
		}

		defer func() {
			for _, id := range registered {
				_, _, _ = procUnregisterHotKey.Call(0, uintptr(id))
			}
		}()

		ready <- errs
		if len(registered) == 0 {
			return
		}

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
			if msg.Message == wmHotkey {
				if fn, ok := handlers[int(msg.WParam)]; ok && fn != nil {
					go fn()
				}
			}
		}
	}()

	return <-ready
}

// ListenGlobalHotkey registers a single Windows system-wide hotkey and invokes onTrigger until ctx is cancelled.
func ListenGlobalHotkey(ctx context.Context, id int, modifiers, vk uint32, onTrigger func()) error {
	errs := ListenGlobalHotkeys(ctx, []HotkeyBinding{
		{
			ID:        id,
			Modifiers: modifiers,
			VK:        vk,
			OnTrigger: onTrigger,
		},
	})
	if len(errs) == 0 {
		return nil
	}
	return errs[0]
}
