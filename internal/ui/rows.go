package ui

import (
	"github.com/lxn/walk/declarative"

	"zk-attendance-admin-recovery/internal/i18n"
)

// rowOrder lays a one-line row of controls in the order the active language
// reads it. The tab pages are not mirrored (see tabs.go), so walk still places
// their children left to right; for Persian the row is reversed here so the
// first control — the label — ends up on the right.
func rowOrder(children []declarative.Widget) []declarative.Widget {
	if !i18n.IsPersian() {
		return children
	}
	out := make([]declarative.Widget, len(children))
	for i, c := range children {
		out[len(children)-1-i] = c
	}
	return out
}
