//go:build !windows

package main

import (
	"io/fs"
	"strings"
)

func isHidden(de fs.DirEntry) bool { return strings.HasPrefix(de.Name(), ".") }
