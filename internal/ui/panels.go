package ui

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"

	"zk-attendance-admin-recovery/internal/zk"
)

// attModel feeds the per-user attendance window.
type attModel struct {
	walk.TableModelBase
	rows []zk.Attendance
}

func (m *attModel) RowCount() int { return len(m.rows) }

func (m *attModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.rows) {
		return ""
	}
	a := m.rows[row]
	switch col {
	case 0:
		return a.Time.Format("2006-01-02 15:04:05")
	case 1:
		return a.Status
	case 2:
		return a.Punch
	}
	return ""
}

// showInfo opens the device card after reading it fresh.
func (a *app) showInfo() {
	if a.dev == nil || a.busy {
		return
	}
	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Reading device info…"))
	go func() {
		in, err := d.Info()
		net, _ := d.NetworkParams()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Device info unavailable"), err)
				return
			}
			a.setStatus(a.dotGreen, Tf("Connected · %s · FW %s", in.Serial, in.Firmware))
			a.infoDialog(in, net)
		})
	}()
}

func (a *app) infoDialog(in zk.Info, net zk.NetworkParams) {
	rows := []declarative.Widget{}
	add := func(k, v string) {
		if v == "" {
			v = "—"
		}
		rows = append(rows, declarative.Composite{
			Layout: declarative.HBox{MarginsZero: true, Spacing: 14},
			Children: []declarative.Widget{
				declarative.Label{Text: k, MinSize: declarative.Size{Width: 150}, TextColor: inkMuted},
				declarative.Label{Text: v, TextColor: ink},
			},
		})
	}
	add("Serial number", in.Serial)
	add("Model / platform", in.Platform)
	add("Firmware", in.Firmware)
	add("Device name", trimSpace(in.DeviceName))
	add("MAC address", in.MAC)
	add("IP address", net.IP)
	add("Subnet mask", net.Mask)
	add("Gateway", net.Gateway)
	if !in.Time.IsZero() {
		add("Device clock", in.Time.Format("2006-01-02 15:04:05"))
	}
	add("Users", usedCap(in.Users, in.UsersCap))
	add("Fingerprint templates", usedCap(in.Fingers, in.FingersCap))
	add("Attendance records", usedCap(in.Records, in.RecordsCap))
	add("Cards in use", fmt.Sprint(in.Cards))
	if in.Faces > 0 || in.FacesCap > 0 {
		add("Faces", usedCap(in.Faces, in.FacesCap))
	}

	var dlg *walk.Dialog
	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("Device info"),
		Size:     declarative.Size{Width: px(480), Height: px(440)},
		MinSize:  declarative.Size{Width: px(420), Height: px(360)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 18, Top: 16, Right: 18, Bottom: 12}, Spacing: 10},
		Children: []declarative.Widget{
			declarative.Composite{Layout: declarative.VBox{Spacing: 7}, Children: rows},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90},
						OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Device info"), err)
		return
	}
	dlg.Run()
}

func usedCap(used, cap int) string {
	if cap <= 0 {
		return fmt.Sprint(used)
	}
	return fmt.Sprintf("%d / %d  (%d%%)", used, cap, used*100/cap)
}

func trimSpace(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r != ' ' {
			out = append(out, r)
		}
	}
	return string(out)
}

// showAttendance opens one user's punches. The device has no per-user query, so
// the whole log is read once and kept for the session.
func (a *app) showAttendance(u zk.User) {
	d := a.dev
	if d == nil || a.busy {
		return
	}
	if a.att != nil {
		a.attendanceDialog(u)
		return
	}
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Reading the attendance log…"))
	a.log("reading the attendance log (the device has no per-user query)")
	go func() {
		att, err := d.Attendance()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Attendance unavailable"), err)
				return
			}
			a.att = att
			a.setStatus(a.dotGreen, Tf("Connected · attendance log read (%d records)", len(att)))
			a.attendanceDialog(u)
		})
	}()
}

func (a *app) attendanceDialog(u zk.User) {
	rows := make([]zk.Attendance, 0, 64)
	legacyKey := strconv.Itoa(int(u.UID)) // 8-byte records key on the UID
	for _, r := range a.att {
		if r.UserID == u.UserID || (r.UID == u.UID && r.UserID == legacyKey) {
			rows = append(rows, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Time.After(rows[j].Time) })

	m := &attModel{rows: rows}
	var dlg *walk.Dialog
	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    Tf("Attendance · user %s (%s)", u.UserID, displayName(u)),
		Size:     declarative.Size{Width: px(620), Height: px(540)},
		MinSize:  declarative.Size{Width: px(480), Height: px(360)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 14, Top: 12, Right: 14, Bottom: 12}, Spacing: 8},
		Children: []declarative.Widget{
			declarative.TextLabel{
				Text:      Tf("%d record(s), newest first", len(rows)),
				Font:      declarative.Font{Family: "Segoe UI", PointSize: 10, Bold: true},
				TextColor: ink,
			},
			declarative.TableView{
				Model:            m,
				AlternatingRowBG: true,
				StretchFactor:    1,
				Columns: []declarative.TableViewColumn{
					{Title: T("Time"), Width: px(190)},
					{Title: T("Status"), Width: px(90)},
					{Title: T("Punch"), Width: px(90)},
				},
			},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.Label{
						Text:      T("Status and punch are the device's raw codes; their meaning depends on how the terminal is configured."),
						TextColor: inkMuted,
					},
					declarative.HSpacer{},
					declarative.PushButton{Text: T("Export CSV…"), MinSize: declarative.Size{Width: 120},
						OnClicked: func() { a.exportAttendance(rows, "attendance-"+u.UserID+".csv") }},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90},
						OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Attendance"), err)
		return
	}
	dlg.Run()
}
