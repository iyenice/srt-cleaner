//go:build windows

package main

import (
	"io/fs"
	"syscall"
)

// isHidden: Explorer does not show (or count) hidden or system files by default.
func isHidden(de fs.DirEntry) bool {
	fi, err := de.Info()
	if err != nil {
		return false
	}
	if a, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return a.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
	}
	return false
}
