package ui

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
)

// A second copy would fight over profiles.db and, more visibly, leave a window
// behind when the user closes "the" app. One named mutex per session decides who
// owns the program; the loser hands focus to the winner and exits.
const (
	instanceMutex  = "Local\\zk-attendance-admin-recovery"
	errorNameTaken = 183 // ERROR_ALREADY_EXISTS
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modUser32   = syscall.NewLazyDLL("user32.dll")

	procCreateMutexW   = modKernel32.NewProc("CreateMutexW")
	procCloseHandle    = modKernel32.NewProc("CloseHandle")
	procEnumWindows    = modUser32.NewProc("EnumWindows")
	procGetWindowTextW = modUser32.NewProc("GetWindowTextW")
)

// instanceHandle keeps the mutex alive for the life of the process.
var instanceHandle uintptr

// ClaimSingleInstance reports whether this process is the only copy running. A
// false result means another copy already owns the name.
func ClaimSingleInstance() bool {
	name, err := syscall.UTF16PtrFromString(instanceMutex)
	if err != nil {
		return true
	}
	h, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return true // cannot tell; starting is safer than refusing
	}
	// The handle is kept open: it must live as long as the process for the
	// name to stay taken.
	if errno, ok := callErr.(syscall.Errno); ok && errno == errorNameTaken {
		return false
	}
	instanceHandle = h
	return true
}

// FocusExistingWindow brings the copy that already runs to the front.
func FocusExistingWindow() bool {
	var found win.HWND
	cb := syscall.NewCallback(func(h win.HWND, _ uintptr) uintptr {
		if !win.IsWindowVisible(h) {
			return 1
		}
		var buf [256]uint16
		n, _, _ := procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return 1
		}
		title := syscall.UTF16ToString(buf[:n])
		if strings.HasPrefix(title, appName) {
			found = h
			return 0 // stop enumerating
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if found == 0 {
		return false
	}
	win.ShowWindow(found, win.SW_RESTORE)
	win.SetForegroundWindow(found)
	return true
}

// ReleaseSingleInstance gives up the name. The language switch needs it: it
// starts the replacement process before this one exits, and the new copy must
// not mistake it for a second manual launch.
func ReleaseSingleInstance() {
	if instanceHandle != 0 {
		procCloseHandle.Call(instanceHandle)
		instanceHandle = 0
	}
}
