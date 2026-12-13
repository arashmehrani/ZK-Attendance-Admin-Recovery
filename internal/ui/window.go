package ui

import (
	"fmt"
	"image"
	"image/color"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"

	"zk-attendance-admin-recovery/internal/i18n"
	"zk-attendance-admin-recovery/internal/store"
	"zk-attendance-admin-recovery/internal/zk"
)

const (
	appName    = "ZK Attendance Admin Recovery"
	appVersion = "1.0.0"
	githubURL  = "https://github.com/arashmehrani"
)

// defaultIP is a variable so a test build can point it at a loopback fake
// device with -ldflags "-X zk-attendance-admin-recovery/internal/ui.defaultIP=127.0.0.1".
var defaultIP = "192.168.1.201"

// px converts a 96-DPI size to the screen's pixels. The declarative sizes are
// raw pixels, and the manifest makes the window DPI-aware, so without this a
// 125–200% display clips fixed-height boxes. Identity until Run sets it.
var px = func(v int) int { return v }

// app holds everything the window needs. Device work always runs in a
// goroutine; results come back through mw.Synchronize, which only queues a
// callback and never blocks, so the window stays responsive during a timeout.
type app struct {
	mw       *walk.MainWindow
	dev      *zk.Device
	users    []zk.User       // everything on the device
	rows     []zk.User       // what the table shows, after the search filter
	fingers  map[uint16]int  // uid -> fingerprint templates on the device
	att      []zk.Attendance // whole attendance log, read on first use
	model    *userModel
	serial   string
	firmware string
	busy     bool

	modeC                      *walk.ComboBox
	ipL, portL                 *walk.Label
	ipE, portE, keyE, timeoutE *walk.LineEdit
	connectBtn                 *walk.PushButton
	statusIcon                 *walk.ImageView
	statusText                 *walk.Label
	dotGrey, dotGreen, dotRed  *walk.Bitmap
	tv                         *walk.TableView
	emptyPanel                 *walk.Composite
	emptyTitle, emptyHint      *walk.Label
	usersCaption               *walk.Label
	searchE                    *walk.LineEdit
	refreshBtn, backupBtn      *walk.PushButton
	restoreBtn                 *walk.PushButton
	promoteInfo                *walk.Label
	promPass                   *walk.LineEdit
	promoteBtn                 *walk.PushButton
	newIDE, newNameE, newPassE *walk.LineEdit
	newCardE                   *walk.LineEdit
	createBtn                  *walk.PushButton
	createAdmin                *walk.CheckBox
	createHint                 *walk.Label
	logPanel                   *walk.GroupBox
	logAction                  *walk.Action
	logText                    *walk.TextEdit
	clearLogBtn                *walk.PushButton
	infoBtn                    *walk.PushButton
	editInfo                   *walk.Label
	editNameE, editCardE       *walk.LineEdit
	editPassE                  *walk.LineEdit
	editSaveBtn, editDeleteBtn *walk.PushButton
	bold                       *walk.Font
	enBtn, faBtn               *walk.PushButton
}

// Palette. Kept together so the window does not sprout one-off colours.
var (
	ink       = walk.RGB(0x1f, 0x2a, 0x37) // headings
	inkMuted  = walk.RGB(0x5b, 0x67, 0x75) // secondary text
	inkOK     = walk.RGB(0x1f, 0x5c, 0x2e) // connected
	inkBad    = walk.RGB(0xb3, 0x26, 0x1e) // failure
	bandColor = walk.RGB(0xf2, 0xf6, 0xfb) // header strip
	paper     = walk.RGB(0xf4, 0xf6, 0xf9) // window behind the cards
)

func Run() error {
	px = func(v int) int { return walk.IntFrom96DPI(v, systemDPI()) }
	a := &app{model: &userModel{}}
	a.loadLanguage() // before the first control exists
	if err := registerFonts(); err != nil {
		a.log("embedded font unavailable: %v", err)
	}
	if err := a.build().Create(); err != nil {
		return err
	}
	// walk gives every main window an empty toolbar and status bar; both are
	// unused here and only add two dead strips.
	a.mw.ToolBar().SetVisible(false)
	a.mw.StatusBar().SetVisible(false)
	fitToScreen(a.mw)
	unmirrorTabHeaders(a.mw)
	a.bold, _ = walk.NewFont(uiFamily(), baseFontPoint, walk.FontBold)
	a.dotGrey = dotBitmap(a.mw.DPI(), 0x9e, 0x9e, 0x9e)
	a.dotGreen = dotBitmap(a.mw.DPI(), 0x2e, 0x9e, 0x44)
	a.dotRed = dotBitmap(a.mw.DPI(), 0xd0, 0x33, 0x33)
	a.wire()
	a.syncLanguageButtons()
	a.tv.SetCellStyler(a)
	a.ipE.SetFocus() // otherwise the header's link keeps the focus dotted frame
	a.loadLastProfile()
	a.applyMode()
	a.setStatus(a.dotGrey, T("Not connected"))
	a.refreshEmptyState()
	a.updateActions()
	a.mw.Run()
	return nil
}

// ---------- layout metrics ----------
//
// One set of numbers for the whole window: cards sit on the same grid, fields
// align across cards, and every gap comes from here instead of being invented
// per composite.
const (
	pagePad  = 16 // window edge to card
	cardGap  = 12 // between cards
	rowGap   = 8  // between controls on one row
	labelGap = 4  // label above its field
	fieldH   = 28 // input height
	buttonH  = 30
)

// fieldColumn stacks a label above its input. Labels above the field keep the
// row compact in both directions: a Persian label and a Latin one no longer
// compete for the same horizontal space.
func fieldColumn(label, field declarative.Widget) declarative.Widget {
	return declarative.Composite{
		Layout:   declarative.VBox{MarginsZero: true, Spacing: labelGap},
		Children: []declarative.Widget{label, field},
	}
}

// caption is the small muted line that explains a control.
func caption(text string) declarative.Label {
	return declarative.Label{Text: text, Font: declFont(9, false), TextColor: inkMuted}
}

// sectionTitle is the bold label that names a block inside a card.
func sectionTitle(text string) declarative.Label {
	return declarative.Label{Text: text, Font: declFont(10, true), TextColor: ink}
}

func (a *app) build() declarative.MainWindow {
	return declarative.MainWindow{
		AssignTo: &a.mw,
		Title:    T(appName),
		Size:     declarative.Size{Width: px(1020), Height: px(940)},
		MinSize:  declarative.Size{Width: 920, Height: 680}, // low enough for a 768-line screen to clamp into
		Layout:   declarative.VBox{MarginsZero: true, SpacingZero: true},
		Font:     windowFont(),
		// Mirroring the form mirrors the composition, the menus and the column
		// order. The tab control is flipped back separately, in tabs.go.
		RightToLeftLayout:  rtl(),
		RightToLeftReading: rtl(),
		Background:         declarative.SolidColorBrush{Color: paper},
		MenuItems: []declarative.MenuItem{
			declarative.Menu{Text: T("&Device"), Items: []declarative.MenuItem{
				declarative.Action{Text: T("&Info…"), OnTriggered: func() { a.showInfo() }},
				declarative.Action{Text: T("&Clock…"), OnTriggered: func() { a.showClock() }},
				declarative.Action{Text: T("&Profiles…"), OnTriggered: func() { a.showProfiles() }},
				declarative.Separator{},
				declarative.Action{Text: T("&Restart device"), OnTriggered: func() { a.onRestart() }},
			}},
			declarative.Menu{Text: T("&Users"), Items: []declarative.MenuItem{
				declarative.Action{Text: T("&Refresh"), OnTriggered: func() { a.onRefresh() }},
				declarative.Action{Text: T("&Backup to JSON…"), OnTriggered: func() { a.onBackup() }},
				declarative.Action{Text: T("R&estore…"), OnTriggered: func() { a.onRestore() }},
				declarative.Action{Text: T("&Import users…"), OnTriggered: func() { a.importUsers() }},
				declarative.Separator{},
				declarative.Action{Text: T("&Fingerprint backup…"), OnTriggered: func() { a.backupFingers() }},
				declarative.Action{Text: T("Restore f&ingerprints…"), OnTriggered: func() { a.restoreFingers() }},
			}},
			declarative.Menu{Text: T("&Attendance"), Items: []declarative.MenuItem{
				declarative.Action{Text: T("&Present now…"), OnTriggered: func() { a.showPresent() }},
				declarative.Separator{},
				declarative.Action{Text: T("&Delete records…"), OnTriggered: func() { a.showClearAttendance() }},
			}},
			declarative.Menu{Text: T("&View"), Items: []declarative.MenuItem{
				declarative.Action{AssignTo: &a.logAction, Text: T("&Protocol log"), Checkable: true, Checked: true,
					OnTriggered: func() { a.logPanel.SetVisible(a.logAction.Checked()) }},
				declarative.Separator{},
				// The two language names stay in their own script: a Persian
				// speaker looking for English should recognise the word.
				declarative.Menu{Text: T("&Language"), Items: []declarative.MenuItem{
					declarative.Action{Text: "English", OnTriggered: func() { a.setLanguage(i18n.English) }},
					declarative.Action{Text: "فارسی", OnTriggered: func() { a.setLanguage(i18n.Persian) }},
				}},
			}},
			declarative.Menu{Text: T("&Help"), Items: []declarative.MenuItem{
				declarative.Action{Text: T("&GitHub page"), OnTriggered: func() { a.openURL(githubURL) }},
				declarative.Separator{},
				declarative.Action{Text: T("&About…"), OnTriggered: func() { a.showAbout() }},
			}},
		},
		Children: []declarative.Widget{
			a.header(),
			declarative.Composite{
				Layout: declarative.VBox{
					Margins: declarative.Margins{Left: pagePad, Top: cardGap, Right: pagePad, Bottom: pagePad},
					Spacing: cardGap,
				},
				StretchFactor: 1,
				Children: []declarative.Widget{
					a.deviceBox(),
					a.usersCard(),
					a.actionBox(),
					a.logBox(),
				},
			},
		},
	}
}

func (a *app) header() declarative.Widget {
	return declarative.Composite{
		Background: declarative.SolidColorBrush{Color: bandColor},
		MaxSize:    declarative.Size{Height: px(94)},
		Layout: declarative.HBox{
			Margins:   declarative.Margins{Left: 20, Top: 12, Right: 20, Bottom: 12},
			Spacing:   16,
			Alignment: declarative.AlignHNearVCenter,
		},
		Children: []declarative.Widget{
			declarative.Composite{
				Layout:  declarative.VBox{MarginsZero: true, Spacing: 2},
				MinSize: declarative.Size{Width: px(360)},
				Children: []declarative.Widget{
					// TextLabel, not Label: a static label is sized to its text
					// and the 16 pt title then wraps, losing the second line.
					declarative.TextLabel{
						Text:      appName,
						Font:      declFont(16, true),
						TextColor: ink,
					},
					caption(T("Users, attendance and administrator access on ZKTeco terminals")),
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true, Spacing: 8, Alignment: declarative.AlignHNearVCenter},
						Children: []declarative.Widget{
							caption(T("Developed by Arash Mehrani")),
							caption("·"),
							declarative.LinkLabel{
								Text:            `<a href="` + githubURL + `">github.com/arashmehrani</a>`,
								Font:            declFont(9, false),
								OnLinkActivated: func(link *walk.LinkLabelLink) { a.openURL(link.URL()) },
							},
						},
					},
				},
			},
			declarative.HSpacer{},
			// Language is reachable in one click, not only from the View menu:
			// the menu is where a Persian speaker looks last.
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: 6, Alignment: declarative.AlignHFarVCenter},
				Children: []declarative.Widget{
					declarative.PushButton{
						AssignTo:    &a.enBtn,
						Text:        "EN",
						MinSize:     declarative.Size{Width: px(46), Height: px(26)},
						Font:        declFont(9, true),
						ToolTipText: T("Switch the interface to English"),
						OnClicked:   func() { a.setLanguage(i18n.English) },
					},
					declarative.PushButton{
						AssignTo:    &a.faBtn,
						Text:        "فا",
						MinSize:     declarative.Size{Width: px(46), Height: px(26)},
						Font:        declFont(9, true),
						ToolTipText: T("Switch the interface to Persian"),
						OnClicked:   func() { a.setLanguage(i18n.Persian) },
					},
				},
			},
		},
	}
}

func (a *app) deviceBox() declarative.Widget {
	return declarative.GroupBox{
		Title:   T("Device"),
		MaxSize: declarative.Size{Height: px(148)},
		Layout: declarative.VBox{
			Margins: declarative.Margins{Left: 14, Top: 10, Right: 14, Bottom: 12},
			Spacing: 12,
		},
		Children: []declarative.Widget{
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: 14, Alignment: declarative.AlignHNearVCenter},
				Children: []declarative.Widget{
					fieldColumn(
						declarative.Label{Text: T("Connection")},
						declarative.ComboBox{
							AssignTo:     &a.modeC,
							Model:        []string{"TCP/IP", T("Serial port"), T("USB")},
							CurrentIndex: 0,
							MinSize:      declarative.Size{Width: px(140), Height: px(fieldH)},
							ToolTipText:  T("How this PC reaches the terminal. USB uses the ZKTeco USB driver, which exposes the terminal as a COM port."),
						},
					),
					fieldColumn(
						declarative.Label{AssignTo: &a.ipL, Text: T("IP address")},
						declarative.LineEdit{
							AssignTo:    &a.ipE,
							Text:        defaultIP,
							MaxLength:   15,
							MinSize:     declarative.Size{Width: px(160), Height: px(fieldH)},
							ToolTipText: T("Address of the terminal, for example 192.168.1.201."),
						},
					),
					fieldColumn(
						declarative.Label{AssignTo: &a.portL, Text: T("Port")},
						declarative.LineEdit{
							AssignTo:    &a.portE,
							Text:        T("4370"),
							MaxLength:   6,
							MinSize:     declarative.Size{Width: px(84), Height: px(fieldH)},
							ToolTipText: T("ZKTeco terminals listen on 4370."),
						},
					),
					fieldColumn(
						declarative.Label{Text: T("Comm key")},
						declarative.LineEdit{
							AssignTo:    &a.keyE,
							Text:        T("0"),
							MaxLength:   10,
							MinSize:     declarative.Size{Width: px(90), Height: px(fieldH)},
							ToolTipText: T("Communication password set in the device menu. Usually 0."),
						},
					),
					fieldColumn(
						declarative.Label{Text: T("Timeout (s)")},
						declarative.LineEdit{
							AssignTo:    &a.timeoutE,
							Text:        T("10"),
							MaxLength:   3,
							MinSize:     declarative.Size{Width: px(80), Height: px(fieldH)},
							ToolTipText: T("How long to wait for the device before giving up."),
						},
					),
					declarative.HSpacer{},
					// The spacer pushes the button down so it lines up with the
					// inputs, not with the labels above them.
					declarative.Composite{
						Layout: declarative.VBox{MarginsZero: true, Spacing: 0},
						Children: []declarative.Widget{
							declarative.VSpacer{},
							declarative.PushButton{
								AssignTo: &a.connectBtn,
								Text:     T("Connect"),
								MinSize:  declarative.Size{Width: px(130), Height: px(32)},
								Font:     declFont(9, true),
							},
						},
					},
				},
			},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: rowGap, Alignment: declarative.AlignHNearVCenter},
				Children: []declarative.Widget{
					declarative.ImageView{
						AssignTo: &a.statusIcon,
						MinSize:  declarative.Size{Width: 10, Height: 10},
						MaxSize:  declarative.Size{Width: 10, Height: 10},
					},
					declarative.Label{
						AssignTo:  &a.statusText,
						Text:      T("Not connected"),
						TextColor: inkMuted,
					},
					declarative.HSpacer{},
					declarative.PushButton{
						AssignTo:    &a.infoBtn,
						Text:        T("Device info…"),
						MinSize:     declarative.Size{Width: px(130), Height: px(buttonH)},
						ToolTipText: T("Model, firmware, clock and how full the memory is."),
					},
				},
			},
		},
	}
}

// usersCard is the table with its toolbar: search on one side, the actions that
// operate on the whole table on the other.
func (a *app) usersCard() declarative.Widget {
	return declarative.GroupBox{
		Title:         T("Users"),
		StretchFactor: 1,
		Layout: declarative.VBox{
			Margins: declarative.Margins{Left: 12, Top: 10, Right: 12, Bottom: 12},
			Spacing: rowGap,
		},
		Children: []declarative.Widget{
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: rowGap, Alignment: declarative.AlignHNearVCenter},
				Children: []declarative.Widget{
					declarative.LineEdit{
						AssignTo:    &a.searchE,
						CueBanner:   T("Search name, ID or card"),
						MinSize:     declarative.Size{Width: px(240), Height: px(fieldH)},
						MaxSize:     declarative.Size{Width: px(340)},
						ToolTipText: T("Filter the list as you type."),
					},
					declarative.Label{
						// Filled by updateUsersCaption with the row count; empty
						// until the table is read, so the card title is not said
						// twice.
						AssignTo:  &a.usersCaption,
						Text:      "",
						Font:      declFont(9, false),
						TextColor: inkMuted,
					},
					declarative.HSpacer{},
					declarative.PushButton{
						AssignTo:    &a.refreshBtn,
						Text:        T("Refresh"),
						MinSize:     declarative.Size{Width: px(96), Height: px(buttonH)},
						ToolTipText: T("Read the user table again."),
					},
					declarative.PushButton{
						AssignTo:    &a.backupBtn,
						Text:        T("Backup to JSON…"),
						MinSize:     declarative.Size{Width: px(150), Height: px(buttonH)},
						ToolTipText: T("Save the table as JSON next to the executable."),
					},
					declarative.PushButton{
						AssignTo:    &a.restoreBtn,
						Text:        T("Restore…"),
						MinSize:     declarative.Size{Width: px(110), Height: px(buttonH)},
						ToolTipText: T("Write name, card, group and privilege back from a backup file."),
					},
				},
			},
			a.tableArea(),
		},
	}
}

func (a *app) tableArea() declarative.Widget {
	return declarative.Composite{
		Layout:        declarative.VBox{MarginsZero: true, SpacingZero: true},
		StretchFactor: 1,
		Children: []declarative.Widget{
			declarative.TableView{
				AssignTo:         &a.tv,
				Model:            a.model,
				AlternatingRowBG: true,
				ColumnsOrderable: true,
				StretchFactor:    1,
				MinSize:          declarative.Size{Height: 160},
				ToolTipText:      T("Double-click a user to see their attendance punches."),
				Columns: []declarative.TableViewColumn{
					{Title: T("UID"), Width: px(70)},
					{Title: T("User ID"), Width: px(120)},
					{Title: T("Name"), Width: px(390)},
					{Title: T("Privilege"), Width: px(140)},
					{Title: T("Card"), Width: px(110)},
					{Title: T("Fingers"), Width: px(80)},
				},
			},
			declarative.Composite{
				AssignTo:      &a.emptyPanel,
				Layout:        declarative.VBox{MarginsZero: true, Spacing: 6, Alignment: declarative.AlignHCenterVCenter},
				StretchFactor: 1,
				Children: []declarative.Widget{
					// The vertical spacers make this panel greedy, so the table
					// area keeps filling the window while the table is hidden and
					// the message stays centred.
					declarative.VSpacer{},
					declarative.Label{
						AssignTo:      &a.emptyTitle,
						Text:          T("Not connected"),
						Font:          declFont(12, true),
						TextColor:     inkMuted,
						TextAlignment: declarative.AlignCenter,
					},
					declarative.Label{
						AssignTo:      &a.emptyHint,
						Text:          T("Enter the terminal's address above and press Connect."),
						TextColor:     inkMuted,
						TextAlignment: declarative.AlignCenter,
					},
					declarative.VSpacer{},
				},
			},
		},
	}
}

func (a *app) actionBox() declarative.Widget {
	pad := declarative.Margins{Left: 14, Top: 12, Right: 14, Bottom: 12}
	return declarative.GroupBox{
		Title:   T("User management"),
		MaxSize: declarative.Size{Height: px(200)},
		Layout:  declarative.VBox{Spacing: 0},
		Children: []declarative.Widget{
			declarative.TabWidget{
				Pages: []declarative.TabPage{
					{
						Title:  T("Promote existing user"),
						Layout: declarative.VBox{Margins: pad, Spacing: 10},
						Children: []declarative.Widget{
							declarative.Label{AssignTo: &a.promoteInfo, Text: T("Select a user in the table above."), TextColor: ink},
							declarative.Composite{
								Layout: declarative.HBox{MarginsZero: true, Spacing: 10, Alignment: declarative.AlignHNearVCenter},
								Children: rowOrder([]declarative.Widget{
									declarative.Label{Text: T("Numeric password")},
									declarative.LineEdit{
										AssignTo:    &a.promPass,
										MaxLength:   8,
										MinSize:     declarative.Size{Width: px(130), Height: px(fieldH)},
										ToolTipText: T("1-8 digits. Leave empty to keep the password already on the device."),
									},
									declarative.PushButton{
										AssignTo: &a.promoteBtn,
										Text:     T("Promote to admin"),
										MinSize:  declarative.Size{Width: px(160), Height: px(buttonH)},
										Font:     declFont(9, true),
									},
									declarative.HSpacer{},
								}),
							},
							declarative.Label{
								Text:      T("Name, user ID, card and group are kept. Leave the password empty to keep the one already on the device."),
								TextColor: inkMuted,
							},
						},
					},
					{
						Title:  T("Edit or delete user"),
						Layout: declarative.VBox{Margins: pad, Spacing: 10},
						Children: []declarative.Widget{
							declarative.Label{AssignTo: &a.editInfo, Text: T("Select a user in the table above."), TextColor: ink},
							declarative.Composite{
								Layout: declarative.HBox{MarginsZero: true, Spacing: 10, Alignment: declarative.AlignHNearVCenter},
								Children: rowOrder([]declarative.Widget{
									declarative.Label{Text: T("Name")},
									declarative.LineEdit{AssignTo: &a.editNameE, MaxLength: 24, MinSize: declarative.Size{Width: px(170), Height: px(fieldH)}},
									declarative.Label{Text: T("Card")},
									declarative.LineEdit{AssignTo: &a.editCardE, MaxLength: 10, MinSize: declarative.Size{Width: px(100), Height: px(fieldH)},
										ToolTipText: T("Digits only. Leave empty to remove the card.")},
									declarative.Label{Text: T("New password")},
									declarative.LineEdit{AssignTo: &a.editPassE, MaxLength: 8, MinSize: declarative.Size{Width: px(100), Height: px(fieldH)},
										ToolTipText: T("Leave empty to keep the password on the device.")},
									declarative.HSpacer{},
								}),
							},
							declarative.Composite{
								Layout: declarative.HBox{MarginsZero: true, Spacing: 10, Alignment: declarative.AlignHNearVCenter},
								Children: rowOrder([]declarative.Widget{
									declarative.PushButton{AssignTo: &a.editSaveBtn, Text: T("Save changes"), MinSize: declarative.Size{Width: px(130), Height: px(buttonH)},
										Font: declFont(9, true)},
									declarative.PushButton{AssignTo: &a.editDeleteBtn, Text: T("Delete user"), MinSize: declarative.Size{Width: px(120), Height: px(buttonH)}},
									declarative.Label{Text: T("Deleting removes the user and their fingerprints."), TextColor: inkMuted},
									declarative.HSpacer{},
								}),
							},
						},
					},
					{
						Title:  T("Create user"),
						Layout: declarative.VBox{Margins: pad, Spacing: 10},
						Children: []declarative.Widget{
							declarative.Composite{
								Layout: declarative.HBox{MarginsZero: true, Spacing: 10, Alignment: declarative.AlignHNearVCenter},
								Children: rowOrder([]declarative.Widget{
									declarative.Label{Text: T("User ID")},
									declarative.LineEdit{AssignTo: &a.newIDE, MaxLength: 10, MinSize: declarative.Size{Width: px(110), Height: px(fieldH)}},
									declarative.Label{Text: T("Name")},
									declarative.LineEdit{AssignTo: &a.newNameE, MaxLength: 24, MinSize: declarative.Size{Width: px(170), Height: px(fieldH)}},
									declarative.Label{Text: T("Password")},
									declarative.LineEdit{AssignTo: &a.newPassE, MaxLength: 8, MinSize: declarative.Size{Width: px(110), Height: px(fieldH)}},
									declarative.Label{Text: T("Card (optional)")},
									declarative.LineEdit{AssignTo: &a.newCardE, MaxLength: 10, MinSize: declarative.Size{Width: px(110), Height: px(fieldH)}},
									declarative.HSpacer{},
								}),
							},
							declarative.Composite{
								Layout: declarative.HBox{MarginsZero: true, Spacing: 10, Alignment: declarative.AlignHNearVCenter},
								Children: rowOrder([]declarative.Widget{
									declarative.CheckBox{AssignTo: &a.createAdmin, Text: T("Administrator"), Checked: true,
										ToolTipText: T("Administrators can open the device menu. Unchecked creates a normal user.")},
									declarative.PushButton{
										AssignTo: &a.createBtn,
										Text:     T("Create user"),
										MinSize:  declarative.Size{Width: px(150), Height: px(buttonH)},
										Font:     declFont(9, true),
									},
									declarative.Label{
										AssignTo:  &a.createHint,
										Text:      T("User ID must be free on the device."),
										TextColor: inkMuted,
									},
									declarative.HSpacer{},
								}),
							},
						},
					},
				},
			},
		},
	}
}

func (a *app) logBox() declarative.Widget {
	return declarative.GroupBox{
		AssignTo: &a.logPanel,
		Title:    T("Protocol log"),
		MaxSize:  declarative.Size{Height: px(205)},
		Layout: declarative.VBox{
			Margins: declarative.Margins{Left: 12, Top: 10, Right: 12, Bottom: 12},
			Spacing: rowGap,
		},
		Children: []declarative.Widget{
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: rowGap, Alignment: declarative.AlignHNearVCenter},
				Children: []declarative.Widget{
					caption(T("One line per protocol command and reply.")),
					declarative.HSpacer{},
					declarative.PushButton{
						AssignTo: &a.clearLogBtn,
						Text:     T("Clear"),
						MinSize:  declarative.Size{Width: px(90), Height: px(buttonH)},
					},
				},
			},
			declarative.TextEdit{
				AssignTo: &a.logText,
				ReadOnly: true,
				VScroll:  true,
				MinSize:  declarative.Size{Height: 110},
				MaxSize:  declarative.Size{Height: 160},
				Font:     declarative.Font{Family: "Consolas", PointSize: 9},
			},
		},
	}
}

func (a *app) wire() {
	a.connectBtn.Clicked().Attach(a.onConnect)
	a.modeC.CurrentIndexChanged().Attach(a.applyMode)
	a.refreshBtn.Clicked().Attach(a.onRefresh)
	a.backupBtn.Clicked().Attach(a.onBackup)
	a.restoreBtn.Clicked().Attach(a.onRestore)
	a.infoBtn.Clicked().Attach(a.showInfo)
	a.editSaveBtn.Clicked().Attach(a.onSaveEdit)
	a.editDeleteBtn.Clicked().Attach(a.onDeleteUser)
	a.tv.ItemActivated().Attach(func() {
		if u, ok := a.selected(); ok {
			a.showAttendance(u)
		}
	})
	a.promoteBtn.Clicked().Attach(a.onPromote)
	a.createBtn.Clicked().Attach(a.onCreate)
	a.tv.CurrentIndexChanged().Attach(a.onSelectionChanged)
	a.searchE.TextChanged().Attach(a.applyFilter)
	a.newIDE.TextChanged().Attach(a.updateActions)
	a.promPass.TextChanged().Attach(a.updateActions)
	a.clearLogBtn.Clicked().Attach(func() {
		a.logText.SetText(T(""))
	})
	a.mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if d := a.dev; d != nil {
			a.dev = nil
			// A courtesy EXIT releases the terminal immediately; waiting briefly
			// lets that packet leave before the process dies, without freezing a
			// close on an unresponsive network.
			done := make(chan struct{})
			go func() { d.Close(); close(done) }()
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
			}
		}
	})
}

// mode is the transport chosen in the connection form.
func (a *app) mode() string {
	if a.modeC == nil {
		return "tcp"
	}
	switch a.modeC.CurrentIndex() {
	case 1:
		return "serial"
	case 2:
		return "usb"
	}
	return "tcp"
}

func (a *app) setMode(mode string) {
	i := 0
	switch mode {
	case "serial":
		i = 1
	case "usb":
		i = 2
	}
	if a.modeC.CurrentIndex() != i {
		a.modeC.SetCurrentIndex(i)
	}
	a.applyMode()
}

// applyMode relabels the two address fields for the chosen transport, so a baud
// rate is never sent as a TCP port.
func (a *app) applyMode() {
	if a.modeC == nil || a.ipL == nil {
		return
	}
	switch a.mode() {
	case "serial":
		a.ipL.SetText(T("COM port"))
		a.portL.SetText(T("Baud"))
		a.ipE.SetToolTipText(T("Serial port the terminal is on, for example COM3 (RS232 or RS485)."))
		a.portE.SetToolTipText(T("115200 is the ZKTeco default; an RS485 bus is often slower."))
		if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(a.ipE.Text())), "COM") {
			if ports := zk.Ports(); len(ports) > 0 {
				a.ipE.SetText(ports[0])
			} else {
				a.ipE.SetText(T("COM1"))
			}
		}
		if v, _ := strconv.Atoi(strings.TrimSpace(a.portE.Text())); v < 300 {
			a.portE.SetText(T("115200"))
		}
	case "usb":
		a.ipL.SetText(T("USB port"))
		a.portL.SetText(T("Baud"))
		a.ipE.SetText(T("auto (ZKTeco USB)"))
		a.ipE.SetToolTipText(T("Found by the ZKTeco USB vendor id when you connect. Install the ZKTeco USB driver first."))
		a.portE.SetText(T("115200"))
	default:
		a.ipL.SetText(T("IP address"))
		a.portL.SetText(T("Port"))
		a.ipE.SetToolTipText(T("Address of the terminal, for example 192.168.1.201."))
		a.portE.SetToolTipText(T("ZKTeco terminals listen on 4370."))
		if !isIP(a.ipE.Text()) {
			a.ipE.SetText(defaultIP)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(a.portE.Text())); err != nil || v < 1 || v > 65535 {
			a.portE.SetText(T("4370"))
		}
	}
	a.updateActions()
}

func isIP(s string) bool { return net.ParseIP(strings.TrimSpace(s)) != nil }

func (a *app) onConnect() {
	if a.dev != nil {
		a.disconnect()
		return
	}
	mode := a.mode()
	host := strings.TrimSpace(a.ipE.Text())
	port, err := strconv.Atoi(asciiDigits(strings.TrimSpace(a.portE.Text())))
	key, keyErr := strconv.ParseUint(asciiDigits(strings.TrimSpace(a.keyE.Text())), 10, 32)
	tsec, tErr := strconv.Atoi(asciiDigits(strings.TrimSpace(a.timeoutE.Text())))
	switch mode {
	case "serial":
		if host == "" {
			a.problem(T("COM port"), Tf("Enter the serial port the terminal is on, for example COM3.\n\nPorts found: %s", strings.Join(zk.Ports(), ", ")))
			return
		}
		if err != nil || port < 300 || port > 921600 {
			a.problem(T("Baud rate"), T("Baud rate must be between 300 and 921600. The ZKTeco default is 115200."))
			return
		}
	case "usb":
		port = 115200 // the SDK demo's USB client always runs at this rate
	default:
		if net.ParseIP(host) == nil {
			a.problem(T("IP address"), T("Enter the device address, for example 192.168.1.201."))
			return
		}
		if err != nil || port < 1 || port > 65535 {
			a.problem(T("Port"), T("Port must be a number between 1 and 65535. The default is 4370."))
			return
		}
	}
	switch {
	case keyErr != nil:
		a.problem(T("Comm key"), T("Comm key must be a number. Leave it at 0 if none is set."))
		return
	case tErr != nil || tsec < 1 || tsec > 120:
		a.problem(T("Timeout"), T("Timeout must be between 1 and 120 seconds."))
		return
	}

	ep := endpoint{mode: mode, host: host, port: port, key: uint32(key), timeout: time.Duration(tsec) * time.Second}
	a.setBusy(true)
	a.setStatus(a.dotGrey, "Connecting to "+ep.String()+"…")
	a.log("connecting to %s (comm key %d)", ep, key)
	go func() {
		ld, err := load(ep, a.log)
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Connection failed"), err)
				return
			}
			a.dev, a.serial, a.firmware = ld.dev, ld.serial, ld.fw
			a.fingers, a.att = ld.fingers, nil
			a.connectBtn.SetText(T("Disconnect"))
			a.mw.SetTitle(appName + " — " + ld.serial)
			a.setUsers(ld.users)
			a.setStatus(a.dotGreen, Tf("Connected · %s · FW %s", ld.serial, ld.fw))
			if len(ld.users) == 0 {
				a.setStatus(a.dotGreen, T("Connected · no users on device"))
			}
			a.log("connected · serial %s · firmware %s", ld.serial, ld.fw)
			a.saveProfile(ld.serial)
		})
	}()
}

// loaded is everything one connect gathers about the device.
type loaded struct {
	dev     *zk.Device
	serial  string
	fw      string
	users   []zk.User
	fingers map[uint16]int
}

// endpoint is one row of the connection form: a transport plus its address.
// host is an IP address or a COM port, port is a TCP port or a baud rate.
type endpoint struct {
	mode    string // "tcp", "serial" or "usb"
	host    string
	port    int
	key     uint32
	timeout time.Duration
}

func (e endpoint) String() string {
	switch e.mode {
	case "serial":
		return fmt.Sprintf("%s at %d baud", e.host, e.port)
	case "usb":
		return "the ZKTeco USB port"
	}
	return fmt.Sprintf("%s:%d", e.host, e.port)
}

// connect opens the transport. The USB port is looked up now rather than when
// the window opened, so plugging the cable in later needs no restart.
func (e endpoint) connect() (*zk.Device, error) {
	switch e.mode {
	case "serial":
		return zk.ConnectSerial(e.host, e.port, e.key, e.timeout)
	case "usb":
		port, ok := zk.USBPort()
		if !ok {
			return nil, fmt.Errorf("%w: "+T("no ZKTeco USB port found. Install the ZKTeco USB driver, or use Serial port and pick the COM port yourself."), zk.ErrPort)
		}
		return zk.ConnectSerial(port, e.port, e.key, e.timeout)
	}
	return zk.Connect(e.host, e.port, e.key, e.timeout)
}

// load connects and reads the identity, the user table and the fingerprint
// counts. It is the only place that wires the device logger, so every later call
// logs automatically.
func load(ep endpoint, logf zk.Logger) (*loaded, error) {
	d, err := ep.connect()
	if err != nil {
		return nil, err
	}
	d.SetLogger(logf)

	serial, serr := d.SerialNumber()
	if serr != nil {
		logf("serial number unavailable: %v", serr)
	}
	fw, ferr := d.FirmwareVersion()
	if ferr != nil {
		logf("firmware version unavailable: %v", ferr)
	}
	users, err := d.Users()
	if err != nil {
		d.Close()
		return nil, err
	}
	// Every query empty, including the two identity strings: the SDK interface
	// is not serving data. Say so instead of claiming an empty device.
	if serial == "" && fw == "" && len(users) == 0 {
		d.Close()
		return nil, fmt.Errorf("%w: no serial, no version, no users", zk.ErrDeviceSilent)
	}
	if serial == "" {
		serial = "unknown"
	}
	if fw == "" {
		fw = "unknown"
	}
	fingers, ferr := d.FingerCounts()
	if ferr != nil {
		logf("fingerprint counts unavailable: %v", ferr)
	}
	return &loaded{dev: d, serial: serial, fw: fw, users: users, fingers: fingers}, nil
}

func (a *app) disconnect() {
	d := a.dev
	a.dev = nil
	go d.Close()
	a.serial, a.firmware = "", ""
	a.fingers, a.att = nil, nil
	a.setUsers(nil)
	a.connectBtn.SetText(T("Connect"))
	a.mw.SetTitle(appName)
	a.setStatus(a.dotGrey, T("Disconnected"))
	a.log("disconnected")
}

func (a *app) onRefresh() {
	if a.dev == nil || a.busy {
		return
	}
	d := a.dev
	a.setBusy(true)
	go func() {
		users, err := d.Users()
		var fingers map[uint16]int
		if err == nil {
			if fingers, err = d.FingerCounts(); err != nil {
				// The count is a column, not the reason the operator pressed
				// Refresh: keep the table, log the miss.
				a.log("fingerprint counts unavailable: %v", err)
				err = nil
			}
		}
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Refresh failed"), err)
				return
			}
			if fingers != nil {
				a.fingers = fingers
			}
			a.setUsers(users)
			if len(users) == 0 {
				a.setStatus(a.dotGreen, T("Connected · no users on device"))
			} else {
				a.setStatus(a.dotGreen, Tf("Connected · %s · %d users", a.serial, len(users)))
			}
		})
	}()
}

func (a *app) onBackup() {
	if a.dev == nil || len(a.users) == 0 {
		return
	}
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed"), err)
		return
	}
	a.log("backup written: %s", path)
	a.info(T("Backup saved"), path)
}

// onSaveEdit writes the edited name, card and password back onto the selected
// user's record; privilege, user ID and fingerprints are left alone.
func (a *app) onSaveEdit() {
	u, ok := a.selected()
	if a.dev == nil || !ok || a.busy {
		return
	}
	name := strings.TrimSpace(a.editNameE.Text())
	cardStr := asciiDigits(strings.TrimSpace(a.editCardE.Text()))
	pass := asciiDigits(strings.TrimSpace(a.editPassE.Text()))

	var card uint64
	if cardStr != "" {
		var err error
		card, err = strconv.ParseUint(cardStr, 10, 32)
		if err != nil {
			a.problem(T("Card number"), T("The card number must be digits only, or left empty."))
			return
		}
	}
	if msg := pinProblem(pass, a.dev.MaxPasswordLen()); msg != "" {
		a.problem(T("Password not accepted"), msg)
		return
	}

	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	if !a.confirm(T("Confirm user change"), fmt.Sprintf("This will change the record for user %s (%s) on the device.\n\nA backup has been saved to:\n%s\n\nContinue?", u.UserID, displayName(u), path)) {
		return
	}

	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Writing…"))
	a.log("edit uid %d (user %s)", u.UID, u.UserID)
	go func() {
		// Same rule as promotion: build the record from the device's current
		// copy, not from what the table showed when it was last read.
		users, err := d.Users()
		var target zk.User
		if err == nil {
			found := false
			for _, x := range users {
				if x.UID == u.UID && x.UserID == u.UserID {
					target, found = x, true
					break
				}
			}
			if !found {
				err = fmt.Errorf("user %s is no longer on the device, refresh and try again", u.UserID)
			}
		}
		if err == nil {
			target.Name = name
			target.Card = uint32(card)
			target.Password = pass
			err = d.UpsertUser(target)
		}
		if err == nil {
			users, err = d.Users()
		}
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Change failed"), err)
				return
			}
			a.setUsers(users)
			a.setStatus(a.dotGreen, Tf("Connected · user %s updated", u.UserID))
			a.info(T("User updated"), fmt.Sprintf("User %s (%s) was written and read back from the device.", u.UserID, displayName(target)))
		})
	}()
}

func (a *app) onDeleteUser() {
	u, ok := a.selected()
	if a.dev == nil || !ok || a.busy {
		return
	}
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	text := fmt.Sprintf("This will DELETE user %s (%s) from the device, together with their fingerprints.\n\nIt cannot be undone from this app. The backup at\n%s\nholds their name, card and privilege, but not the fingerprints.\n\nDelete?", u.UserID, displayName(u), path)
	if !a.confirm(T("Delete user"), text) {
		return
	}

	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Deleting…"))
	a.log("delete uid %d (user %s)", u.UID, u.UserID)
	go func() {
		users, err := d.Users()
		stillThere := false
		if err == nil {
			for _, x := range users {
				if x.UID == u.UID && x.UserID == u.UserID {
					stillThere = true
					break
				}
			}
			if !stillThere {
				err = fmt.Errorf("user %s is no longer on the device, refresh and try again", u.UserID)
			}
		}
		if err == nil {
			err = d.DeleteUser(u.UID)
		}
		if err == nil {
			users, err = d.Users()
		}
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Delete failed"), err)
				return
			}
			delete(a.fingers, u.UID)
			a.setUsers(users)
			a.setStatus(a.dotGreen, Tf("Connected · user %s deleted", u.UserID))
			a.info(T("User deleted"), fmt.Sprintf("User %s (%s) is gone from the device; reading the table back confirmed it.", u.UserID, displayName(u)))
		})
	}()
}

// onRestore compares a backup file with the device and offers to write the
// differences back. It never creates or deletes users and never touches
// passwords.
func (a *app) onRestore() {
	if a.dev == nil || a.busy || len(a.users) == 0 {
		return
	}
	fd := &walk.FileDialog{
		Title:  T("Open a backup to restore"),
		Filter: "Backup files (*.json)|*.json|All files (*.*)|*.*",
	}
	if dir, err := exeDir(); err == nil {
		fd.InitialDirPath = dir
	}
	ok, err := fd.ShowOpen(a.mw)
	if err != nil {
		a.fail(T("Cannot open file"), err)
		return
	}
	if !ok {
		return
	}
	backup, err := store.LoadBackup(fd.FilePath)
	if err != nil {
		a.fail(T("Cannot read backup"), err)
		return
	}
	name := filepath.Base(fd.FilePath)
	d := a.dev

	a.setBusy(true)
	a.log("restore: comparing %s with the device", name)
	go func() {
		users, err := d.Users()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Restore failed"), err)
				return
			}
			a.setUsers(users)
			plan := store.PlanRestore(backup, users)
			if len(plan.Changes) == 0 {
				a.log("restore: nothing to do (%s)", plan.Summary())
				a.info(T("Nothing to restore"), fmt.Sprintf("The device already matches %s.\n\n%s\n\n%s", name, plan.Summary(), plan.Details(10)))
				return
			}
			text := fmt.Sprintf("Restore %d user(s) from %s?\n\n%s\n\n%s\n\nNames, cards, groups and privilege come from the file. Passwords are not in it, so the ones on the device stay. A backup of the current table is written first.",
				len(plan.Changes), name, plan.Summary(), plan.Details(12))
			if !a.confirm(T("Confirm restore"), text) {
				a.log("restore cancelled")
				return
			}
			a.startRestore(d, plan)
		})
	}()
}

func (a *app) startRestore(d *zk.Device, plan store.Plan) {
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	a.log("restore: backup written to %s", filepath.Base(path))
	a.setBusy(true)
	a.setStatus(a.dotGrey, fmt.Sprintf("Restoring %d user(s)…", len(plan.Changes)))
	go func() {
		var failed []string
		for i, c := range plan.Changes {
			a.log("restore %d/%d: uid %d (user %s)", i+1, len(plan.Changes), c.Target.UID, c.Target.UserID)
			if err := d.UpsertUser(c.Target); err != nil {
				failed = append(failed, fmt.Sprintf("user %s: %v", c.Target.UserID, err))
			}
		}
		users, err := d.Users()
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Restore could not re-read the device"), err)
				return
			}
			a.setUsers(users)
			done := len(plan.Changes) - len(failed)
			if len(failed) == 0 {
				a.setStatus(a.dotGreen, Tf("Connected · restored %d user(s)", done))
				a.info(T("Restore finished"), fmt.Sprintf("%d user(s) updated from the backup.\nEach one was read back from the device to confirm it.", done))
				return
			}
			a.setStatus(a.dotRed, fmt.Sprintf("%d of %d restored, %d failed", done, len(plan.Changes), len(failed)))
			a.fail(T("Restore finished with failures"), fmt.Errorf("%s", strings.Join(failed, "\n")))
		})
	}()
}

func (a *app) writeBackup() (string, error) {
	dir, err := exeDir()
	if err != nil {
		return "", err
	}
	return store.WriteBackup(dir, a.serial, a.firmware, a.dev.RecordSize(), a.users)
}

func (a *app) onPromote() {
	u, ok := a.selected()
	if a.dev == nil || !ok || a.busy {
		return
	}
	pass := asciiDigits(strings.TrimSpace(a.promPass.Text()))
	if msg := pinProblem(pass, a.dev.MaxPasswordLen()); msg != "" {
		a.problem(T("Password not accepted"), msg)
		return
	}
	if pass == "" && !a.confirm(T("No password"), fmt.Sprintf("User %s (%s) becomes an administrator, but without a password they cannot enter the device menu unless they also have a fingerprint or card.\n\nThe password already on the device is kept.\n\nContinue?", u.UserID, displayName(u))) {
		return
	}
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	if !a.confirm(T("Confirm administrator change"), fmt.Sprintf("This will change the record for user %s (%s) on the device.\n\nA backup has been saved to:\n%s\n\nContinue?", u.UserID, displayName(u), path)) {
		return
	}

	d := a.dev
	uid := u.UID
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Writing…"))
	a.log("promote uid %d (user %s) to privilege 14", uid, u.UserID)
	go func() {
		// Re-read first: the record is modified from what is on the device now,
		// not from what the table showed a minute ago.
		users, err := d.Users()
		var target zk.User
		if err == nil {
			found := false
			for _, x := range users {
				if x.UID == uid {
					target, found = x, true
					break
				}
			}
			if !found {
				err = fmt.Errorf("user %s is no longer on the device, refresh and try again", u.UserID)
			}
		}
		if err == nil {
			target.Privilege = zk.PrivilegeAdmin
			target.Password = pass
			err = d.UpsertUser(target)
		}
		if err == nil {
			users, err = d.Users()
		}
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Promotion failed"), err)
				return
			}
			a.setUsers(users)
			a.promPass.SetText(T(""))
			a.setStatus(a.dotGreen, Tf("Connected · user %s is now an administrator", target.UserID))
			a.info(T("Administrator set"), fmt.Sprintf("User %s (%s) is now an administrator on the device.\n\nTest it now: press M/OK on the keypad, enter user ID %s and the password.", target.UserID, displayName(target), target.UserID))
		})
	}()
}

func (a *app) onCreate() {
	if a.dev == nil || a.busy {
		return
	}
	id := asciiDigits(strings.TrimSpace(a.newIDE.Text()))
	name := strings.TrimSpace(a.newNameE.Text())
	pass := asciiDigits(strings.TrimSpace(a.newPassE.Text()))
	cardStr := asciiDigits(strings.TrimSpace(a.newCardE.Text()))

	if !a.newIDValid() {
		a.problem(T("User ID not usable"), T("The user ID must be digits only and must not already exist on the device."))
		return
	}
	var card uint64
	if cardStr != "" {
		var err error
		card, err = strconv.ParseUint(cardStr, 10, 32)
		if err != nil {
			a.problem(T("Card number"), T("The card number must be digits only, or left empty."))
			return
		}
	}
	if msg := pinProblem(pass, a.dev.MaxPasswordLen()); msg != "" {
		a.problem(T("Password not accepted"), msg)
		return
	}
	privilege := zk.PrivilegeUser
	if a.createAdmin.Checked() {
		privilege = zk.PrivilegeAdmin
		if name == "" {
			name = "recovery"
		}
	}
	role := "user"
	if a.createAdmin.Checked() {
		role = "administrator"
	}
	if pass == "" && !a.confirm(T("No password"), fmt.Sprintf("This %s is created without a password.\n\nThey will not be able to identify themselves on the device until a fingerprint, card or password is enrolled for them.\n\nContinue?", role)) {
		return
	}
	path, err := a.writeBackup()
	if err != nil {
		a.fail(T("Backup failed, nothing was written"), err)
		return
	}
	if !a.confirm(T("Confirm new user"), fmt.Sprintf("This will create %s %s (%s) on the device.\n\nA backup has been saved to:\n%s\n\nContinue?", role, id, name, path)) {
		return
	}

	d := a.dev
	a.setBusy(true)
	a.setStatus(a.dotGrey, T("Writing…"))
	a.log("create %s %s (name %s)", role, id, name)
	go func() {
		users, err := d.Users()
		if err == nil {
			for _, x := range users {
				if x.UserID == id {
					err = fmt.Errorf("user ID %s already exists on the device, refresh and try again", id)
					break
				}
			}
		}
		var u zk.User
		if err == nil {
			u = zk.User{UID: zk.NextUID(users), UserID: id, Name: name, Privilege: privilege, Password: pass, Card: uint32(card), GroupID: "0"}
			err = d.UpsertUser(u)
		}
		if err == nil {
			users, err = d.Users()
		}
		a.mw.Synchronize(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus(a.dotRed, summary(err))
				a.fail(T("Create failed"), err)
				return
			}
			a.setUsers(users)
			a.newIDE.SetText(T(""))
			a.newNameE.SetText(T(""))
			a.newPassE.SetText(T(""))
			a.newCardE.SetText(T(""))
			a.setStatus(a.dotGreen, Tf("Connected · created %s %s", role, id))
			hint := "Test it on the keypad: fingerprint, card or the password you set."
			if privilege == zk.PrivilegeAdmin {
				hint = "Test it now: press M/OK on the keypad, enter user ID " + id + " and the password to open the menu."
			}
			a.info(T("User created"), fmt.Sprintf("%s %s (%s) was created and read back from the device.\n\n%s", roleTitle(role), id, name, hint))
		})
	}()
}

func (a *app) selected() (zk.User, bool) {
	i := a.tv.CurrentIndex()
	if i < 0 || i >= len(a.rows) {
		return zk.User{}, false
	}
	return a.rows[i], true
}

func (a *app) onSelectionChanged() {
	if u, ok := a.selected(); ok {
		a.promoteInfo.SetText(fmt.Sprintf("Selected: user %s — %s (%s)", u.UserID, displayName(u), privilegeLabel(u.Privilege)))
		a.editInfo.SetText(fmt.Sprintf("Editing user %s — %s", u.UserID, displayName(u)))
		a.editNameE.SetText(u.Name)
		a.editCardE.SetText(T(""))
		if u.Card != 0 {
			a.editCardE.SetText(fmt.Sprint(u.Card))
		}
		a.editPassE.SetText(T(""))
	} else {
		a.promoteInfo.SetText(T("Select a user in the table above."))
		a.editInfo.SetText(T("Select a user in the table above."))
		a.editNameE.SetText(T(""))
		a.editCardE.SetText(T(""))
		a.editPassE.SetText(T(""))
	}
	a.updateActions()
}

func (a *app) updateActions() {
	connected := a.dev != nil
	_, hasSelection := a.selected()
	a.connectBtn.SetEnabled(!a.busy)
	a.modeC.SetEnabled(!a.busy && !connected)
	a.ipE.SetEnabled(!a.busy && !connected && a.mode() != "usb")
	a.portE.SetEnabled(!a.busy && !connected)
	a.keyE.SetEnabled(!a.busy && !connected)
	a.timeoutE.SetEnabled(!a.busy && !connected)
	a.refreshBtn.SetEnabled(connected && !a.busy)
	a.backupBtn.SetEnabled(connected && len(a.users) > 0 && !a.busy)
	a.restoreBtn.SetEnabled(connected && len(a.users) > 0 && !a.busy)
	a.infoBtn.SetEnabled(connected && !a.busy)
	a.editSaveBtn.SetEnabled(connected && hasSelection && !a.busy)
	a.editDeleteBtn.SetEnabled(connected && hasSelection && !a.busy)
	a.promoteBtn.SetEnabled(connected && hasSelection && !a.busy)
	a.createBtn.SetEnabled(connected && a.newIDValid() && !a.busy)
	a.updateCreateHint()
}

func (a *app) setBusy(b bool) {
	a.busy = b
	a.updateActions()
}

func (a *app) setUsers(users []zk.User) {
	keep := ""
	if u, ok := a.selected(); ok {
		keep = u.UserID
	}
	a.users = users
	a.applyFilter()
	if keep == "" {
		return
	}
	for i, u := range a.rows {
		if u.UserID == keep {
			a.tv.SetCurrentIndex(i)
			return
		}
	}
}

// applyFilter rebuilds the visible rows from a.users and the search box.
func (a *app) applyFilter() {
	query := ""
	if a.searchE != nil {
		query = a.searchE.Text()
	}
	a.rows = filterUsers(a.users, query)
	a.model.fingers = a.fingers
	a.model.set(a.rows)
	if strings.TrimSpace(query) == "" {
		a.usersCaption.SetText(Tf("Users · %d", len(a.users)))
	} else {
		a.usersCaption.SetText(Tf("Users · %d of %d", len(a.rows), len(a.users)))
	}
	a.refreshEmptyState()
	a.onSelectionChanged()
}

// refreshEmptyState swaps the table for a centred message when there is nothing
// to show, so an empty area never looks like a broken table.
func (a *app) refreshEmptyState() {
	empty := len(a.rows) == 0
	a.tv.SetVisible(!empty)
	a.emptyPanel.SetVisible(empty)
	switch {
	case a.dev == nil:
		a.emptyTitle.SetText(T("Not connected"))
		a.emptyHint.SetText(T("Enter the terminal's address above and press Connect."))
	case len(a.users) == 0:
		a.emptyTitle.SetText(T("No users on device"))
		a.emptyHint.SetText(T("The terminal returned an empty user table. Press Refresh to read it again."))
	case empty:
		a.emptyTitle.SetText(T("No matching users"))
		a.emptyHint.SetText(T("Nothing matches the search. Clear the search box to see the whole table."))
	}
}

func (a *app) newIDValid() bool {
	id := asciiDigits(strings.TrimSpace(a.newIDE.Text()))
	if !isDigits(id) {
		return false
	}
	if _, err := strconv.ParseUint(id, 10, 32); err != nil {
		return false
	}
	return !a.userIDTaken(id)
}

func (a *app) userIDTaken(id string) bool {
	for _, u := range a.users {
		if u.UserID == id {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// updateCreateHint explains the create form while the operator types, instead
// of only when the button stays disabled for no visible reason.
func (a *app) updateCreateHint() {
	if a.createHint == nil {
		return
	}
	id := asciiDigits(strings.TrimSpace(a.newIDE.Text()))
	switch {
	case a.dev == nil:
		a.createHint.SetText(T("User ID must be free on the device."))
		a.createHint.SetTextColor(inkMuted)
	case id == "":
		a.createHint.SetText(fmt.Sprintf("User ID: digits only. Password: up to %d digits.", a.dev.MaxPasswordLen()))
		a.createHint.SetTextColor(inkMuted)
	case !isDigits(id):
		a.createHint.SetText(T("User ID must be digits only."))
		a.createHint.SetTextColor(inkBad)
	case a.userIDTaken(id):
		a.createHint.SetText("User ID " + id + " is already on the device.")
		a.createHint.SetTextColor(inkBad)
	default:
		if _, err := strconv.ParseUint(id, 10, 32); err != nil {
			a.createHint.SetText(T("User ID is too large for the device."))
			a.createHint.SetTextColor(inkBad)
			return
		}
		a.createHint.SetText("Ready to create user " + id + ".")
		a.createHint.SetTextColor(inkMuted)
	}
}

func (a *app) setStatus(dot *walk.Bitmap, text string) {
	if a.statusIcon != nil && dot != nil {
		a.statusIcon.SetImage(dot)
	}
	if a.statusText == nil {
		return
	}
	a.statusText.SetText(text)
	switch dot {
	case a.dotGreen:
		a.statusText.SetTextColor(inkOK)
	case a.dotRed:
		a.statusText.SetTextColor(inkBad)
	default:
		a.statusText.SetTextColor(inkMuted)
	}
}

func dotBitmap(dpi int, r, g, b uint8) *walk.Bitmap {
	if dpi <= 0 {
		dpi = 96
	}
	n := 12 * dpi / 96
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	c := color.RGBA{R: r, G: g, B: b, A: 0xff}
	radius := float64(n)/2 - 0.5
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			dx := float64(x) + 0.5 - float64(n)/2
			dy := float64(y) + 0.5 - float64(n)/2
			if dx*dx+dy*dy <= radius*radius {
				img.Set(x, y, c)
			}
		}
	}
	bm, err := walk.NewBitmapFromImageForDPI(img, dpi)
	if err != nil {
		return nil
	}
	return bm
}

func roleTitle(role string) string {
	if role == "administrator" {
		return "Administrator"
	}
	return "User"
}

func displayName(u zk.User) string {
	if u.Name == "" {
		return "no name"
	}
	return u.Name
}

// pinProblem returns an operator-facing message, or "" if the password is usable.
func pinProblem(p string, max int) string {
	if p == "" {
		return ""
	}
	if len(p) > max {
		return fmt.Sprintf("This device's record layout holds at most %d digits.", max)
	}
	for _, r := range p {
		if r < '0' || r > '9' {
			return "The password must be digits only, for the keypad."
		}
	}
	return ""
}

func exeDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// workArea is the desktop size the window must fit into, in native pixels.
func workArea() (w, h int, ok bool) {
	var r struct{ Left, Top, Right, Bottom int32 }
	user32 := syscall.NewLazyDLL("user32.dll")
	const getWorkArea = 0x0030 // SPI_GETWORKAREA
	okCall, _, _ := user32.NewProc("SystemParametersInfoW").Call(getWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if okCall == 0 {
		return 0, 0, false
	}
	return int(r.Right - r.Left), int(r.Bottom - r.Top), true
}

// fitToScreen keeps the DPI-scaled window inside the desktop work area, so a
// 125–200% display does not open it half off-screen.
func fitToScreen(mw *walk.MainWindow) {
	w, h, ok := workArea()
	if !ok {
		return
	}
	b := mw.BoundsPixels()
	if b.Width <= w && b.Height <= h {
		return
	}
	b.Width, b.Height = min(b.Width, w), min(b.Height, h)
	mw.SetBoundsPixels(b)
}

// systemDPI asks Windows for the screen's DPI before any window exists, so px
// can scale the sizes above. 96 when the call fails (e.g. over a headless test
// session), which leaves them as declared.
func systemDPI() int {
	user32 := syscall.NewLazyDLL("user32.dll")
	gdi32 := syscall.NewLazyDLL("gdi32.dll")
	getDC, releaseDC := user32.NewProc("GetDC"), user32.NewProc("ReleaseDC")
	getDeviceCaps := gdi32.NewProc("GetDeviceCaps")
	const logPixelsX = 88
	hdc, _, _ := getDC.Call(0)
	if hdc == 0 {
		return 96
	}
	defer releaseDC.Call(0, hdc)
	if dpi, _, _ := getDeviceCaps.Call(hdc, logPixelsX); dpi >= 96 {
		return int(dpi)
	}
	return 96
}
