package zk

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func TestChecksumConnectPacket(t *testing.T) {
	// Byte-identical to the connect packet pyzk puts on the wire, captured from
	// a real device: 50 50 82 7D 08 00 00 00 | e8 03 17 FC 00 00 00 00
	inner := packet{cmd: cmdConnect, reply: firstReplyID}.marshal()
	want := []byte{0xe8, 0x03, 0x17, 0xfc, 0x00, 0x00, 0x00, 0x00}
	if !bytes.Equal(inner, want) {
		t.Fatalf("connect packet = % X, want % X", inner, want)
	}
	if got := binary.LittleEndian.Uint16(inner[2:]); got != 0xfc17 {
		t.Fatalf("checksum field = %04X, want FC17", got)
	}
	// The checksum field is excluded from its own sum.
	inner[2], inner[3] = 0, 0
	if got := checksum(inner); got != 0xfc17 {
		t.Fatalf("checksum with zeroed field = %04X, want FC17", got)
	}
}

func TestMakeCommKey(t *testing.T) {
	// Expected values generated with pyzk's make_commkey.
	cases := []struct {
		key     uint32
		session uint16
		want    string
	}{
		{0, 0, "617d3279"},
		{0, 0x1234, "617d326b"},
		{1, 1, "61fd3279"},
	}
	for _, c := range cases {
		if got := hex.EncodeToString(MakeCommKey(c.key, c.session)); got != c.want {
			t.Errorf("MakeCommKey(%d, %#x) = %s, want %s", c.key, c.session, got, c.want)
		}
	}
}

func TestEncodePreservesUnknownBytes(t *testing.T) {
	// A record with a group, a timezone byte and reserved bytes this struct does
	// not model. Promoting must change privilege and password only.
	rec := make([]byte, 28)
	binary.LittleEndian.PutUint16(rec[0:], 7)
	putCStr(rec[3:8], "1111")
	putCStr(rec[8:16], "Bob")
	binary.LittleEndian.PutUint32(rec[16:], 42)
	rec[21] = 3
	rec[22], rec[23] = 0xAA, 0xBB // timezone slot
	binary.LittleEndian.PutUint32(rec[24:], 1234)

	u := decodeUser(rec, 28)
	u.Privilege = PrivilegeAdmin
	u.Password = "2222"

	out, err := EncodeUser(u, 28)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{22, 23} {
		if out[i] != rec[i] {
			t.Fatalf("byte %d changed: %#x -> %#x", i, rec[i], out[i])
		}
	}
	if out[2] != 14 {
		t.Fatalf("privilege = %d, want 14", out[2])
	}
	if got := cstr(out[3:8]); got != "2222" {
		t.Fatalf("password = %q, want 2222", got)
	}
	if got := cstr(out[8:16]); got != "Bob" {
		t.Fatalf("name = %q", got)
	}
	if got := binary.LittleEndian.Uint32(out[16:]); got != 42 {
		t.Fatalf("card = %d", got)
	}
}
