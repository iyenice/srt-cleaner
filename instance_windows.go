//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

const windowTitle = "SRT Cleaner v" + appVersion

var procCreateMutex = windows.NewLazySystemDLL("kernel32.dll").NewProc("CreateMutexW")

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
	} else {
		// another version: its title differs. Without a word it would look as
		// if the new exe did not start.
		text, _ := syscall.UTF16PtrFromString("Another version of SRT Cleaner is still open.\n\nClose it first, then start this one again.")
		win.MessageBox(0, text, title, win.MB_OK|win.MB_ICONINFORMATION|win.MB_SETFOREGROUND)
	}
	return true
}
