package zk

import (
	"encoding/binary"
	"fmt"
	"time"
)

const stamp = "2006-01-02 15:04:05"

// Time reads the terminal clock.
func (d *Device) Time() (time.Time, error) {
	rep, err := d.request(cmdGetTime, nil)
	if err != nil {
		return time.Time{}, err
	}
	if len(rep.payload) < 4 {
		return time.Time{}, fmt.Errorf("%w: clock reply is %d bytes", ErrProtocol, len(rep.payload))
	}
	return decodeTime(rep.payload[:4]), nil
}

// SetTime writes the terminal clock and reads it back. The device's clock runs
// in local time; a minute of slack covers the round trip.
func (d *Device) SetTime(t time.Time) error {
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint32(payload, encodeTime(t))
	if _, err := d.request(cmdSetTime, payload); err != nil {
		return err
	}
	got, err := d.Time()
	if err != nil {
		return err
	}
	if diff := got.Sub(t); diff > time.Minute || diff < -time.Minute {
		return fmt.Errorf("%w: the clock read back %s, not %s", ErrVerifyFailed, got.Format(stamp), t.Format(stamp))
	}
	return nil
}

// Restart reboots the terminal. The connection drops with it.
func (d *Device) Restart() error {
	_, err := d.request(cmdRestart, nil)
	return err
}

// NetworkParams is the terminal's address configuration.
type NetworkParams struct {
	IP, Mask, Gateway, MAC string
}

// NetworkParams reads the address configuration. It is read-only: writing it
// over the wire can leave a terminal unreachable.
func (d *Device) NetworkParams() (NetworkParams, error) {
	var n NetworkParams
	opt := func(key string) string {
		rep, err := d.request(cmdOptionsRRQ, []byte(key+"\x00"))
		if err != nil {
			return ""
		}
		return optionValue(rep.payload)
	}
	n.IP = opt("IPAddress")
	n.Mask = opt("NetMask")
	n.Gateway = opt("GATEIPAddress")
	n.MAC = opt("MAC")
	if n.IP == "" && n.Mask == "" {
		return n, fmt.Errorf("%w: the device does not report its network settings", ErrProtocol)
	}
	return n, nil
}

// Template is one fingerprint template, exactly as the device stores it.
type Template struct {
	UID  uint16
	FID  uint8
	Data []byte
}

// Templates reads every fingerprint template. The bytes are the device's own
// format: useful for backup and migration, not an image.
func (d *Device) Templates() ([]Template, error) {
	buf, err := d.readBuffer(cmdDBRRQ, []byte{2}) // fct 2 = fingerprint templates
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	body := buf[4:]
	if total := int(binary.LittleEndian.Uint32(buf[:4])); total > 0 && total <= len(body) {
		body = body[:total]
	}
	var out []Template
	for off := 0; off+6 <= len(body); {
		size := int(binary.LittleEndian.Uint16(body[off:]))
		if size < 6 || off+size > len(body) {
			break
		}
		out = append(out, Template{
			UID:  binary.LittleEndian.Uint16(body[off+2:]),
			FID:  body[off+4],
			Data: append([]byte(nil), body[off+6:off+size]...),
		})
		off += size
	}
	d.logf("read %d fingerprint templates", len(out))
	return out, nil
}

// WriteTemplates uploads templates in one high-rate packet (the command pyzk
// uses) and verifies them by reading back the (uid, fid) pairs. The user records
// they belong to must already exist on the device.
func (d *Device) WriteTemplates(ts []Template) error {
	if len(ts) == 0 {
		return nil
	}
	var table, fpack []byte
	offset := uint32(0)
	for _, t := range ts {
		var e [8]byte // <bHbI: 2, uid, 0x10+fid, offset
		e[0] = 2
		binary.LittleEndian.PutUint16(e[1:], t.UID)
		e[3] = 0x10 + t.FID
		binary.LittleEndian.PutUint32(e[4:], offset)
		table = append(table, e[:]...)
		fpack = append(fpack, t.Data...)
		offset += uint32(len(t.Data))
	}
	head := make([]byte, 12)
	binary.LittleEndian.PutUint32(head[0:], 0) // no user records are rewritten
	binary.LittleEndian.PutUint32(head[4:], uint32(len(table)))
	binary.LittleEndian.PutUint32(head[8:], uint32(len(fpack)))
	packet := append(append(append([]byte{}, head...), table...), fpack...)
	if err := d.sendBuffer(packet); err != nil {
		return err
	}

	command := make([]byte, 8)
	binary.LittleEndian.PutUint32(command[0:], 12)
	binary.LittleEndian.PutUint16(command[4:], 0)
	binary.LittleEndian.PutUint16(command[6:], 8)
	if _, err := d.request(cmdSaveTemplates, command); err != nil {
		return err
	}
	if _, err := d.request(cmdRefreshData, nil); err != nil {
		d.logf("REFRESH_DATA failed: %v", err)
	}

	// Verify: every template we sent must be on the device now.
	have := map[[2]int]bool{}
	after, err := d.Templates()
	if err != nil {
		return err
	}
	for _, t := range after {
		have[[2]int{int(t.UID), int(t.FID)}] = true
	}
	for _, t := range ts {
		if !have[[2]int{int(t.UID), int(t.FID)}] {
			return fmt.Errorf("%w: template %d of user %d is not on the device", ErrVerifyFailed, t.FID, t.UID)
		}
	}
	return nil
}

// sendBuffer uploads a packet through the device's data buffer, which is how
// templates are handed over: prepare, then 1 KiB chunks.
func (d *Device) sendBuffer(buf []byte) error {
	if _, err := d.request(cmdFreeData, nil); err != nil {
		d.logf("FREE_DATA before upload failed: %v", err)
	}
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, uint32(len(buf)))
	if _, err := d.request(cmdPrepareData, size); err != nil {
		return err
	}
	for off := 0; off < len(buf); off += 1024 {
		end := off + 1024
		if end > len(buf) {
			end = len(buf)
		}
		if _, err := d.request(cmdData, buf[off:end]); err != nil {
			return err
		}
	}
	return nil
}

// encodeTime is the inverse of decodeTime.
func encodeTime(t time.Time) uint32 {
	d := ((t.Year()%100)*12*31 + (int(t.Month())-1)*31 + t.Day() - 1) * 24 * 60 * 60
	return uint32(d + (t.Hour()*60+t.Minute())*60 + t.Second())
}
