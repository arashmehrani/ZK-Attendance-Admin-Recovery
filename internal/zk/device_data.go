package zk

import (
	"encoding/binary"
	"fmt"
	"time"
)

// Info is the terminal's identity and how full its memory is.
type Info struct {
	Serial     string
	Platform   string
	Firmware   string
	DeviceName string
	MAC        string
	Time       time.Time // clock on the device

	Users, Fingers, Records, Cards, Faces      int
	UsersCap, FingersCap, RecordsCap, FacesCap int
}

// Info reads identity, clock and memory usage in one go.
func (d *Device) Info() (Info, error) {
	var in Info
	opt := func(key string) string {
		rep, err := d.request(cmdOptionsRRQ, []byte(key+"\x00"))
		if err != nil {
			return ""
		}
		return optionValue(rep.payload)
	}
	in.Serial = opt("~SerialNumber")
	in.Platform = opt("~Platform")
	in.MAC = opt("MAC")
	in.DeviceName = opt("~DeviceName")
	if rep, err := d.request(cmdGetVersion, nil); err == nil {
		in.Firmware = cstr(rep.payload)
	}
	if rep, err := d.request(cmdGetTime, nil); err == nil && len(rep.payload) >= 4 {
		in.Time = decodeTime(rep.payload[:4])
	}
	sizes, err := d.sizes()
	if err != nil {
		return in, err
	}
	in.Users, in.Fingers, in.Records, in.Cards = sizes.Users, sizes.Fingers, sizes.Records, sizes.Cards
	in.UsersCap, in.FingersCap, in.RecordsCap = sizes.UsersCap, sizes.FingersCap, sizes.RecordsCap
	in.Faces, in.FacesCap = sizes.Faces, sizes.FacesCap
	return in, nil
}

// sizes reads CMD_GET_FREE_SIZES: twenty int32 counters, then the face counters.
func (d *Device) sizes() (Info, error) {
	var in Info
	rep, err := d.request(cmdGetFreeSizes, nil)
	if err != nil {
		return in, err
	}
	p := rep.payload
	if len(p) < 80 {
		return in, fmt.Errorf("%w: free sizes reply is %d bytes", ErrProtocol, len(p))
	}
	at := func(i int) int { return int(int32(binary.LittleEndian.Uint32(p[i*4:]))) }
	in.Users = at(4)
	in.Fingers = at(6)
	in.Records = at(8)
	in.Cards = at(12)
	in.FingersCap = at(14)
	in.UsersCap = at(15)
	in.RecordsCap = at(16)
	if len(p) >= 92 {
		in.Faces = at(20)
		in.FacesCap = at(22)
	}
	return in, nil
}

// decodeTime unpacks the device's bit-packed timestamp.
func decodeTime(b []byte) time.Time {
	t := binary.LittleEndian.Uint32(b)
	sec := t % 60
	t /= 60
	min := t % 60
	t /= 60
	hour := t % 24
	t /= 24
	day := t%31 + 1
	t /= 31
	month := t%12 + 1
	t /= 12
	year := int(t) + 2000
	return time.Date(year, time.Month(month), int(day), int(hour), int(min), int(sec), 0, time.Local)
}

// Attendance is one punch.
type Attendance struct {
	UID    uint16
	UserID string
	Time   time.Time
	Status uint8 // raw device code: 0 check-in, 1 check-out, ...
	Punch  uint8 // raw device code; 255 is common when the device does not say
}

// Attendance reads every punch on the device.
//
// The firmware has no per-user query: the whole log comes back every time
// (a few megabytes on a busy terminal), so callers should read it once and keep
// it.
func (d *Device) Attendance() ([]Attendance, error) {
	count, _ := d.recordCount()
	buf, err := d.readBuffer(cmdAttLogRRQ, nil)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	body := buf[4:]

	size := 0
	if count > 0 && len(body)%count == 0 {
		size = len(body) / count
	}
	if size != 8 && size != 16 && size != 40 {
		switch {
		case len(body)%40 == 0:
			size = 40
		case len(body)%16 == 0:
			size = 16
		case len(body)%8 == 0:
			size = 8
		default:
			return nil, fmt.Errorf("%w: %d bytes of attendance is not 8, 16 or 40 byte records", ErrProtocol, len(body))
		}
	}
	d.logf("read attendance (%d records of %d bytes)", len(body)/size, size)

	out := make([]Attendance, 0, len(body)/size)
	for off := 0; off+size <= len(body); off += size {
		rec := body[off : off+size]
		a := Attendance{UID: binary.LittleEndian.Uint16(rec)}
		switch size {
		case 8:
			a.Status = rec[2]
			a.Time = decodeTime(rec[3:7])
			a.Punch = rec[7]
			a.UserID = fmt.Sprint(a.UID)
		case 16:
			a.UserID = fmt.Sprint(binary.LittleEndian.Uint32(rec))
			a.Time = decodeTime(rec[4:8])
			a.Status = rec[8]
			a.Punch = rec[9]
		case 40:
			a.UserID = cstr(rec[2:26])
			a.Status = rec[26]
			a.Time = decodeTime(rec[27:31])
			a.Punch = rec[31]
		}
		out = append(out, a)
	}
	return out, nil
}

// FingerCounts maps a user's device index to how many fingerprint templates it
// holds. The device returns the raw templates; only the owner is of interest
// here, so nothing biometric leaves this function.
func (d *Device) FingerCounts() (map[uint16]int, error) {
	buf, err := d.readBuffer(cmdDBRRQ, []byte{2}) // fct 2 = fingerprint templates
	if err != nil {
		return nil, err
	}
	counts := map[uint16]int{}
	if len(buf) < 4 {
		return counts, nil
	}
	body := buf[4:]
	total := int(binary.LittleEndian.Uint32(buf[:4]))
	if total > 0 && total <= len(body) {
		body = body[:total]
	}
	n := 0
	for off := 0; off+6 <= len(body); {
		size := int(binary.LittleEndian.Uint16(body[off:]))
		if size < 6 || off+size > len(body) {
			break
		}
		counts[binary.LittleEndian.Uint16(body[off+2:])]++
		n++
		off += size
	}
	d.logf("read %d fingerprint templates for %d users", n, len(counts))
	return counts, nil
}

// DeleteUser removes the record keyed on uid and confirms it is gone. The
// templates that belong to the user are removed by the firmware with it.
func (d *Device) DeleteUser(uid uint16) error {
	if _, err := d.request(cmdDisableDevice, nil); err != nil {
		return err
	}
	enabled := false
	defer func() {
		if !enabled {
			if _, err := d.request(cmdEnableDevice, nil); err != nil {
				d.logf("ENABLE_DEVICE failed, the device stays locked until it reboots: %v", err)
			}
		}
	}()

	payload := make([]byte, 2)
	binary.LittleEndian.PutUint16(payload, uid)
	if _, err := d.request(cmdDeleteUser, payload); err != nil {
		return err
	}
	if _, err := d.request(cmdRefreshData, nil); err != nil {
		d.logf("REFRESH_DATA failed: %v", err)
	}
	if _, err := d.request(cmdEnableDevice, nil); err != nil {
		d.logf("ENABLE_DEVICE failed: %v", err)
	}
	enabled = true

	users, err := d.Users()
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.UID == uid {
			return fmt.Errorf("%w: user %s is still on the device", ErrVerifyFailed, u.UserID)
		}
	}
	return nil
}

// ClearAttendance erases the whole attendance log and confirms the device holds
// no records afterwards. The firmware has no per-record or per-range delete.
func (d *Device) ClearAttendance() error {
	if _, err := d.request(cmdClearAttLog, nil); err != nil {
		return err
	}
	n, err := d.recordCount()
	if err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("%w: %d attendance records are still on the device", ErrVerifyFailed, n)
	}
	return nil
}

func (d *Device) recordCount() (int, error) {
	s, err := d.sizes()
	if err != nil {
		return 0, err
	}
	return s.Records, nil
}
