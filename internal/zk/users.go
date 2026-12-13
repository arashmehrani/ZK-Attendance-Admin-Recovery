package zk

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// User is one row of the device user table.
//
// UserID is the number an employee types on the keypad. UID is the device's own
// record index: records are keyed on it, so it must never be invented when
// rewriting an existing user.
type User struct {
	UID       uint16
	UserID    string
	Name      string
	Privilege uint8 // 0 = user, 14 = administrator; any other value is passed through
	Password  string
	Card      uint32
	GroupID   string

	// raw is the record exactly as read from the device. Rewriting it with the
	// privilege and password patched preserves firmware fields this struct does
	// not model (timezone, reserved bytes) instead of zeroing them.
	raw []byte
}

// Users reads the whole user table.
func (d *Device) Users() ([]User, error) {
	count, err := d.readSizes()
	if err != nil {
		// Not fatal: the record size falls back to the buffer length.
		d.logf("GET_FREE_SIZES failed (%v), reading the user table anyway", err)
		count = 0
	}
	buf, err := d.readBuffer(cmdUserTempRRQ, []byte{5}) // fct 5 = users
	if err != nil {
		return nil, err
	}
	return d.parseUsers(buf, count)
}

// readBuffer runs the classic request / PREPARE_DATA / DATA / ACK_OK flow and
// returns the device buffer, which starts with a 4-byte length. FREE_DATA is
// always sent: without it the next read on this connection hangs.
func (d *Device) readBuffer(cmd uint16, payload []byte) ([]byte, error) {
	rep, err := d.request(cmd, payload)
	if err != nil {
		return nil, err
	}
	if rep.cmd == cmdPrepareData || rep.cmd == cmdData {
		defer func() {
			if _, err := d.request(cmdFreeData, nil); err != nil {
				d.logf("FREE_DATA failed: %v", err)
			}
		}()
	}
	var buf []byte
	for {
		switch rep.cmd {
		case cmdAckOK:
			return buf, nil
		case cmdPrepareData:
			// payload is the total size; the records follow in CMD_DATA packets
		case cmdData:
			buf = append(buf, rep.payload...)
			if len(buf) > maxPacket {
				return nil, fmt.Errorf("%w: reply larger than %d bytes", ErrProtocol, maxPacket)
			}
		default:
			return nil, replyErr(rep)
		}
		if rep, err = d.readPacket(); err != nil {
			return nil, err
		}
	}
}

// readSizes asks the device how many users it holds. The count is what tells
// 28-byte firmware from 72-byte firmware.
func (d *Device) readSizes() (int, error) {
	rep, err := d.request(cmdGetFreeSizes, nil)
	if err != nil {
		return 0, err
	}
	if len(rep.payload) < 20 {
		return 0, fmt.Errorf("%w: free sizes reply is %d bytes", ErrProtocol, len(rep.payload))
	}
	return int(int32(binary.LittleEndian.Uint32(rep.payload[16:]))), nil
}

// parseUsers slices the buffer the device sent. Layout: uint32 total size, then
// fixed-size records whose size depends on the firmware generation.
func (d *Device) parseUsers(buf []byte, count int) ([]User, error) {
	if len(buf) < 4 {
		return []User{}, nil
	}
	declared := int(binary.LittleEndian.Uint32(buf[:4]))
	body := buf[4:]
	if declared > 0 && declared <= len(body) {
		body = body[:declared]
	}
	if len(body) == 0 {
		// Nothing to learn the layout from; recSize stays 0 so a later write
		// tries both layouts.
		return []User{}, nil
	}

	size := 0
	for _, n := range []int{declared, len(body)} {
		if count > 0 && n > 0 && n%count == 0 {
			if c := n / count; c == 28 || c == 72 {
				size = c
				break
			}
		}
	}
	if size == 0 {
		switch l := len(body); {
		case l%72 == 0 && l%28 != 0:
			size = 72
		case l%28 == 0:
			size = 28 // newer firmware is the common case when 504-byte ambiguity
		default:
			return nil, fmt.Errorf("%w: %d bytes of user data is not a multiple of 28 or 72", ErrProtocol, l)
		}
	}
	d.recSize = size

	users := make([]User, 0, len(body)/size)
	for off := 0; off+size <= len(body); off += size {
		rec := body[off : off+size]
		if isZero(rec) {
			continue
		}
		users = append(users, decodeUser(rec, size))
	}
	d.logf("read %d users (record size %d, %d bytes)", len(users), size, len(body))
	return users, nil
}

// decodeUser reads the two known layouts. Offsets are from pyzk get_users:
//
//	28: <HB5s8sI x B h I   uid, privilege, password, name, card, pad, group, tz, user id
//	72: <HB8s24sI x 7s x 24s  uid, privilege, password, name, card, pad, group, pad, user id
//
// NUL termination is not guaranteed, so every string field is trimmed.
func decodeUser(rec []byte, size int) User {
	u := User{
		UID:       binary.LittleEndian.Uint16(rec[0:]),
		Privilege: rec[2],
		raw:       append([]byte(nil), rec...),
	}
	switch size {
	case 28:
		u.Password = cstr(rec[3:8])
		u.Name = decodeName(rec[8:16])
		u.Card = binary.LittleEndian.Uint32(rec[16:])
		u.GroupID = strconv.Itoa(int(rec[21]))
		u.UserID = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(rec[24:])), 10)
	case 72:
		u.Password = cstr(rec[3:11])
		u.Name = decodeName(rec[11:35])
		u.Card = binary.LittleEndian.Uint32(rec[35:])
		u.GroupID = cstr(rec[40:47])
		u.UserID = cstr(rec[48:72])
	}
	return u
}

// EncodeUser builds a user record in the given layout.
//
// When u carries a record read from the device in that same layout, the record
// is reused as the base so bytes this struct does not model (timezone, reserved
// fields) stay as they were. Every modelled field is written from the struct, so
// a changed name or card lands; the password is only written when one is given,
// because an empty one means "keep what the device has".
//
// Firmware handed a different size silently ignores the write, so the size must
// match what the device reported.
func EncodeUser(u User, size int) ([]byte, error) {
	if u.UserID == "" {
		return nil, errors.New("user ID is required")
	}
	pin := pinLen(size)
	if err := checkPin(u.Password, pin); err != nil {
		return nil, err
	}

	var b []byte
	switch size {
	case 28, 72:
		if len(u.raw) == size {
			b = append([]byte(nil), u.raw...)
		} else {
			b = make([]byte, size)
		}
	default:
		return nil, fmt.Errorf("unsupported user record size %d", size)
	}

	if u.Password != "" {
		putCStr(b[3:3+pin], u.Password)
	}

	switch size {
	case 28:
		id, err := strconv.ParseUint(u.UserID, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("user ID must be digits only, got %q", u.UserID)
		}
		group, _ := strconv.ParseUint(u.GroupID, 10, 8)
		binary.LittleEndian.PutUint16(b[0:], u.UID)
		b[2] = u.Privilege
		putName(b[8:16], u.Name)
		binary.LittleEndian.PutUint32(b[16:], u.Card)
		b[21] = byte(group)
		binary.LittleEndian.PutUint32(b[24:], uint32(id))
	case 72:
		binary.LittleEndian.PutUint16(b[0:], u.UID)
		b[2] = u.Privilege
		putName(b[11:35], u.Name)
		binary.LittleEndian.PutUint32(b[35:], u.Card)
		putCStr(b[40:47], u.GroupID)
		putCStr(b[48:72], u.UserID)
	}
	return b, nil
}

// UpsertUser creates or overwrites the record keyed on u.UID, then re-reads the
// device and returns ErrVerifyFailed unless that record is there with the
// privilege that was written. An acknowledgement alone is not success: some
// firmware accepts the packet and discards it.
//
// On an empty table the record layout is unknown, so both layouts are tried.
func (d *Device) UpsertUser(u User) error {
	sizes := []int{d.recSize}
	if d.recSize == 0 {
		sizes = []int{28, 72}
	}
	for _, size := range sizes {
		if err := d.writeUser(u, size); err != nil {
			return err
		}
		ok, err := d.userPresent(u, size)
		if err != nil {
			return err
		}
		if ok {
			d.recSize = size
			return nil
		}
		d.logf("record written as %d bytes did not appear on re-read", size)
	}
	return fmt.Errorf("%w: user %s not present with privilege %d", ErrVerifyFailed, u.UserID, u.Privilege)
}

// writeUser disables the device, writes one record, refreshes and re-enables.
// ENABLEDEVICE is sent even when the write fails: a device left disabled cannot
// clock anyone in.
func (d *Device) writeUser(u User, size int) error {
	rec, err := EncodeUser(u, size)
	if err != nil {
		return err
	}
	if _, err := d.request(cmdDisableDevice, nil); err != nil {
		return err
	}
	defer func() {
		if _, err := d.request(cmdEnableDevice, nil); err != nil {
			d.logf("ENABLE_DEVICE failed, the device stays locked until it reboots: %v", err)
		}
	}()
	if _, err := d.request(cmdUserWRQ, rec); err != nil {
		return err
	}
	if _, err := d.request(cmdRefreshData, nil); err != nil {
		// The write may still have landed; verification decides.
		d.logf("REFRESH_DATA failed: %v", err)
	}
	return nil
}

// userPresent re-reads the table and reports whether the record is there with
// the fields that were written. The password is not readable, so it is not part
// of the check.
func (d *Device) userPresent(u User, size int) (bool, error) {
	users, err := d.Users()
	if err != nil {
		return false, err
	}
	for _, x := range users {
		if x.UID == u.UID && x.UserID == u.UserID {
			return x.Privilege == u.Privilege &&
				x.Name == storedName(u.Name, size) &&
				x.Card == u.Card &&
				x.GroupID == u.GroupID, nil
		}
	}
	return false, nil
}

// storedName is the name as the field will hold it, after encoding and any
// truncation, so verification compares like with like.
func storedName(name string, size int) string {
	width := 24
	if size == 28 {
		width = 8
	}
	field := make([]byte, width)
	putName(field, name)
	return decodeName(field)
}

// NextUID returns the lowest free device index above the current maximum.
func NextUID(users []User) uint16 {
	var max uint16
	for _, u := range users {
		if u.UID > max {
			max = u.UID
		}
	}
	return max + 1
}

func pinLen(size int) int {
	if size == 72 {
		return 8
	}
	return 5
}

func checkPin(p string, max int) error {
	if len(p) > max {
		return fmt.Errorf("password is longer than %d digits, which this device's record layout holds", max)
	}
	for _, r := range p {
		if r < '0' || r > '9' {
			return errors.New("password must be digits only")
		}
	}
	return nil
}

func isZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// nameCodec is the code page terminals use for names. A Persian terminal stores
// Windows-1256 in the 24-byte name field: "جعفر" arrives as CC DA DD D1, which
// is not UTF-8. Names that are already valid UTF-8 are passed through untouched,
// so terminals written by newer tools read correctly too.
var nameCodec = charmap.Windows1256

// decodeName turns the fixed-width name field into text.
func decodeName(raw []byte) string {
	b := trimNUL(raw)
	if len(b) == 0 {
		return ""
	}
	if utf8.Valid(b) {
		return strings.TrimSpace(string(b))
	}
	if s, err := nameCodec.NewDecoder().String(string(b)); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(string(b))
}

// encodeName turns text into the bytes the name field should hold.
func encodeName(s string) []byte {
	if s == "" {
		return nil
	}
	if utf8.RuneCountInString(s) == len(s) { // pure ASCII is identical everywhere
		return []byte(s)
	}
	if b, err := nameCodec.NewEncoder().String(s); err == nil {
		return []byte(b)
	}
	return []byte(s) // the code page cannot hold it; send UTF-8 and let the firmware decide
}

// cstr trims a fixed-width field at the first NUL.
func cstr(b []byte) string {
	return strings.TrimSpace(string(trimNUL(b)))
}

func trimNUL(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return b[:i]
	}
	return b
}

// putCStr copies s into a fixed-width field, truncating and NUL-padding.
func putCStr(dst []byte, s string) {
	putBytes(dst, []byte(s))
}

// putName encodes a name for the field, cutting at a character boundary so a
// truncated name never ends in half a rune.
func putName(dst []byte, s string) {
	b := encodeName(s)
	if len(b) > len(dst) {
		b = b[:len(dst)]
		for len(b) > 0 && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	putBytes(dst, b)
}

func putBytes(dst, src []byte) {
	for i := range dst {
		dst[i] = 0
	}
	copy(dst, src)
}
