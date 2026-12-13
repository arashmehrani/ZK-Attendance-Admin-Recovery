package ui

import (
	"sort"
	"strconv"
	"strings"

	"github.com/lxn/walk"

	"zk-attendance-admin-recovery/internal/zk"
)

// userModel feeds the table. The slice is shared with app.users, so a row index
// is valid for both.
type userModel struct {
	walk.TableModelBase
	walk.SorterBase
	users   []zk.User
	fingers map[uint16]int
}

// ColumnSortable enables sorting by clicking a header.
func (m *userModel) ColumnSortable(col int) bool { return col >= 0 && col <= 5 }

// Sort orders the rows in place, so app.rows (the same array) stays in step.
func (m *userModel) Sort(col int, order walk.SortOrder) error {
	sort.SliceStable(m.users, func(i, j int) bool {
		if order == walk.SortDescending {
			return m.less(m.users[j], m.users[i], col)
		}
		return m.less(m.users[i], m.users[j], col)
	})
	m.PublishRowsReset()
	return m.SorterBase.Sort(col, order)
}

func (m *userModel) less(a, b zk.User, col int) bool {
	switch col {
	case 0:
		return a.UID < b.UID
	case 1:
		ai, _ := strconv.ParseUint(a.UserID, 10, 64)
		bi, _ := strconv.ParseUint(b.UserID, 10, 64)
		if ai != bi {
			return ai < bi
		}
		return a.UserID < b.UserID
	case 2:
		return normalizeFa(a.Name) < normalizeFa(b.Name)
	case 3:
		return a.Privilege < b.Privilege
	case 4:
		return a.Card < b.Card
	case 5:
		return m.fingers[a.UID] < m.fingers[b.UID]
	}
	return false
}

func (m *userModel) RowCount() int { return len(m.users) }

func (m *userModel) Value(row, col int) interface{} {
	if row < 0 || row >= len(m.users) {
		return ""
	}
	u := m.users[row]
	switch col {
	case 0:
		return u.UID
	case 1:
		return u.UserID
	case 2:
		return u.Name
	case 3:
		return privilegeLabel(u.Privilege)
	case 4:
		if u.Card == 0 {
			return ""
		}
		return u.Card
	case 5:
		if n := m.fingers[u.UID]; n > 0 {
			return n
		}
		return ""
	}
	return ""
}

func (m *userModel) set(users []zk.User) {
	m.users = users
	m.PublishRowsReset()
}

// privilegeLabel always starts with the raw number: an unrecognised privilege
// must show as itself, never as a guess.
func privilegeLabel(p uint8) string {
	switch p {
	case zk.PrivilegeUser:
		return T("0 · user")
	case 2:
		return T("2 · enroller")
	case zk.PrivilegeAdmin:
		return T("14 ★ admin")
	}
	return strconv.Itoa(int(p))
}

// StyleCell makes administrator rows stand out.
func (a *app) StyleCell(style *walk.CellStyle) {
	row := style.Row()
	if row < 0 || row >= len(a.rows) {
		return
	}
	if a.rows[row].Privilege == zk.PrivilegeAdmin {
		style.Font = a.bold
		style.TextColor = walk.RGB(0x1f, 0x5c, 0x2e)
	}
}

// persianFold makes a search tolerant of the two letter forms that a Persian
// keyboard and the terminal's Arabic code page disagree on: a user searching
// for "صمدی" must find the device's "صمدي".
var persianFold = strings.NewReplacer(
	"\u064a", "\u06cc", // Arabic yeh -> Farsi yeh
	"\u0643", "\u06a9", // Arabic kaf -> keheh
	"\u200c", "", // zero-width non-joiner
	"\u0640", "", // tatweel
)

func normalizeFa(s string) string {
	return persianFold.Replace(strings.ToLower(s))
}

// asciiDigits maps Persian (۰–۹) and Arabic-Indic (٠–٩) digits to ASCII, so a
// technician typing on a Persian keyboard can enter IDs, cards and passwords.
func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, s)
}

// filterUsers keeps the rows whose name, user ID or card contains the query.
func filterUsers(users []zk.User, query string) []zk.User {
	q := normalizeFa(asciiDigits(strings.TrimSpace(query)))
	if q == "" {
		return users
	}
	out := make([]zk.User, 0, len(users))
	for _, u := range users {
		if strings.Contains(normalizeFa(u.Name), q) ||
			strings.Contains(u.UserID, q) ||
			(u.Card != 0 && strings.Contains(strconv.FormatUint(uint64(u.Card), 10), q)) {
			out = append(out, u)
		}
	}
	return out
}
