package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"

	"zk-attendance-admin-recovery/internal/zk"
)

// log appends one timestamped line to the protocol log. Safe from any goroutine.
func (a *app) log(format string, args ...any) {
	line := time.Now().Format("15:04:05.000") + "  " + fmt.Sprintf(format, args...) + "\r\n"
	a.mw.Synchronize(func() {
		a.logText.AppendText(line)
		n := a.logText.TextLength()
		a.logText.SetTextSelection(n, n)
		a.logText.ScrollToCaret()
	})
}

func (a *app) info(title, text string) {
	walk.MsgBox(a.mw, title, text, walk.MsgBoxOK|walk.MsgBoxIconInformation)
}

func (a *app) fail(title string, err error) {
	walk.MsgBox(a.mw, title, explain(err), walk.MsgBoxOK|walk.MsgBoxIconError)
}

// problem shows a validation message verbatim; it is not an error value, so it
// keeps its capitalisation and punctuation.
func (a *app) problem(title, text string) {
	walk.MsgBox(a.mw, title, text, walk.MsgBoxOK|walk.MsgBoxIconWarning)
}

func (a *app) confirm(title, text string) bool {
	return walk.MsgBox(a.mw, title, text, walk.MsgBoxYesNo|walk.MsgBoxIconQuestion|walk.MsgBoxDefButton2) == walk.DlgCmdYes
}

// summary is the one-line status-bar form of an error. explain() carries the
// detail, in the dialog: a long status string would widen the window.
func summary(err error) string {
	switch {
	case errors.Is(err, zk.ErrDial):
		return T("Device unreachable")
	case errors.Is(err, zk.ErrPort):
		return T("Serial port unavailable")
	case errors.Is(err, zk.ErrUnauthorized):
		return T("Comm key rejected")
	case errors.Is(err, zk.ErrVerifyFailed):
		return T("Write not verified — failure")
	case errors.Is(err, zk.ErrDeviceSilent):
		return T("Device returns no data")
	case errors.Is(err, zk.ErrCommandFailed):
		return T("Device rejected the command")
	case errors.Is(err, zk.ErrProtocol):
		return T("Unexpected reply from the device")
	}
	s := err.Error()
	if r := []rune(s); len(r) > 70 {
		s = string(r[:70]) + "..."
	}
	return s
}

// openURL hands the link to the shell. Used by the header, the Help menu and
// the About dialog.
func (a *app) openURL(url string) {
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err != nil {
		a.log("cannot open %s: %v", url, err)
	}
}

// showAbout is the release card: what this is, which version, who wrote it.
func (a *app) showAbout() {
	var dlg *walk.Dialog
	var okBtn *walk.PushButton
	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("About") + " " + appName,
		Size:     declarative.Size{Width: px(420), Height: px(300)},
		MinSize:  declarative.Size{Width: px(380), Height: px(280)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 20, Top: 18, Right: 20, Bottom: 12}, Spacing: 8},
		Children: []declarative.Widget{
			declarative.TextLabel{
				Text:      appName,
				Font:      declarative.Font{Family: "Segoe UI", PointSize: 15, Bold: true},
				TextColor: ink,
			},
			declarative.Label{Text: Tf("Version %s", appVersion), TextColor: inkMuted},
			declarative.Label{Text: T("Users, attendance and administrator access on ZKTeco terminals."), TextColor: ink},
			declarative.VSpacer{},
			declarative.Label{Text: T("Developed by Arash Mehrani"), TextColor: ink},
			declarative.LinkLabel{
				Text:            `<a href="` + githubURL + `">github.com/arashmehrani</a>`,
				OnLinkActivated: func(link *walk.LinkLabelLink) { a.openURL(link.URL()) },
			},
			declarative.Label{
				Text:      T("Independent tool, not affiliated with or endorsed by ZKTeco."),
				TextColor: inkMuted,
			},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{AssignTo: &okBtn, Text: T("OK"), MinSize: declarative.Size{Width: px(90)}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("About"), err)
		return
	}
	okBtn.SetFocus() // otherwise the GitHub link opens with a focus frame
	dlg.Run()
}
func explain(err error) string {
	switch {
	case errors.Is(err, zk.ErrDial):
		return T("Device unreachable.\n\nCheck the IP address, that the terminal is on the network, and that port 4370 is not blocked by a firewall.")
	case errors.Is(err, zk.ErrPort):
		return T("The serial port could not be opened.\n\nCheck the port name (COM3, COM4 …) in Device Manager, that no other program is using it, and that the ZKTeco USB driver is installed when connecting over USB.") + "\n\n" + err.Error()
	case errors.Is(err, zk.ErrUnauthorized):
		return T("The device rejected the comm key.\n\nThe comm key is set in the device menu (Menu → Comm → Security). If the device refuses even with the key set to 0, it cannot be recovered this way.")
	case errors.Is(err, zk.ErrCommandFailed):
		return T("The device rejected the command.") + "\n\n" + err.Error()
	case errors.Is(err, zk.ErrVerifyFailed):
		return T("FAILED — do not assume the change is on the device.\n\nThe device acknowledged the write but re-reading the user table does not show it. Some firmware silently ignores writes to a record layout it does not use.") + "\n\n" + err.Error()
	case errors.Is(err, zk.ErrProtocol):
		return T("Unexpected reply from the device.\n\nA different firmware generation, or the connection dropped mid-operation.") + "\n\n" + err.Error()
	case errors.Is(err, zk.ErrDeviceSilent):
		return T("The device is reachable and accepts the connection, but answers every query with an empty OK.\n\nThis is not a comm-key problem: the terminal's firmware is not serving its SDK/pull interface on port 4370, or something between this PC and the terminal is answering in its place.\n\nCheck on the terminal itself whether PC/SDK communication is enabled, and try the address from a PC on the same network segment.")
	}
	return err.Error()
}
