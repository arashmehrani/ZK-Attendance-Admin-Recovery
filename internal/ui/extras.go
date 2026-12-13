package ui

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"

	"zk-attendance-admin-recovery/internal/store"
	"zk-attendance-admin-recovery/internal/zk"
)

// ---------- profiles ----------

func (a *app) openProfiles() (*store.Profiles, error) {
	dir, err := exeDir()
	if err != nil {
		return nil, err
	}
	return store.OpenProfiles(filepath.Join(dir, "profiles.db"))
}

// loadLastProfile fills the connection fields from the most recently used one.
func (a *app) loadLastProfile() {
	p, err := a.openProfiles()
	if err != nil {
		a.log("profiles unavailable: %v", err)
		return
	}
	defer p.Close()
	pr, ok, err := p.Last()
	if err != nil || !ok {
		return
	}
	a.fillEndpoint(pr)
	a.log("last profile loaded: %s (%s)", pr.Name, pr.Host)
}

// fillEndpoint puts a saved connection into the form. The transport goes first:
// switching it rewrites the address fields, and the saved values go in after.
func (a *app) fillEndpoint(pr store.Profile) {
	a.setMode(pr.Mode)
	a.ipE.SetText(pr.Host)
	a.portE.SetText(strconv.Itoa(pr.Port))
	a.keyE.SetText(strconv.FormatUint(uint64(pr.CommKey), 10))
	a.timeoutE.SetText(strconv.Itoa(pr.Timeout))
}

// saveProfile remembers a working connection under the device serial.
func (a *app) saveProfile(name string) {
	p, err := a.openProfiles()
	if err != nil {
		a.log("profiles unavailable: %v", err)
		return
	}
	defer p.Close()
	port, _ := strconv.Atoi(a.portE.Text())
	key, _ := strconv.ParseUint(strings.TrimSpace(a.keyE.Text()), 10, 32)
	timeout, _ := strconv.Atoi(a.timeoutE.Text())
	if err := p.Save(store.Profile{
		Name: name, Mode: a.mode(), Host: strings.TrimSpace(a.ipE.Text()), Port: port,
		CommKey: uint32(key), Timeout: timeout,
	}); err != nil {
		a.log("could not save profile: %v", err)
	}
}

func (a *app) showProfiles() {
	p, err := a.openProfiles()
	if err != nil {
		a.fail(T("Profiles"), err)
		return
	}
	defer p.Close()
	list, err := p.List()
	if err != nil {
		a.fail(T("Profiles"), err)
		return
	}
	m := &profileModel{rows: list}
	var dlg *walk.Dialog
	var tv *walk.TableView
	err = declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("Connection profiles"),
		Size:     declarative.Size{Width: px(560), Height: px(420)},
		MinSize:  declarative.Size{Width: px(460), Height: px(320)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 14, Top: 12, Right: 14, Bottom: 12}, Spacing: 8},
		Children: []declarative.Widget{
			declarative.TableView{
				AssignTo:      &tv,
				Model:         m,
				StretchFactor: 1,
				Columns: []declarative.TableViewColumn{
					{Title: T("Name"), Width: px(140)},
					{Title: T("Transport"), Width: px(90)},
					{Title: T("Address"), Width: px(200)},
					{Title: T("Comm key"), Width: px(90)},
				},
			},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.PushButton{Text: T("Load"), MinSize: declarative.Size{Width: 90}, OnClicked: func() {
						i := tv.CurrentIndex()
						if i < 0 || i >= len(m.rows) {
							return
						}
						a.fillEndpoint(m.rows[i])
						dlg.Accept()
					}},
					declarative.PushButton{Text: T("Delete"), MinSize: declarative.Size{Width: 90}, OnClicked: func() {
						i := tv.CurrentIndex()
						if i < 0 || i >= len(m.rows) {
							return
						}
						if err := p.Delete(m.rows[i].ID); err != nil {
							walk.MsgBox(dlg, "Delete profile", err.Error(), walk.MsgBoxOK|walk.MsgBoxIconError)
							return
						}
						m.rows = append(m.rows[:i], m.rows[i+1:]...)
						m.PublishRowsReset()
					}},
					declarative.HSpacer{},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Profiles"), err)
		return
	}
	dlg.Run()
}

type profileModel struct {
	walk.TableModelBase
	rows []store.Profile
}

func (m *profileModel) RowCount() int { return len(m.rows) }

func (m *profileModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.rows) {
		return ""
	}
	p := m.rows[row]
	switch col {
	case 0:
		return p.Name
	case 1:
		switch p.Mode {
		case "serial":
			return "Serial"
		case "usb":
			return "USB"
		}
		return "TCP/IP"
	case 2:
		if p.Mode == "serial" {
			return Tf("%s, %d baud", p.Host, p.Port)
		}
		if p.Mode == "usb" {
			return "auto"
		}
		return fmt.Sprintf("%s:%d", p.Host, p.Port)
	case 3:
		return p.CommKey
	}
	return ""
}

// ---------- clock and restart ----------

func (a *app) showClock() {
	if a.dev == nil || a.busy {
		return
	}
	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Reading the device clock…"))
	go func() {
		now, err := d.Time()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Clock unavailable"), err)
				return
			}
			a.setStatus(a.dotGreen, Tf("Connected · %s", a.serial))
			a.clockDialog(now)
		})
	}()
}

func (a *app) clockDialog(deviceNow time.Time) {
	var dlg *walk.Dialog
	var setBtn *walk.PushButton
	timeE := new(walk.LineEdit)
	errText := new(walk.Label)
	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("Device clock"),
		Size:     declarative.Size{Width: px(480), Height: px(300)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 18, Top: 16, Right: 18, Bottom: 12}, Spacing: 10},
		Children: []declarative.Widget{
			declarative.Label{Text: T("Device time"), TextColor: inkMuted},
			declarative.TextLabel{Text: deviceNow.Format("2006-01-02 15:04:05"), Font: declarative.Font{Family: "Segoe UI", PointSize: 13, Bold: true}, TextColor: ink},
			declarative.Label{Text: T("This computer"), TextColor: inkMuted},
			declarative.Label{Text: time.Now().Format("2006-01-02 15:04:05"), TextColor: ink},
			declarative.Label{Text: T("Set the clock to (YYYY-MM-DD HH:MM:SS)"), TextColor: inkMuted},
			declarative.LineEdit{AssignTo: &timeE, Text: deviceNow.Format("2006-01-02 15:04:05"), MinSize: declarative.Size{Width: 220}},
			declarative.Label{AssignTo: &errText, Text: T(""), TextColor: walk.RGB(0xb3, 0x26, 0x1e)},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.PushButton{Text: T("Use this computer's time"), MinSize: declarative.Size{Width: 190}, OnClicked: func() {
						timeE.SetText(time.Now().Format("2006-01-02 15:04:05"))
					}},
					declarative.HSpacer{},
					declarative.PushButton{AssignTo: &setBtn, Text: T("Set clock"), MinSize: declarative.Size{Width: 100}, OnClicked: func() {
						want, err := time.ParseInLocation("2006-01-02 15:04:05", asciiDigits(strings.TrimSpace(timeE.Text())), time.Local)
						if err != nil {
							errText.SetText(T("Use the format YYYY-MM-DD HH:MM:SS."))
							return
						}
						d := a.dev
						if d == nil {
							errText.SetText(T("Not connected."))
							return
						}
						// The device write can take the whole timeout: keep the
						// dialog alive instead of freezing the window.
						setBtn.SetEnabled(false)
						errText.SetText(T("Writing the clock…"))
						go func() {
							err := d.SetTime(want)
							a.mw.Synchronize(func() {
								setBtn.SetEnabled(true)
								if err != nil {
									errText.SetText(summary(err))
									a.fail(T("Clock not set"), err)
									return
								}
								errText.SetText(T(""))
								dlg.Accept()
								a.info(T("Clock set"), "The device clock was set to "+want.Format("2006-01-02 15:04:05")+" and read back.")
							})
						}()
					}},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Device clock"), err)
		return
	}
	dlg.Run()
}

func (a *app) onRestart() {
	if a.dev == nil || a.busy {
		return
	}
	if !a.confirm(T("Restart device"), T("This restarts the terminal. It stops serving attendance for about a minute and this app loses the connection.\n\nRestart now?")) {
		return
	}
	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Restarting…"))
	a.log("restart requested")
	go func() {
		err := d.Restart()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Restart failed"), err)
				return
			}
			a.disconnect()
			a.info(T("Restarting"), T("The terminal is restarting. Wait about a minute, then connect again."))
		})
	}()
}

// ---------- present now / last punch ----------

type presentRow struct {
	User  zk.User
	Last  time.Time
	Count int
}

type presentModel struct {
	walk.TableModelBase
	rows []presentRow
}

func (m *presentModel) RowCount() int { return len(m.rows) }

func (m *presentModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.rows) {
		return ""
	}
	r := m.rows[row]
	switch col {
	case 0:
		return r.User.Name
	case 1:
		return r.User.UserID
	case 2:
		return r.Last.Format("2006-01-02 15:04:05")
	case 3:
		return r.Count
	}
	return ""
}

func (a *app) showPresent() {
	d := a.dev
	if d == nil || a.busy {
		return
	}
	if a.att == nil {
		a.setBusy(true)
		a.setStatus(a.dotGrey, T("Reading the attendance log…"))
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
				a.presentDialog()
			})
		}()
		return
	}
	a.presentDialog()
}

// presentRows groups the attendance log per user and attaches the user record,
// so names show up. Legacy 8-byte records carry the device UID where a user ID
// would be, so those match a user by UID.
func presentRows(att []zk.Attendance, users []zk.User, onlyToday bool, now time.Time) []presentRow {
	day := now.Format("2006-01-02")
	byUser := make(map[string]*presentRow, len(att))
	for _, r := range att {
		p, ok := byUser[r.UserID]
		if !ok {
			p = &presentRow{User: zk.User{UID: r.UID, UserID: r.UserID}}
			byUser[r.UserID] = p
		}
		if r.Time.After(p.Last) {
			p.Last = r.Time
		}
		if !onlyToday || r.Time.Format("2006-01-02") == day {
			p.Count++
		}
	}
	rows := make([]presentRow, 0, len(byUser))
	for _, p := range byUser {
		rows = append(rows, *p)
	}
	byID := make(map[string]zk.User, len(users))
	byUID := make(map[uint16]zk.User, len(users))
	for _, u := range users {
		byID[u.UserID] = u
		byUID[u.UID] = u
	}
	for i := range rows {
		u := rows[i].User
		if match, ok := byID[u.UserID]; ok {
			rows[i].User = match
			continue
		}
		if u.UserID == strconv.Itoa(int(u.UID)) {
			if match, ok := byUID[u.UID]; ok {
				rows[i].User = match
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Last.After(rows[j].Last) })
	return rows
}

func (a *app) presentDialog() {
	today := new(walk.CheckBox)
	m := &presentModel{}
	var dlg *walk.Dialog
	var lastText *walk.TextLabel

	rebuild := func() {
		onlyToday := today != nil && today.Checked()
		m.rows = presentRows(a.att, a.users, onlyToday, time.Now())
		m.PublishRowsReset()
		if lastText != nil {
			label := "all records"
			if onlyToday {
				label = "today"
			}
			lastText.SetText(Tf("%d user(s), %s", len(m.rows), label))
		}
	}

	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("Present now / last punch"),
		Size:     declarative.Size{Width: px(700), Height: px(560)},
		MinSize:  declarative.Size{Width: px(560), Height: px(400)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 14, Top: 12, Right: 14, Bottom: 12}, Spacing: 8},
		Children: []declarative.Widget{
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 10},
				Children: []declarative.Widget{
					declarative.TextLabel{AssignTo: &lastText, Text: T(""), Font: declarative.Font{Family: "Segoe UI", PointSize: 10, Bold: true}, TextColor: ink},
					declarative.HSpacer{},
					declarative.CheckBox{AssignTo: &today, Text: T("Punches counted: today only"), OnCheckedChanged: rebuild},
				},
			},
			declarative.TableView{
				Model:            m,
				AlternatingRowBG: true,
				StretchFactor:    1,
				Columns: []declarative.TableViewColumn{
					{Title: T("Name"), Width: px(240)},
					{Title: T("User ID"), Width: px(120)},
					{Title: T("Last punch"), Width: px(180)},
					{Title: T("Punches"), Width: px(100)},
				},
			},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.PushButton{Text: T("Export CSV…"), MinSize: declarative.Size{Width: 120}, OnClicked: func() {
						a.exportPresent(m.rows)
					}},
					declarative.HSpacer{},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Present now"), err)
		return
	}
	rebuild()
	dlg.Run()
}

func (a *app) exportPresent(rows []presentRow) {
	fd := &walk.FileDialog{Title: T("Save CSV"), Filter: "CSV (*.csv)|*.csv", FilePath: "last-punch.csv"}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowSave(a.mw)
	if err != nil || !ok {
		return
	}
	f, err := os.Create(fd.FilePath)
	if err != nil {
		a.fail(T("Cannot write file"), err)
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"name", "user_id", "last_punch", "punches"})
	for _, r := range rows {
		w.Write([]string{r.User.Name, r.User.UserID, r.Last.Format("2006-01-02 15:04:05"), strconv.Itoa(r.Count)})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		a.fail(T("Cannot write file"), err)
		return
	}
	a.log("CSV written: %s", fd.FilePath)
	a.info(T("CSV saved"), fd.FilePath)
}

// exportAttendance writes one user's raw punches.
func (a *app) exportAttendance(rows []zk.Attendance, name string) {
	fd := &walk.FileDialog{Title: T("Save CSV"), Filter: "CSV (*.csv)|*.csv", FilePath: name}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowSave(a.mw)
	if err != nil || !ok {
		return
	}
	if err := writeAttendanceCSV(fd.FilePath, rows); err != nil {
		a.fail(T("Cannot write file"), err)
		return
	}
	a.log("CSV written: %s", fd.FilePath)
	a.info(T("CSV saved"), fd.FilePath)
}

// ---------- bulk import ----------

type importUser struct {
	UserID    string `json:"userId"`
	Name      string `json:"name"`
	Card      uint32 `json:"card"`
	Privilege uint8  `json:"privilege"`
	Password  string `json:"password"`
}

// readImportUsers accepts a CSV (user_id,name,card,privilege,password) or a JSON
// file: either an array of objects or a backup written by this app.
func readImportUsers(path string) ([]importUser, error) {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var arr []importUser
		if err := json.Unmarshal(data, &arr); err == nil && len(arr) > 0 {
			for i := range arr {
				arr[i].UserID = asciiDigits(strings.TrimSpace(arr[i].UserID))
				arr[i].Password = asciiDigits(strings.TrimSpace(arr[i].Password))
			}
			return arr, nil
		}
		var b store.Backup
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, fmt.Errorf("not a user list or backup file: %v", err)
		}
		for _, u := range b.Users {
			arr = append(arr, importUser{UserID: u.UserID, Name: u.Name, Card: u.Card, Privilege: u.Privilege})
		}
		return arr, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	var out []importUser
	for i, r := range recs {
		if len(r) == 0 {
			continue
		}
		if i == 0 && isHeader(r[0]) {
			continue
		}
		u := importUser{}
		if len(r) > 0 {
			u.UserID = asciiDigits(strings.TrimSpace(r[0]))
		}
		if len(r) > 1 {
			u.Name = strings.TrimSpace(r[1])
		}
		if len(r) > 2 {
			card, _ := strconv.ParseUint(asciiDigits(strings.TrimSpace(r[2])), 10, 32)
			u.Card = uint32(card)
		}
		if len(r) > 3 {
			priv, _ := strconv.ParseUint(asciiDigits(strings.TrimSpace(r[3])), 10, 8)
			u.Privilege = uint8(priv)
		}
		if len(r) > 4 {
			u.Password = asciiDigits(strings.TrimSpace(r[4]))
		}
		if u.UserID == "" {
			continue
		}
		out = append(out, u)
	}
	return out, nil
}

func isHeader(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "user_id" || s == "userid" || s == "user id" || s == "id"
}

func (a *app) importUsers() {
	if a.dev == nil || a.busy {
		return
	}
	fd := &walk.FileDialog{
		Title:  T("Import users"),
		Filter: "CSV or JSON (*.csv;*.json)|*.csv;*.json|All files (*.*)|*.*",
	}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowOpen(a.mw)
	if err != nil || !ok {
		return
	}
	rows, err := readImportUsers(fd.FilePath)
	if err != nil {
		a.fail(T("Cannot read file"), err)
		return
	}
	if len(rows) == 0 {
		a.fail(T("Nothing to import"), fmt.Errorf("the file holds no users"))
		return
	}
	existing := map[string]zk.User{}
	for _, u := range a.users {
		existing[u.UserID] = u
	}
	newCount := 0
	for _, r := range rows {
		if _, ok := existing[r.UserID]; !ok {
			newCount++
		}
	}
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	if !a.confirm(T("Confirm import"), fmt.Sprintf("Import %d user(s) from %s?\n\n%d new, %d to update.\n\nA backup has been saved to:\n%s\n\nExisting users are updated by user ID; nobody is deleted. Passwords are only written when the file has one.", len(rows), filepath.Base(fd.FilePath), newCount, len(rows)-newCount, path)) {
		return
	}

	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Importing…"))
	go func() {
		var failed []string
		nextUID := zk.NextUID(a.users)
		for _, r := range rows {
			if _, err := strconv.ParseUint(r.UserID, 10, 32); err != nil {
				failed = append(failed, Tf("user ID %q is not numeric", r.UserID))
				continue
			}
			var target zk.User
			if u, ok := existing[r.UserID]; ok {
				target = u
			} else {
				target = zk.User{UserID: r.UserID, UID: nextUID}
				nextUID++
			}
			target.Name = r.Name
			target.Card = r.Card
			target.Privilege = r.Privilege
			target.Password = r.Password
			if err := d.UpsertUser(target); err != nil {
				failed = append(failed, Tf("user %s: %v", r.UserID, err))
			}
		}
		users, err := d.Users()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Import finished but the table could not be read again"), err)
				return
			}
			a.setUsers(users)
			done := len(rows) - len(failed)
			a.setStatus(a.dotGreen, Tf("Connected · imported %d user(s)", done))
			if len(failed) == 0 {
				a.info(T("Import finished"), fmt.Sprintf("%d user(s) written and read back from the device.", done))
				return
			}
			a.fail(T("Import finished with failures"), fmt.Errorf("%s", strings.Join(failed, "\n")))
		})
	}()
}

// ---------- fingerprint templates ----------

type fingerFile struct {
	Serial     string      `json:"serial"`
	ExportedAt string      `json:"exportedAt"`
	Templates  []fingerRec `json:"templates"`
}

type fingerRec struct {
	UID  uint16 `json:"uid"`
	FID  uint8  `json:"fid"`
	Data string `json:"data"`
}

func (a *app) backupFingers() {
	d := a.dev
	if d == nil || a.busy {
		return
	}
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Reading fingerprint templates…"))
	go func() {
		ts, err := d.Templates()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Fingerprints unavailable"), err)
				return
			}
			a.setStatus(a.dotGreen, Tf("Connected · %d fingerprint template(s)", len(ts)))
			a.saveFingerFile(ts)
		})
	}()
}

func (a *app) saveFingerFile(ts []zk.Template) {
	ff := fingerFile{Serial: a.serial, ExportedAt: time.Now().Format(time.RFC3339)}
	for _, t := range ts {
		ff.Templates = append(ff.Templates, fingerRec{UID: t.UID, FID: t.FID, Data: base64.StdEncoding.EncodeToString(t.Data)})
	}
	data, err := json.MarshalIndent(ff, "", " ")
	if err != nil {
		a.fail(T("Cannot build the backup"), err)
		return
	}
	fd := &walk.FileDialog{
		Title:    T("Save fingerprint backup"),
		Filter:   "Fingerprint backup (*.json)|*.json",
		FilePath: fmt.Sprintf("fingers-%s-%s.json", a.serial, time.Now().Format("20060102-150405")),
	}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowSave(a.mw)
	if err != nil || !ok {
		return
	}
	if err := os.WriteFile(fd.FilePath, data, 0o600); err != nil {
		a.fail(T("Cannot write file"), err)
		return
	}
	a.log("fingerprint backup written: %s (%d templates)", fd.FilePath, len(ts))
	a.info(T("Fingerprint backup saved"), fmt.Sprintf("%d template(s) from %s.\n\n%s\n\nThese are biometric templates, not images: keep the file as carefully as a password.", len(ts), a.serial, fd.FilePath))
}

func (a *app) restoreFingers() {
	d := a.dev
	if d == nil || a.busy {
		return
	}
	fd := &walk.FileDialog{
		Title:  T("Restore fingerprint templates"),
		Filter: "Fingerprint backup (*.json)|*.json",
	}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowOpen(a.mw)
	if err != nil || !ok {
		return
	}
	data, err := os.ReadFile(fd.FilePath)
	if err != nil {
		a.fail(T("Cannot read file"), err)
		return
	}
	var ff fingerFile
	if err := json.Unmarshal(data, &ff); err != nil || len(ff.Templates) == 0 {
		a.fail(T("Not a fingerprint backup"), fmt.Errorf("the file holds no templates"))
		return
	}
	if ff.Serial != "" && a.serial != "" && ff.Serial != a.serial {
		if !a.confirm(T("Backup from another device"), fmt.Sprintf("This file was written for %s; the connected device is %s.\n\nTemplates are keyed on device indices, so restoring onto another terminal can attach a fingerprint to the wrong person.\n\nContinue anyway?", ff.Serial, a.serial)) {
			return
		}
	}
	have := map[uint16]bool{}
	for _, u := range a.users {
		have[u.UID] = true
	}
	var ts []zk.Template
	var missing []string
	for _, r := range ff.Templates {
		if !have[r.UID] {
			missing = append(missing, Tf("uid %d", r.UID))
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(r.Data)
		if err != nil {
			a.fail(T("Not a fingerprint backup"), err)
			return
		}
		ts = append(ts, zk.Template{UID: r.UID, FID: r.FID, Data: raw})
	}
	if len(missing) > 0 {
		a.fail(T("Some users are not on this device"), fmt.Errorf("these template owners do not exist here, nothing was written:\n%s\n\nCreate the users first, then restore", strings.Join(missing, ", ")))
		return
	}
	if !a.confirm(T("Confirm fingerprint restore"), fmt.Sprintf("Write %d fingerprint template(s) onto this device?\n\nThe device's matching templates for those users are replaced. Users must already exist; the user records themselves are not touched.\n\nContinue?", len(ts))) {
		return
	}
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Writing fingerprints…"))
	go func() {
		err := d.WriteTemplates(ts)
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Fingerprint restore failed"), err)
				return
			}
			a.setStatus(a.dotGreen, Tf("Connected · %d fingerprint template(s) written", len(ts)))
			a.info(T("Fingerprints restored"), fmt.Sprintf("%d template(s) were written and read back from the device.", len(ts)))
		})
	}()
}

// ---------- clearing the attendance log ----------

// showClearAttendance opens the clear dialog, reading the log first if needed.
func (a *app) showClearAttendance() {
	d := a.dev
	if d == nil || a.busy {
		return
	}
	if a.att != nil {
		a.clearAttendanceDialog()
		return
	}
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Reading the attendance log…"))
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
			a.clearAttendanceDialog()
		})
	}()
}

// splitAttendance divides the log at the cutoff: everything strictly before the
// date goes to the "before" file, the rest to the "after" file.
func splitAttendance(all []zk.Attendance, cutoff time.Time) (before, after []zk.Attendance) {
	limit := cutoff.AddDate(0, 0, 1) // the chosen day is included
	for _, r := range all {
		if r.Time.Before(limit) {
			before = append(before, r)
		} else {
			after = append(after, r)
		}
	}
	return before, after
}

func (a *app) clearAttendanceDialog() {
	all := a.att
	if len(all) == 0 {
		a.info(T("Nothing to delete"), T("The device holds no attendance records."))
		return
	}
	first, lastRec := all[0].Time, all[0].Time
	for _, r := range all {
		if r.Time.Before(first) {
			first = r.Time
		}
		if r.Time.After(lastRec) {
			lastRec = r.Time
		}
	}

	var dlg *walk.Dialog
	cutoffE := new(walk.LineEdit)
	preview := new(walk.Label)
	warning := new(walk.Label)

	var cutoff time.Time
	update := func() {
		t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(cutoffE.Text()), time.Local)
		if err != nil {
			preview.SetText(T("date as YYYY-MM-DD"))
			warning.SetText(T(""))
			cutoff = time.Time{}
			return
		}
		cutoff = t
		before, after := splitAttendance(all, t)
		preview.SetText(Tf("%d record(s) up to %s · %d newer", len(before), t.Format("2006-01-02"), len(after)))
		if len(after) == 0 {
			warning.SetText(T("Every record is before that date, so the whole log goes."))
			return
		}
		warning.SetText(Tf("%d record(s) are newer than your date. The terminal can only erase the whole log and cannot receive attendance back, so those go too — they are saved in a separate file first.", len(after)))
	}

	err := declarative.Dialog{Font: windowFont(), RightToLeftLayout: rtl(), RightToLeftReading: rtl(),
		AssignTo: &dlg,
		Title:    T("Delete attendance records"),
		Size:     declarative.Size{Width: px(640), Height: px(400)},
		MinSize:  declarative.Size{Width: px(540), Height: px(360)},
		Layout:   declarative.VBox{Margins: declarative.Margins{Left: 18, Top: 16, Right: 18, Bottom: 12}, Spacing: 10},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      Tf("%d records on the device, from %s to %s", len(all), first.Format("2006-01-02"), lastRec.Format("2006-01-02")),
				Font:      declarative.Font{Family: "Segoe UI", PointSize: 10, Bold: true},
				TextColor: ink,
			},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 10, Alignment: declarative.AlignHNearVCenter},
				Children: []declarative.Widget{
					declarative.Label{Text: T("Delete records before")},
					declarative.LineEdit{AssignTo: &cutoffE, Text: time.Now().AddDate(0, 0, -3).Format("2006-01-02"), MinSize: declarative.Size{Width: 120}, OnTextChanged: update},
					declarative.Label{AssignTo: &preview, Text: T(""), TextColor: inkMuted},
				},
			},
			declarative.Label{
				Text: T("The terminal has no range delete: it can only erase the whole attendance log, and attendance cannot be uploaded back. " +
					"This app writes two files first — the records up to your date and the newer ones — then clears the device."),
				TextColor: inkMuted,
			},
			declarative.Label{AssignTo: &warning, Text: T(""), TextColor: inkBad},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{Spacing: 8},
				Children: []declarative.Widget{
					declarative.HSpacer{},
					declarative.PushButton{Text: T("Archive and clear…"), MinSize: declarative.Size{Width: 170}, OnClicked: func() {
						if cutoff.IsZero() {
							warning.SetText(T("Give a valid date first (YYYY-MM-DD)."))
							return
						}
						a.doClearAttendance(all, cutoff, dlg)
					}},
					declarative.PushButton{Text: T("Close"), MinSize: declarative.Size{Width: 90}, OnClicked: func() { dlg.Accept() }},
				},
			},
		},
	}.Create(a.mw)
	if err != nil {
		a.fail(T("Delete records"), err)
		return
	}
	update()
	dlg.Run()
}

func (a *app) doClearAttendance(all []zk.Attendance, cutoff time.Time, dlg *walk.Dialog) {
	before, after := splitAttendance(all, cutoff)
	day := cutoff.Format("2006-01-02")

	fd := &walk.FileDialog{
		Title:    T("Where to put the archive"),
		Filter:   "CSV (*.csv)|*.csv",
		FilePath: fmt.Sprintf("attendance-%s-%s.csv", a.serial, time.Now().Format("20060102-150405")),
	}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowSave(a.mw)
	if err != nil || !ok {
		return
	}
	base := strings.TrimSuffix(fd.FilePath, ".csv")
	beforePath := base + "-before-" + day + ".csv"
	afterPath := base + "-after-" + day + ".csv"

	if err := writeAttendanceCSV(beforePath, before); err != nil {
		a.fail(T("Cannot write the archive"), err)
		return
	}
	if len(after) > 0 {
		if err := writeAttendanceCSV(afterPath, after); err != nil {
			a.fail(T("Cannot write the archive"), err)
			return
		}
	}

	text := fmt.Sprintf("The device will be cleared of all %d record(s).\n\nUp to %s: %d record(s) → %s", len(all), day, len(before), beforePath)
	if len(after) > 0 {
		text += fmt.Sprintf("\nNewer than %s: %d record(s) → %s\nThose newer records leave the device too; they cannot be written back.", day, len(after), afterPath)
	}
	text += "\n\nThis cannot be undone. Clear the device?"
	if !a.confirm(T("Delete attendance records"), text) {
		return
	}

	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Clearing attendance…"))
	go func() {
		err := d.ClearAttendance()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Delete failed"), err)
				return
			}
			a.att = nil
			a.setStatus(a.dotGreen, T("Connected · attendance log cleared"))
			a.log("attendance cleared (%d archived before %s, %d after)", len(before), day, len(after))
			dlg.Accept()
			a.info(T("Attendance cleared"), fmt.Sprintf("The device now holds no attendance records.\n\nArchived:\n%s", beforePath))
		})
	}()
}

func writeAttendanceCSV(path string, rows []zk.Attendance) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"user_id", "time", "status", "punch"})
	for _, r := range rows {
		w.Write([]string{r.UserID, r.Time.Format("2006-01-02 15:04:05"), strconv.Itoa(int(r.Status)), strconv.Itoa(int(r.Punch))})
	}
	w.Flush()
	return w.Error()
}
