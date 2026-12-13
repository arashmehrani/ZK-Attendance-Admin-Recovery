package zk

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Logger receives one line per protocol operation: command, outcome, duration.
type Logger func(format string, args ...any)

// Link is the byte stream a Device talks over: a TCP socket or a serial port.
// net.Conn and the serial link both satisfy it.
type Link interface {
	io.ReadWriteCloser
	SetDeadline(t time.Time) error
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
}

// Device is a connected terminal. Every method except Close is serialised by
// the caller; the UI runs each call in its own goroutine and never overlaps
// them.
type Device struct {
	conn    Link
	timeout time.Duration
	session uint16
	replyID uint16 // sequence number for the next request; see firstReplyID
	recSize int    // user record size reported by this firmware: 28 or 72, 0 = unknown
	log     Logger
}

// Connect dials the terminal over TCP and performs the connect/auth handshake.
//
// UDP is not tried: every terminal that answers on 4370 answers on TCP, and a
// UDP fallback could only be verified against hardware.
// shortcut: no UDP fallback (see README); the transport seam is Link.
func Connect(addr string, port int, commKey uint32, timeout time.Duration) (*Device, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(addr, strconv.Itoa(port)), timeout)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDial, err)
	}
	return handshake(conn, commKey, timeout)
}

// ConnectSerial opens a serial port and performs the same handshake.
//
// The ZKTeco SDK offers three transports — TCP/IP, serial (RS232/RS485) and a
// USB client that its driver exposes as a virtual serial port — and all three
// run the same commands on top. USB is therefore this call with the port that
// USBPort found; the SDK demo connects its USB tab through Connect_Com at
// 115200 baud in exactly the same way.
//
// Unverified on hardware: the framing this client writes over serial (the same
// 8-byte header it uses for TCP) has not been captured from a terminal.
// shortcut: one terminal per link, no RS485 device-id addressing, verify with a
// capture before trusting it on a bus.
func ConnectSerial(port string, baud int, commKey uint32, timeout time.Duration) (*Device, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	l, err := openSerial(port, baud)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPort, err)
	}
	return handshake(l, commKey, timeout)
}

// ConnectLink runs the handshake over an already-open link. Tests use it to
// exercise the protocol over a transport that is not a socket.
func ConnectLink(l Link, commKey uint32, timeout time.Duration) (*Device, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return handshake(l, commKey, timeout)
}

// handshake runs CMD_CONNECT (and CMD_AUTH when the device asks for it).
func handshake(l Link, commKey uint32, timeout time.Duration) (*Device, error) {
	d := &Device{conn: l, timeout: timeout, replyID: firstReplyID}

	rep, err := d.send(cmdConnect, nil)
	if err != nil {
		l.Close()
		return nil, err
	}
	d.session = rep.session

	// The device answers the first connect with its session id, and with
	// ACK_UNAUTH when a comm key is set. The key is derived from that session.
	// A key of 0 must still be tried: firmware that challenges unconditionally
	// accepts the derived value for 0 and rejects the connect as unauthorised
	// only after CMD_AUTH.
	if rep.cmd == cmdAckUnauth {
		rep, err = d.send(cmdAuth, MakeCommKey(commKey, d.session))
		if err != nil {
			l.Close()
			return nil, err
		}
		if rep.cmd == cmdAckUnauth {
			l.Close()
			return nil, fmt.Errorf("%w: wrong comm key", ErrUnauthorized)
		}
	}
	if err := replyErr(rep); err != nil {
		l.Close()
		return nil, err
	}
	d.logf("connected, session 0x%04X", d.session)
	return d, nil
}

func (d *Device) SetLogger(l Logger) { d.log = l }

func (d *Device) logf(format string, args ...any) {
	if d.log != nil {
		d.log(format, args...)
	}
}

// send writes one request and reads exactly one reply.
func (d *Device) send(cmd uint16, payload []byte) (packet, error) {
	start := time.Now()
	inner := packet{cmd: cmd, session: d.session, reply: d.replyID, payload: payload}.marshal()
	d.replyID++
	if err := d.conn.SetWriteDeadline(time.Now().Add(d.timeout)); err != nil {
		return packet{}, fmt.Errorf("%w: %v", ErrProtocol, err)
	}
	if _, err := d.conn.Write(tcpTop(inner)); err != nil {
		return packet{}, fmt.Errorf("%w: send: %v", ErrProtocol, err)
	}
	rep, err := d.readPacket()
	if err != nil {
		d.logf("%s failed: %v", commandName(cmd), err)
		return packet{}, err
	}
	d.logf("%s (%d B) -> %s in %d ms", commandName(cmd), len(payload), commandName(rep.cmd), time.Since(start).Milliseconds())
	return rep, nil
}

// request is send plus reply classification: a non-ACK_OK reply becomes a typed error.
func (d *Device) request(cmd uint16, payload []byte) (packet, error) {
	rep, err := d.send(cmd, payload)
	if err != nil {
		return rep, err
	}
	return rep, replyErr(rep)
}

func (d *Device) readPacket() (packet, error) {
	if err := d.conn.SetReadDeadline(time.Now().Add(d.timeout)); err != nil {
		return packet{}, fmt.Errorf("%w: %v", ErrProtocol, err)
	}
	var top [8]byte
	if _, err := io.ReadFull(d.conn, top[:]); err != nil {
		return packet{}, fmt.Errorf("%w: read: %v", ErrProtocol, err)
	}
	if binary.LittleEndian.Uint16(top[0:]) != prefix1 || binary.LittleEndian.Uint16(top[2:]) != prefix2 {
		return packet{}, fmt.Errorf("%w: bad stream prefix % X", ErrProtocol, top[:4])
	}
	n := binary.LittleEndian.Uint32(top[4:])
	if n < headerSize || n > maxPacket {
		return packet{}, fmt.Errorf("%w: bad packet length %d", ErrProtocol, n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(d.conn, buf); err != nil {
		return packet{}, fmt.Errorf("%w: read body: %v", ErrProtocol, err)
	}
	return parseInner(buf), nil
}

// SerialNumber reads the factory serial number, which names the backup file.
func (d *Device) SerialNumber() (string, error) {
	rep, err := d.request(cmdOptionsRRQ, []byte("~SerialNumber\x00"))
	if err != nil {
		return "", err
	}
	return optionValue(rep.payload), nil
}

// FirmwareVersion reads the firmware string shown in the window title.
func (d *Device) FirmwareVersion() (string, error) {
	rep, err := d.request(cmdGetVersion, nil)
	if err != nil {
		return "", err
	}
	return cstr(rep.payload), nil
}

// RecordSize is the user record size the device reported (28 or 72), or 0 when
// the device has no users to learn it from.
func (d *Device) RecordSize() int { return d.recSize }

// MaxPasswordLen is the longest numeric password the record layout can hold.
func (d *Device) MaxPasswordLen() int {
	if d.recSize == 72 {
		return 8
	}
	return 5
}

// Close sends CMD_EXIT as a courtesy and drops the socket.
func (d *Device) Close() error {
	_ = d.conn.SetDeadline(time.Now().Add(time.Second))
	_, _ = d.send(cmdExit, nil)
	return d.conn.Close()
}

func optionValue(b []byte) string {
	s := cstr(b)
	if i := strings.IndexByte(s, '='); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}

// MakeCommKey is MakeKey from commpro.c, as implemented by pyzk.
func MakeCommKey(key uint32, session uint16) []byte {
	var k uint32
	for i := 0; i < 32; i++ {
		k <<= 1
		if key&(1<<i) != 0 {
			k |= 1
		}
	}
	k += uint32(session)
	b := []byte{byte(k), byte(k >> 8), byte(k >> 16), byte(k >> 24)}
	b[0] ^= 'Z'
	b[1] ^= 'K'
	b[2] ^= 'S'
	b[3] ^= 'O'
	b[0], b[1], b[2], b[3] = b[2], b[3], b[0], b[1]
	const ticks = 50
	b[0] ^= ticks
	b[1] ^= ticks
	b[2] = ticks
	b[3] ^= ticks
	return b
}
