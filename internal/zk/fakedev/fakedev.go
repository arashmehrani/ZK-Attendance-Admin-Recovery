// Package fakedev is a loopback ZKTeco terminal for tests and for demoing the
// app without hardware. It speaks the same TCP framing and record layouts as
// internal/zk, but its checksum implementation is written out separately on
// purpose: a wrong client checksum then shows up as a failed connection instead
// of being cancelled out by shared code.
package fakedev

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"zk-attendance-admin-recovery/internal/zk"
)

// Same IDs as internal/zk, repeated so this stays an independent implementation.
const (
	cmdDBRRQ         uint16 = 7
	cmdAttLog        uint16 = 13
	cmdDeleteUser    uint16 = 18
	cmdClearAttLog   uint16 = 15
	cmdConnect       uint16 = 1000
	cmdExit          uint16 = 1001
	cmdEnableDevice  uint16 = 1002
	cmdDisableDevice uint16 = 1003
	cmdRefreshData   uint16 = 1013
	cmdGetVersion    uint16 = 1100
	cmdGetTime       uint16 = 201
	cmdSetTime       uint16 = 202
	cmdRestart       uint16 = 1004
	cmdSaveTemplates uint16 = 110
	cmdAuth          uint16 = 1102
	cmdUserWRQ       uint16 = 8
	cmdUserTempRRQ   uint16 = 9
	cmdOptionsRRQ    uint16 = 11
	cmdGetFreeSizes  uint16 = 50
	cmdPrepareData   uint16 = 1500
	cmdData          uint16 = 1501
	cmdFreeData      uint16 = 1502
	cmdAckOK         uint16 = 2000
	cmdAckError      uint16 = 2001
	cmdAckUnauth     uint16 = 2005
)

type packet struct {
	cmd     uint16
	session uint16
	reply   uint16
	payload []byte
}

// Server holds the user table in memory.
type Server struct {
	ln     net.Listener
	mu     sync.Mutex
	users  [][]byte
	att    []zk.Attendance
	tpl    []zk.Template
	clock  time.Time
	upload []byte
	size   int
	key    uint32
	serial string
	fw     string
	lie    bool // accept writes and discard them, like firmware that ignores the packet
	// challenge makes CONNECT answer ACK_UNAUTH even when the comm key is 0,
	// as firmware that challenges unconditionally does.
	challenge bool

	session uint16
}

func New(recordSize int, commKey uint32) *Server {
	if recordSize != 28 && recordSize != 72 {
		recordSize = 72
	}
	return &Server{
		size: recordSize, key: commKey, serial: "FAKE0001234567",
		fw: "Ver 6.60 (fake)", session: 0x1234,
		clock: time.Date(2026, 12, 12, 10, 30, 0, 0, time.Local),
	}
}

// SetChallengeAlways makes every CONNECT answer ACK_UNAUTH until AUTH succeeds,
// even with comm key 0.
func (s *Server) SetChallengeAlways(challenge bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.challenge = challenge
}

// SetIgnoreWrites makes USER_WRQ answer ACK_OK without storing anything.
func (s *Server) SetIgnoreWrites(ignore bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lie = ignore
}

// AddAttendance seeds a punch.
func (s *Server) AddAttendance(a zk.Attendance) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.att = append(s.att, a)
}

// SetFingers seeds how many templates a user has.
func (s *Server) SetFingers(uid uint16, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.tpl[:0]
	for _, t := range s.tpl {
		if t.UID != uid {
			kept = append(kept, t)
		}
	}
	s.tpl = kept
	for i := 0; i < n; i++ {
		s.tpl = append(s.tpl, zk.Template{UID: uid, FID: uint8(i), Data: make([]byte, 16)})
	}
}

// AddUser seeds the table.
func (s *Server) AddUser(u zk.User) error {
	rec, err := zk.EncodeUser(u, s.size)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = append(s.users, rec)
	return nil
}

// Start listens on addr ("127.0.0.1:0" for tests) and returns the port.
func (s *Server) Start(addr string) (int, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return 0, err
	}
	s.ln = ln
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (s *Server) Close() error {
	if s.ln == nil {
		return nil
	}
	return s.ln.Close()
}

// ServeConn serves one already-open link. Tests use it to run the fake over a
// transport other than TCP, such as a serial-sized byte pipe.
func (s *Server) ServeConn(c net.Conn) { s.serve(c) }

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	authed := s.key == 0 && !s.challenge
	var lastReply uint16
	var haveLast bool
	for {
		p, err := readPacket(c)
		if err != nil {
			return
		}
		// Real firmware keys its replies to the sequence number in the header:
		// a repeated reply id is answered with an empty ACK_OK and no data.
		// Keeping that behaviour here makes a client that stops incrementing it
		// fail the tests instead of failing on a customer's terminal.
		if haveLast && p.reply == lastReply {
			write(c, s.session, p.reply, cmdAckOK, nil)
			continue
		}
		lastReply, haveLast = p.reply, true
		if p.cmd == cmdExit {
			write(c, s.session, p.reply, cmdAckOK, nil)
			return
		}
		if p.cmd == cmdConnect {
			if !authed {
				write(c, s.session, p.reply, cmdAckUnauth, nil)
				continue
			}
			write(c, s.session, p.reply, cmdAckOK, nil)
			continue
		}
		if p.cmd == cmdAuth {
			if p.payload != nil && string(p.payload) == string(zk.MakeCommKey(s.key, s.session)) {
				authed = true
				write(c, s.session, p.reply, cmdAckOK, nil)
			} else {
				write(c, s.session, p.reply, cmdAckUnauth, nil)
			}
			continue
		}
		if !authed {
			write(c, s.session, p.reply, cmdAckUnauth, nil)
			continue
		}
		s.handle(c, p)
	}
}

func (s *Server) handle(c net.Conn, p packet) {
	ok := func() { write(c, s.session, p.reply, cmdAckOK, nil) }
	switch p.cmd {
	case cmdUserTempRRQ:
		buf := s.table()
		write(c, s.session, p.reply, cmdPrepareData, le32(uint32(len(buf)-4)))
		for off := 0; off < len(buf); off += 1024 {
			end := off + 1024
			if end > len(buf) {
				end = len(buf)
			}
			write(c, s.session, p.reply, cmdData, buf[off:end])
		}
		ok()
	case cmdUserWRQ:
		s.writeUser(p.payload)
		ok()
	case cmdDeleteUser:
		if len(p.payload) >= 2 {
			uid := binary.LittleEndian.Uint16(p.payload)
			s.mu.Lock()
			kept := s.users[:0]
			for _, r := range s.users {
				if binary.LittleEndian.Uint16(r) != uid {
					kept = append(kept, r)
				}
			}
			s.users = kept
			keptT := s.tpl[:0]
			for _, t := range s.tpl {
				if t.UID != uid {
					keptT = append(keptT, t)
				}
			}
			s.tpl = keptT
			s.mu.Unlock()
		}
		ok()
	case cmdClearAttLog:
		s.mu.Lock()
		s.att = nil
		s.mu.Unlock()
		ok()
	case cmdAttLog:
		buf := s.attendance()
		write(c, s.session, p.reply, cmdPrepareData, le32(uint32(len(buf)-4)))
		for off := 0; off < len(buf); off += 1024 {
			end := off + 1024
			if end > len(buf) {
				end = len(buf)
			}
			write(c, s.session, p.reply, cmdData, buf[off:end])
		}
		ok()
	case cmdDBRRQ:
		if len(p.payload) > 0 && p.payload[0] == 2 {
			buf := s.templates()
			write(c, s.session, p.reply, cmdPrepareData, le32(uint32(len(buf)-4)))
			for off := 0; off < len(buf); off += 1024 {
				end := off + 1024
				if end > len(buf) {
					end = len(buf)
				}
				write(c, s.session, p.reply, cmdData, buf[off:end])
			}
			ok()
			return
		}
		write(c, s.session, p.reply, cmdAckError, nil)
	case cmdGetFreeSizes:
		buf := make([]byte, 96)
		s.mu.Lock()
		binary.LittleEndian.PutUint32(buf[16:], uint32(len(s.users)))
		binary.LittleEndian.PutUint32(buf[24:], uint32(len(s.tpl)))
		binary.LittleEndian.PutUint32(buf[32:], uint32(len(s.att)))
		binary.LittleEndian.PutUint32(buf[56:], 3000) // fingers capacity
		binary.LittleEndian.PutUint32(buf[60:], 3000) // users capacity
		binary.LittleEndian.PutUint32(buf[64:], 100000)
		s.mu.Unlock()
		write(c, s.session, p.reply, cmdAckOK, buf)
	case cmdOptionsRRQ:
		key := strings.TrimRight(string(p.payload), string(rune(0)))
		val := s.serial
		switch key {
		case "IPAddress":
			val = "127.0.0.1"
		case "NetMask":
			val = "255.255.0.0"
		case "GATEIPAddress":
			val = "127.0.0.1"
		case "MAC":
			val = "00:17:61:00:00:01"
		}
		write(c, s.session, p.reply, cmdAckOK, append([]byte(key+"="+val), 0))
	case cmdGetVersion:
		write(c, s.session, p.reply, cmdAckOK, append([]byte(s.fw), 0))
	case cmdGetTime:
		b := make([]byte, 4)
		s.mu.Lock()
		binary.LittleEndian.PutUint32(b, encodeTime(s.clock))
		s.mu.Unlock()
		write(c, s.session, p.reply, cmdAckOK, b)
	case cmdSetTime:
		if len(p.payload) >= 4 {
			s.mu.Lock()
			s.clock = decodeTime(p.payload[:4])
			s.mu.Unlock()
		}
		ok()
	case cmdRestart:
		ok()
		c.Close()
		return
	case cmdPrepareData:
		s.mu.Lock()
		s.upload = nil
		s.mu.Unlock()
		ok()
	case cmdData:
		s.mu.Lock()
		s.upload = append(s.upload, p.payload...)
		s.mu.Unlock()
		ok()
	case cmdSaveTemplates:
		s.saveTemplates()
		ok()
	case cmdDisableDevice, cmdEnableDevice, cmdRefreshData, cmdFreeData:
		ok()
	default:
		write(c, s.session, p.reply, cmdAckError, nil)
	}
}

func (s *Server) table() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	buf := make([]byte, 4, 4+len(s.users)*s.size)
	binary.LittleEndian.PutUint32(buf, uint32(len(s.users)*s.size))
	for _, r := range s.users {
		buf = append(buf, r...)
	}
	return buf
}

// writeUser mirrors the firmware: records are keyed on UID and a record of the
// wrong size is ignored without a reply change.
func (s *Server) writeUser(rec []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lie || len(rec) != s.size {
		return
	}
	uid := binary.LittleEndian.Uint16(rec)
	for i, r := range s.users {
		if binary.LittleEndian.Uint16(r) == uid {
			s.users[i] = append([]byte(nil), rec...)
			return
		}
	}
	s.users = append(s.users, append([]byte(nil), rec...))
}

func readPacket(c net.Conn) (packet, error) {
	var top [8]byte
	if _, err := io.ReadFull(c, top[:]); err != nil {
		return packet{}, err
	}
	if binary.LittleEndian.Uint16(top[0:]) != 0x5050 || binary.LittleEndian.Uint16(top[2:]) != 0x7d82 {
		return packet{}, fmt.Errorf("bad prefix % X", top[:4])
	}
	n := binary.LittleEndian.Uint32(top[4:])
	if n < 8 || n > 1<<20 {
		return packet{}, fmt.Errorf("bad length %d", n)
	}
	inner := make([]byte, n)
	if _, err := io.ReadFull(c, inner); err != nil {
		return packet{}, err
	}
	if got, want := checksum(inner), binary.LittleEndian.Uint16(inner[2:]); got != want {
		return packet{}, fmt.Errorf("checksum %04X, want %04X", want, got)
	}
	return packet{
		cmd:     binary.LittleEndian.Uint16(inner[0:]),
		session: binary.LittleEndian.Uint16(inner[4:]),
		reply:   binary.LittleEndian.Uint16(inner[6:]),
		payload: inner[8:],
	}, nil
}

func write(c net.Conn, session, reply, cmd uint16, payload []byte) error {
	inner := make([]byte, 8+len(payload))
	binary.LittleEndian.PutUint16(inner[0:], cmd)
	binary.LittleEndian.PutUint16(inner[4:], session)
	binary.LittleEndian.PutUint16(inner[6:], reply)
	copy(inner[8:], payload)
	binary.LittleEndian.PutUint16(inner[2:], checksum(inner))

	out := make([]byte, 8+len(inner))
	binary.LittleEndian.PutUint16(out[0:], 0x5050)
	binary.LittleEndian.PutUint16(out[2:], 0x7d82)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(inner)))
	copy(out[8:], inner)
	_, err := c.Write(out)
	return err
}

// checksum: CreateChecksum, with the checksum field (bytes 2..4) taken as zero.
func checksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		if i == 2 {
			continue
		}
		sum += uint32(b[i]) | uint32(b[i+1])<<8
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1])
	}
	sum = (sum & 0xffff) + (sum >> 16)
	return ^uint16(sum)
}

func le32(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

// attendance builds the 40-byte record buffer: 4-byte size, then records.
func (s *Server) attendance() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := make([]byte, 0, len(s.att)*40)
	for _, a := range s.att {
		rec := make([]byte, 40)
		binary.LittleEndian.PutUint16(rec[0:], a.UID)
		copy(rec[2:26], a.UserID)
		rec[26] = a.Status
		binary.LittleEndian.PutUint32(rec[27:], encodeTime(a.Time))
		rec[31] = a.Punch
		body = append(body, rec...)
	}
	return append(le32(uint32(len(body))), body...)
}

// templates builds [size][uid][fid][valid][data] entries.
func (s *Server) templates() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	var body []byte
	for _, t := range s.tpl {
		rec := make([]byte, 6+len(t.Data))
		binary.LittleEndian.PutUint16(rec[0:], uint16(len(rec)))
		binary.LittleEndian.PutUint16(rec[2:], t.UID)
		rec[4] = t.FID
		rec[5] = 1
		copy(rec[6:], t.Data)
		body = append(body, rec...)
	}
	return append(le32(uint32(len(body))), body...)
}

func encodeTime(t time.Time) uint32 {
	d := ((t.Year()%100)*12*31 + (int(t.Month())-1)*31 + t.Day() - 1) * 24 * 60 * 60
	return uint32(d + (t.Hour()*60+t.Minute())*60 + t.Second())
}

// saveTemplates parses head + table + fpack from the upload buffer.
func (s *Server) saveTemplates() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.upload) < 12 {
		return
	}
	tableLen := int(binary.LittleEndian.Uint32(s.upload[4:]))
	body := s.upload[12:]
	if tableLen > len(body) {
		return
	}
	table := body[:tableLen]
	fpack := body[tableLen:]
	for off := 0; off+8 <= len(table); off += 8 {
		uid := binary.LittleEndian.Uint16(table[off+1:])
		fid := table[off+3] - 0x10
		start := int(binary.LittleEndian.Uint32(table[off+4:]))
		end := len(fpack)
		if off+16 <= len(table) {
			if next := int(binary.LittleEndian.Uint32(table[off+12:])); next > start && next <= len(fpack) {
				end = next
			}
		}
		if start < 0 || start > end || end > len(fpack) {
			continue
		}
		in := zk.Template{UID: uid, FID: fid, Data: append([]byte(nil), fpack[start:end]...)}
		replaced := false
		for i, t := range s.tpl {
			if t.UID == in.UID && t.FID == in.FID {
				s.tpl[i] = in
				replaced = true
				break
			}
		}
		if !replaced {
			s.tpl = append(s.tpl, in)
		}
	}
}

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
	return time.Date(int(t)+2000, time.Month(month), int(day), int(hour), int(min), int(sec), 0, time.Local)
}
