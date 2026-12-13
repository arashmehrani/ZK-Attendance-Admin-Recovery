package zk

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// serialLink adapts a serial port to Link. A port has one read timeout instead
// of a socket's per-call deadline, so the deadline is remembered and applied to
// the next read.
type serialLink struct {
	p serial.Port

	mu     sync.Mutex
	readBy time.Time
}

// openSerial opens the port at 8N1, the setting the ZKTeco SDK demo uses
// (its USB client connects at 115200 baud on a virtual COM port).
func openSerial(port string, baud int) (Link, error) {
	port = strings.TrimSpace(port)
	if port == "" {
		return nil, fmt.Errorf("no serial port chosen")
	}
	if baud <= 0 {
		baud = 115200
	}
	p, err := serial.Open(port, &serial.Mode{
		BaudRate: baud,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	})
	if err != nil {
		return nil, err
	}
	// Anything already buffered belongs to a previous program talking to the
	// terminal; a stale byte makes the first reply look malformed.
	_ = p.ResetInputBuffer()
	_ = p.ResetOutputBuffer()
	return &serialLink{p: p}, nil
}

func (s *serialLink) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	s.readBy = t
	s.mu.Unlock()
	return nil
}

// SetWriteDeadline does nothing: writes go to the driver's queue, and a slow
// 115200-baud link must not be mistaken for a dead one.
func (s *serialLink) SetWriteDeadline(time.Time) error { return nil }

func (s *serialLink) SetDeadline(t time.Time) error { return s.SetReadDeadline(t) }

func (s *serialLink) Read(b []byte) (int, error) {
	s.mu.Lock()
	deadline := s.readBy
	s.mu.Unlock()

	d := time.Until(deadline)
	if d <= 0 {
		return 0, os.ErrDeadlineExceeded
	}
	if err := s.p.SetReadTimeout(d); err != nil {
		return 0, err
	}
	n, err := s.p.Read(b)
	if n == 0 && err == nil {
		// The library reports an expired read timeout as an empty read.
		return 0, os.ErrDeadlineExceeded
	}
	return n, err
}

func (s *serialLink) Write(b []byte) (int, error) { return s.p.Write(b) }

func (s *serialLink) Close() error { return s.p.Close() }

// Ports lists the serial ports of this PC, for the connection form.
func Ports() []string {
	list, err := serial.GetPortsList()
	if err != nil {
		return nil
	}
	return list
}

// usbVID is the USB vendor id ZKTeco uses for its USB client driver; the SDK
// demo looks for the full USB\VID_1B55&PID_B400 id, the vendor alone also
// matches the other USB models.
const usbVID = "1B55"

// USBPort returns the COM port of a ZKTeco USB client, i.e. a terminal whose
// USB port the ZKTeco driver has turned into a virtual serial port.
func USBPort() (string, bool) {
	ports, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return "", false
	}
	for _, p := range ports {
		if strings.EqualFold(p.VID, usbVID) {
			return p.Name, true
		}
	}
	return "", false
}
