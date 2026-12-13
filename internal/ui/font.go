package ui

import (
	_ "embed"
	"fmt"
	"unsafe"

	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"

	"zk-attendance-admin-recovery/internal/i18n"
)

// The Persian face is compiled into the executable and handed to GDI from
// memory, so the program keeps its "one file, no install" promise: nothing is
// written to C:\Windows\Fonts and no font may be missing on a customer machine.
// Vazirmatn is the OFL-licensed successor of the Vazir family; its license
// ships in assets/OFL.txt and is listed in THIRD-PARTY-NOTICES.md.
//
// Keep these package-level and never re-slice them: AddFontMemResourceEx holds
// the pointer for the life of the process.
//
//go:embed assets/Vazirmatn-Regular.ttf
var vazirRegular []byte

//go:embed assets/Vazirmatn-Bold.ttf
var vazirBold []byte

const (
	vazirFamily   = "Vazirmatn"
	latinFamily   = "Segoe UI"
	baseFontPoint = 9
)

// registerFonts loads both faces into the process. It must run before any
// window is created, or every control is measured with the Latin fallback.
func registerFonts() error {
	for _, f := range []struct {
		name string
		data []byte
	}{{"regular", vazirRegular}, {"bold", vazirBold}} {
		if len(f.data) == 0 {
			return fmt.Errorf("embedded %s font is empty", f.name)
		}
		var n uint32
		h := win.AddFontMemResourceEx(uintptr(unsafe.Pointer(&f.data[0])), uint32(len(f.data)), nil, &n)
		if h == 0 || n == 0 {
			return fmt.Errorf("GDI refused the embedded %s font", f.name)
		}
	}
	return nil
}

// uiFamily is the typeface used for interface text: Vazir for Persian, Segoe UI
// for English.
func uiFamily() string {
	if i18n.IsPersian() {
		return vazirFamily
	}
	return latinFamily
}

// declFont builds a declarative font in the active family, so a control that
// needs a different size or weight does not pin itself to one language.
func declFont(size int, bold bool) declarative.Font {
	return declarative.Font{Family: uiFamily(), PointSize: size, Bold: bold}
}

// windowFont is the inherited font of a window or dialog. Children that do not
// ask for their own font pick it up through WidgetBase.Font().
func windowFont() declarative.Font { return declFont(baseFontPoint, false) }

// rtl reports whether the layout must be mirrored.
func rtl() bool { return i18n.IsPersian() }
