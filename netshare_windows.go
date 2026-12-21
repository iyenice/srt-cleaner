//go:build windows

package main

import (
	"errors"
	"os"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	netapi32          = windows.NewLazySystemDLL("netapi32.dll")
	procNetShareEnum  = netapi32.NewProc("NetShareEnum")
	procNetApiBufFree = netapi32.NewProc("NetApiBufferFree")
	mpr               = windows.NewLazySystemDLL("mpr.dll")
	procWNetAddConn3  = mpr.NewProc("WNetAddConnection3W")
)

type shareInfo1 struct {
	Netname *uint16
	Type    uint32
	Remark  *uint16
}

type netResource struct {
	Scope, Type, DisplayType, Usage uint32
	LocalName, RemoteName           *uint16
	Comment, Provider               *uint16
}

const (
	stypeDiskTree      = 0
	stypeSpecial       = 0x80000000
	resourceTypeAny    = 0
	resourceTypeDisk   = 1
	connectInteractive = 0x08
	connectPrompt      = 0x10
	errorMoreData      = 234
	errorCancelled     = 1223
)

// listShares returns the visible disk shares of \\server (no admin $ shares).
func listShares(server string) ([]string, error) {
	srv, _ := syscall.UTF16PtrFromString(`\\` + strings.Trim(server, `\/ `))
	var buf *shareInfo1
	var read, total, resume uint32
	rc, _, _ := procNetShareEnum.Call(uintptr(unsafe.Pointer(srv)), 1, uintptr(unsafe.Pointer(&buf)),
		0xFFFFFFFF, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	if buf != nil {
		defer procNetApiBufFree.Call(uintptr(unsafe.Pointer(buf)))
	}
	if rc != 0 && rc != errorMoreData {
		return nil, syscall.Errno(rc)
	}
	var out []string
	if buf == nil {
		read = 0
	}
	for _, si := range unsafe.Slice(buf, read) {
		if si.Type&stypeSpecial != 0 || si.Type&0xFF != stypeDiskTree {
			continue
		}
		name := utf16PtrToString(si.Netname)
		if strings.HasSuffix(name, "$") {
			continue
		}
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

// needsLogin: errors that Windows' own credential prompt can fix.
func needsLogin(err error) bool {
	var en syscall.Errno
	if errors.As(err, &en) {
		switch en {
		case 5, 86, 1326, 1244, 1327, 1331, 1907, 2202, 1385:
			return true
		}
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return needsLogin(pe.Err)
	}
	return false
}

// promptLogin shows the standard Windows "Enter network credentials" box
// for \\server (or \\server\share) and remembers the login for this session.
// Returns cancelled=true if the user closed the box.
func promptLogin(hwnd uintptr, unc string) (cancelled bool, err error) {
	unc = strings.TrimRight(unc, `\`)
	parts := strings.Split(strings.TrimLeft(unc, `\`), `\`)
	remote := `\\` + parts[0] + `\IPC$`
	typ := uint32(resourceTypeAny)
	if len(parts) > 1 {
		remote = `\\` + parts[0] + `\` + parts[1]
		typ = resourceTypeDisk
	}
	rp, _ := syscall.UTF16PtrFromString(remote)
	nr := netResource{Type: typ, RemoteName: rp}
	rc, _, _ := procWNetAddConn3.Call(hwnd, uintptr(unsafe.Pointer(&nr)), 0, 0, connectInteractive|connectPrompt)
	switch rc {
	case 0, 85, 1202: // ok, already connected, remembered
		return false, nil
	case errorCancelled:
		return true, nil
	}
	return false, syscall.Errno(rc)
}

// listSubdirs lists folders inside a path (skipping Synology housekeeping folders).
func listSubdirs(p string) ([]string, error) {
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && !skipDir(e.Name()) && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

func friendlyNetErr(err error) string {
	var en syscall.Errno
	if errors.As(err, &en) {
		switch en {
		case 53, 67:
			return "server not found on the network (check the name, or try its IP address)"
		case 1219:
			return "Windows is already connected to this server with a different user; disconnect it in Explorer first"
		case 5, 1326, 86:
			return "access denied: wrong user name or password"
		case 2114:
			return "server is not sharing files (is SMB enabled?)"
		}
	}
	return err.Error()
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var s []uint16
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 2) {
		c := *(*uint16)(ptr)
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}
