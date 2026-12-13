package zk_test

import (
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"zk-attendance-admin-recovery/internal/zk"
	"zk-attendance-admin-recovery/internal/zk/fakedev"
)

const testTimeout = 3 * time.Second

func start(t *testing.T, s *fakedev.Server) (string, int) {
	t.Helper()
	port, err := s.Start("127.0.0.1:0")
	if err != nil {
		t.Fatalf("start fake device: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return "127.0.0.1", port
}

func connect(t *testing.T, port int, key uint32) *zk.Device {
	t.Helper()
	d, err := zk.Connect("127.0.0.1", port, key, testTimeout)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func seed(t *testing.T, s *fakedev.Server) {
	t.Helper()
	for _, u := range []zk.User{
		// Names are short: the 28-byte layout only holds 8 bytes of name.
		{UID: 1, UserID: "1001", Name: "Ali R", Privilege: 0, Password: "1234", Card: 778899, GroupID: "1"},
		{UID: 2, UserID: "1002", Name: "Sara", Privilege: 14, Password: "9999", Card: 5, GroupID: "1"},
	} {
		if err := s.AddUser(u); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
}

func find(users []zk.User, uid uint16) (zk.User, bool) {
	for _, u := range users {
		if u.UID == uid {
			return u, true
		}
	}
	return zk.User{}, false
}

func TestReadUsers(t *testing.T) {
	for _, size := range []int{28, 72} {
		s := fakedev.New(size, 0)
		seed(t, s)
		_, port := start(t, s)
		d := connect(t, port, 0)

		users, err := d.Users()
		if err != nil {
			t.Fatalf("%d-byte read: %v", size, err)
		}
		if len(users) != 2 {
			t.Fatalf("%d-byte read: %d users, want 2", size, len(users))
		}
		if d.RecordSize() != size {
			t.Fatalf("record size = %d, want %d", d.RecordSize(), size)
		}
		ali, ok := find(users, 1)
		if !ok {
			t.Fatal("user 1 missing")
		}
		if ali.UserID != "1001" || ali.Name != "Ali R" || ali.Card != 778899 || ali.Privilege != 0 {
			t.Fatalf("%d-byte decode: %+v", size, ali)
		}
		if sara, _ := find(users, 2); sara.Privilege != zk.PrivilegeAdmin {
			t.Fatalf("%d-byte decode: admin privilege = %d", size, sara.Privilege)
		}
	}
}

func TestPromotePreservesOtherFields(t *testing.T) {
	for _, size := range []int{28, 72} {
		s := fakedev.New(size, 0)
		seed(t, s)
		_, port := start(t, s)
		d := connect(t, port, 0)

		users, err := d.Users()
		if err != nil {
			t.Fatal(err)
		}
		ali, _ := find(users, 1)
		ali.Privilege = zk.PrivilegeAdmin
		ali.Password = "4321"
		if err := d.UpsertUser(ali); err != nil {
			t.Fatalf("%d-byte promote: %v", size, err)
		}

		after, err := d.Users()
		if err != nil {
			t.Fatal(err)
		}
		got, ok := find(after, 1)
		if !ok {
			t.Fatal("user 1 gone after promote")
		}
		if got.Privilege != zk.PrivilegeAdmin {
			t.Fatalf("privilege = %d, want 14", got.Privilege)
		}
		if got.Password != "4321" {
			t.Fatalf("password = %q, want 4321", got.Password)
		}
		if got.Name != "Ali R" || got.UserID != "1001" || got.Card != 778899 || got.GroupID != "1" {
			t.Fatalf("%d-byte promote changed other fields: %+v", size, got)
		}
		if sara, _ := find(after, 2); sara.Name != "Sara" || sara.Card != 5 {
			t.Fatalf("promote touched another user: %+v", sara)
		}
	}
}

func TestPromoteWithoutPasswordKeepsExisting(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	_, port := start(t, s)
	d := connect(t, port, 0)

	users, _ := d.Users()
	ali, _ := find(users, 1)
	ali.Privilege = zk.PrivilegeAdmin // password field left empty
	if err := d.UpsertUser(ali); err != nil {
		t.Fatal(err)
	}
	after, _ := d.Users()
	got, _ := find(after, 1)
	if got.Privilege != zk.PrivilegeAdmin || got.Password != "1234" {
		t.Fatalf("got privilege %d password %q, want 14/1234", got.Privilege, got.Password)
	}
}

func TestCreateAdminOnEmptyDevice(t *testing.T) {
	// The record layout of an empty table is unknown; the 28-byte attempt is
	// ignored by the 72-byte fake, so the second attempt must succeed.
	s := fakedev.New(72, 0)
	_, port := start(t, s)
	d := connect(t, port, 0)

	users, err := d.Users()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 0 || d.RecordSize() != 0 {
		t.Fatalf("expected unknown layout, got %d users / size %d", len(users), d.RecordSize())
	}
	u := zk.User{UID: zk.NextUID(users), UserID: "2001", Name: "recovery", Privilege: zk.PrivilegeAdmin, Password: "2468"}
	if err := d.UpsertUser(u); err != nil {
		t.Fatal(err)
	}
	if d.RecordSize() != 72 {
		t.Fatalf("record size = %d, want 72", d.RecordSize())
	}
	after, _ := d.Users()
	if len(after) != 1 || after[0].UserID != "2001" || after[0].Privilege != 14 || after[0].Password != "2468" {
		t.Fatalf("%+v", after)
	}
}

func TestManyUsersSpanningDataPackets(t *testing.T) {
	s := fakedev.New(72, 0)
	for i := 1; i <= 60; i++ {
		u := zk.User{UID: uint16(i), UserID: strconv.Itoa(1000 + i), Name: "user", Privilege: 0}
		if err := s.AddUser(u); err != nil {
			t.Fatal(err)
		}
	}
	_, port := start(t, s)
	d := connect(t, port, 0)
	users, err := d.Users()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 60 {
		t.Fatalf("%d users, want 60", len(users))
	}
}

func TestDeviceThatIgnoresWritesFailsVerification(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.SetIgnoreWrites(true)
	_, port := start(t, s)
	d := connect(t, port, 0)

	users, _ := d.Users()
	ali, _ := find(users, 1)
	ali.Privilege = zk.PrivilegeAdmin
	ali.Password = "4321"
	err := d.UpsertUser(ali)
	if !errors.Is(err, zk.ErrVerifyFailed) {
		t.Fatalf("err = %v, want ErrVerifyFailed", err)
	}
}

func TestCommKey(t *testing.T) {
	s := fakedev.New(72, 1234)
	seed(t, s)
	_, port := start(t, s)

	if _, err := zk.Connect("127.0.0.1", port, 0, testTimeout); !errors.Is(err, zk.ErrUnauthorized) {
		t.Fatalf("no key: err = %v, want ErrUnauthorized", err)
	}
	if _, err := zk.Connect("127.0.0.1", port, 9999, testTimeout); !errors.Is(err, zk.ErrUnauthorized) {
		t.Fatalf("wrong key: err = %v, want ErrUnauthorized", err)
	}
	d := connect(t, port, 1234)
	if _, err := d.Users(); err != nil {
		t.Fatal(err)
	}
}

func TestUnreachable(t *testing.T) {
	// 127.0.0.1:1 refuses instantly; the point is the typed error and no hang.
	_, err := zk.Connect("127.0.0.1", 1, 0, time.Second)
	if !errors.Is(err, zk.ErrDial) {
		t.Fatalf("err = %v, want ErrDial", err)
	}
}

func TestSerialAndFirmware(t *testing.T) {
	s := fakedev.New(28, 0)
	_, port := start(t, s)
	d := connect(t, port, 0)
	if sn, err := d.SerialNumber(); err != nil || sn != "FAKE0001234567" {
		t.Fatalf("serial = %q, %v", sn, err)
	}
	if fw, err := d.FirmwareVersion(); err != nil || fw == "" {
		t.Fatalf("firmware = %q, %v", fw, err)
	}
}

func TestCommKeyZeroStillAuthenticates(t *testing.T) {
	// Firmware that challenges unconditionally must be answered with CMD_AUTH
	// even when the comm key is 0; refusing to try locks us out of real devices.
	s := fakedev.New(72, 0)
	s.SetChallengeAlways(true)
	seed(t, s)
	_, port := start(t, s)

	d := connect(t, port, 0)
	users, err := d.Users()
	if err != nil {
		t.Fatalf("read after auth with key 0: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("%d users, want 2", len(users))
	}

	if _, err := zk.Connect("127.0.0.1", port, 5, testTimeout); !errors.Is(err, zk.ErrUnauthorized) {
		t.Fatalf("wrong key on challenging device: err = %v, want ErrUnauthorized", err)
	}
}

func TestDeviceInfo(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.SetFingers(1, 2)
	s.SetFingers(2, 1)
	s.AddAttendance(zk.Attendance{UID: 1, UserID: "1001", Time: time.Date(2026, 12, 12, 8, 30, 0, 0, time.Local)})
	_, port := start(t, s)
	d := connect(t, port, 0)

	info, err := d.Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Serial != "FAKE0001234567" || info.Firmware == "" || info.Platform == "" {
		t.Fatalf("identity = %+v", info)
	}
	if info.Users != 2 || info.Fingers != 3 || info.Records != 1 {
		t.Fatalf("usage = %d users, %d fingers, %d records", info.Users, info.Fingers, info.Records)
	}
	if info.UsersCap != 3000 || info.RecordsCap != 100000 {
		t.Fatalf("capacity = %d users, %d records", info.UsersCap, info.RecordsCap)
	}
}

func TestAttendance(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	want := []time.Time{
		time.Date(2026, 12, 11, 8, 1, 2, 0, time.Local),
		time.Date(2026, 12, 11, 17, 30, 0, 0, time.Local),
		time.Date(2026, 12, 12, 7, 59, 59, 0, time.Local),
	}
	for _, ts := range want {
		s.AddAttendance(zk.Attendance{UID: 1, UserID: "1001", Time: ts, Status: 0, Punch: 255})
	}
	_, port := start(t, s)
	d := connect(t, port, 0)

	got, err := d.Attendance()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d records, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].UserID != "1001" {
			t.Fatalf("record %d user = %q", i, got[i].UserID)
		}
		if !got[i].Time.Equal(want[i]) {
			t.Fatalf("record %d time = %v, want %v", i, got[i].Time, want[i])
		}
	}
}

func TestFingerCounts(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.SetFingers(1, 2)
	s.SetFingers(2, 1)
	_, port := start(t, s)
	d := connect(t, port, 0)

	counts, err := d.FingerCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts[1] != 2 || counts[2] != 1 || len(counts) != 2 {
		t.Fatalf("counts = %v", counts)
	}
}

func TestDeleteUser(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.SetFingers(1, 2)
	_, port := start(t, s)
	d := connect(t, port, 0)

	if err := d.DeleteUser(1); err != nil {
		t.Fatal(err)
	}
	users, err := d.Users()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].UID != 2 {
		t.Fatalf("users after delete = %+v", users)
	}
	counts, err := d.FingerCounts()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := counts[1]; ok {
		t.Fatalf("fingerprints survived the delete: %v", counts)
	}
}

func TestClock(t *testing.T) {
	s := fakedev.New(72, 0)
	_, port := start(t, s)
	d := connect(t, port, 0)

	if _, err := d.Time(); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 4, 5, 6, 7, 0, time.Local)
	if err := d.SetTime(want); err != nil {
		t.Fatal(err)
	}
	got, err := d.Time()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(want) {
		t.Fatalf("clock = %v, want %v", got, want)
	}
}

func TestNetworkParams(t *testing.T) {
	s := fakedev.New(72, 0)
	_, port := start(t, s)
	d := connect(t, port, 0)

	n, err := d.NetworkParams()
	if err != nil {
		t.Fatal(err)
	}
	if n.IP != "127.0.0.1" || n.Mask != "255.255.0.0" || n.MAC != "00:17:61:00:00:01" {
		t.Fatalf("%+v", n)
	}
}

func TestTemplatesRoundTrip(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.SetFingers(1, 2)
	_, port := start(t, s)
	d := connect(t, port, 0)

	ts, err := d.Templates()
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 2 {
		t.Fatalf("%d templates, want 2", len(ts))
	}
	in := []zk.Template{{UID: 2, FID: 3, Data: []byte("0123456789abcdef")}}
	if err := d.WriteTemplates(in); err != nil {
		t.Fatal(err)
	}
	after, err := d.Templates()
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range after {
		if got.UID == 2 && got.FID == 3 {
			if string(got.Data) != string(in[0].Data) {
				t.Fatalf("template data = %q", got.Data)
			}
			return
		}
	}
	t.Fatalf("template not found after write: %+v", after)
}

func TestRestartDropsTheConnection(t *testing.T) {
	s := fakedev.New(72, 0)
	_, port := start(t, s)
	d := connect(t, port, 0)

	if err := d.Restart(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Time(); err == nil {
		t.Fatal("expected the connection to be gone after a restart")
	}
}

func TestClearAttendance(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	s.AddAttendance(zk.Attendance{UID: 1, UserID: "1001", Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)})
	_, port := start(t, s)
	d := connect(t, port, 0)

	if err := d.ClearAttendance(); err != nil {
		t.Fatal(err)
	}
	att, err := d.Attendance()
	if err != nil {
		t.Fatal(err)
	}
	if len(att) != 0 {
		t.Fatalf("%d records survived the clear", len(att))
	}
}

// TestProtocolOverByteStream drives the same protocol over a bare stream, the
// way a serial port carries it: no socket, no TCP prefix handling of its own.
func TestProtocolOverByteStream(t *testing.T) {
	s := fakedev.New(72, 0)
	seed(t, s)
	client, server := net.Pipe()
	go s.ServeConn(server)

	d, err := zk.ConnectLink(client, 0, testTimeout)
	if err != nil {
		t.Fatalf("handshake over a byte stream: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	users, err := d.Users()
	if err != nil {
		t.Fatalf("read users over a byte stream: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("%d users over a byte stream, want 2", len(users))
	}
	if u, ok := find(users, 2); !ok || u.Privilege != 14 {
		t.Fatalf("seeded admin missing over a byte stream: %+v", u)
	}
}
