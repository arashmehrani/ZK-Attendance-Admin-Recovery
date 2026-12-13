package ui

import (
	"syscall"

	"github.com/lxn/walk"
	"github.com/lxn/win"
)

// A mirrored form (WS_EX_LAYOUTRTL) gives Persian its natural composition, but
// the common tab control inherits that mirroring and then clips its headers: it
// measures the titles in one direction and paints them in the other, so every
// label loses its leading half.
//
// The fix is to stop the tab widget from passing the mirroring down
// (WS_EX_NOINHERITLAYOUT). That leaves the tab control itself in a plain
// left-to-right space, where its headers measure and paint the same way. The
// pages are then mirrored back one by one, because they are children of the tab
// widget too and would otherwise be the only part of the window that reads
// left-to-right.
const (
	wsExNoInheritLayout = 0x00100000
	// WS_EX_LAYOUTRTL is exported by lxn/win as win.WS_EX_LAYOUTRTL.
)

func unmirrorTabHeaders(w walk.Container) {
	children := w.Children()
	for i := 0; i < children.Len(); i++ {
		c := children.At(i)
		if cont, ok := c.(walk.Container); ok {
			unmirrorTabHeaders(cont)
		}
		tw, ok := c.(*walk.TabWidget)
		if !ok {
			continue
		}
		setExStyle(tw.Handle(), wsExNoInheritLayout)
		if h := findTabControl(tw.Handle()); h != 0 {
			setExStyle(h, 0)
			win.SetWindowPos(h, 0, 0, 0, 0, 0,
				win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_FRAMECHANGED)
		}

	}
}

// setExStyle replaces the extended style bits in mask-safe fashion: the flags
// passed in are added, and the ones this package manages are cleared first.
func setExStyle(h win.HWND, flags int32) {
	if h == 0 {
		return
	}
	const managed = wsExNoInheritLayout | win.WS_EX_LAYOUTRTL
	style := win.GetWindowLong(h, win.GWL_EXSTYLE)
	style &= ^int32(managed)
	style |= flags
	win.SetWindowLong(h, win.GWL_EXSTYLE, style)
	win.SetWindowPos(h, 0, 0, 0, 0, 0,
		win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_FRAMECHANGED)
}

// findTabControl returns the SysTabControl32 child of a walk TabWidget. walk
// keeps that handle private, so the tree is searched by class name.
func findTabControl(parent win.HWND) win.HWND {
	var found win.HWND
	cb := syscall.NewCallback(func(h win.HWND, _ uintptr) uintptr {
		var buf [64]uint16
		n, err := win.GetClassName(h, &buf[0], len(buf))
		if err == nil && n > 0 && syscall.UTF16ToString(buf[:n]) == "SysTabControl32" {
			found = h
			return 0 // stop enumerating
		}
		return 1
	})
	win.EnumChildWindows(parent, cb, 0)
	return found
}
