//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"github.com/lxn/win"
)

const windowTitle = "SRT Cleaner v" + appVersion

var procCreateMutex = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW")

// alreadyRunning reports whether another SRT Cleaner is open, and if so
// brings its window to the front. Two copies would overwrite each other's
// settings and could clean the same file twice.
func alreadyRunning() bool {
	name, _ := syscall.UTF16PtrFromString(`Local\SRTCleaner.SingleInstance`)
	// the handle is kept for the life of the process on purpose
	h, _, err := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 || err != syscall.ERROR_ALREADY_EXISTS {
		return false
	}
	title, _ := syscall.UTF16PtrFromString(windowTitle)
	if hwnd := win.FindWindow(nil, title); hwnd != 0 {
		if win.IsIconic(hwnd) {
			win.ShowWindow(hwnd, win.SW_RESTORE)
		}
		win.SetForegroundWindow(hwnd)
	}
	return true
}
