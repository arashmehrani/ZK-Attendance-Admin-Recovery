package zk

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf8"
)

// The two names below were read from a real terminal. The bytes are Windows-1256:
// the terminal does not store UTF-8, which is why they used to come back empty.
var deviceNames = []struct {
	name string
	raw  []byte
}{
	{"جعفر صمدي فكرت", []byte{0xcc, 0xda, 0xdd, 0xd1, 0x20, 0xd5, 0xe3, 0xcf, 0xed, 0x20, 0xdd, 0xdf, 0xd1, 0xca}},
	{"آرش مهراني", []byte{0xc2, 0xd1, 0xd4, 0x20, 0xe3, 0xe5, 0xd1, 0xc7, 0xe4, 0xed}},
}

func TestDecodeNameFromDevice(t *testing.T) {
	for _, c := range deviceNames {
		if got := decodeName(c.raw); got != c.name {
			t.Errorf("decodeName(% X) = %q, want %q", c.raw, got, c.name)
		}
	}
	if got := decodeName([]byte("Ali Rezaei")); got != "Ali Rezaei" {
		t.Errorf("ascii name = %q", got)
	}
	// A name already stored as UTF-8 must survive unchanged.
	utf8Name := []byte("رضا")
	if !utf8.Valid(utf8Name) {
		t.Fatal("test fixture is not utf-8")
	}
	if got := decodeName(utf8Name); got != "رضا" {
		t.Errorf("utf-8 name = %q, want %q", got, "رضا")
	}
}

func TestEncodeNameMatchesDeviceBytes(t *testing.T) {
	for _, c := range deviceNames {
		if got := encodeName(c.name); !bytes.Equal(got, c.raw) {
			t.Errorf("encodeName(%q) = % X, want % X", c.name, got, c.raw)
		}
	}
}

func TestNameSurvivesARecordRoundTrip(t *testing.T) {
	for _, c := range deviceNames {
		in := User{UID: 24, UserID: "4035", Name: c.name, Privilege: PrivilegeAdmin, Password: "1234", Card: 7}
		rec, err := EncodeUser(in, 72)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rec[11:35][:len(c.raw)], c.raw) {
			t.Fatalf("record name bytes = % X, want % X", rec[11:35][:len(c.raw)], c.raw)
		}
		out := decodeUser(rec, 72)
		if out.Name != c.name {
			t.Fatalf("round trip name = %q, want %q", out.Name, c.name)
		}
	}
}

func TestDecodeUserReadsNameFromRecord(t *testing.T) {
	rec := make([]byte, 72)
	binary.LittleEndian.PutUint16(rec[0:], 48)
	copy(rec[11:35], deviceNames[1].raw)
	u := decodeUser(rec, 72)
	if u.Name != deviceNames[1].name {
		t.Fatalf("name = %q, want %q", u.Name, deviceNames[1].name)
	}
}

func TestLongNameIsCutAtACharacter(t *testing.T) {
	long := "رضا محمدی احمدی کریمی" // more than the 24-byte field
	rec, err := EncodeUser(User{UID: 1, UserID: "1001", Name: long}, 72)
	if err != nil {
		t.Fatal(err)
	}
	field := trimNUL(rec[11:35])
	if len(field) > 24 {
		t.Fatalf("field holds %d bytes", len(field))
	}
	if !utf8.Valid(field) {
		t.Fatalf("truncation split a character: % X", field)
	}
	if got := decodeName(field); got == "" || got == long {
		t.Fatalf("truncated name = %q", got)
	}
}

func TestEncodeChangesNameOnARecordFromTheDevice(t *testing.T) {
	// Rewriting a record read from the device must write changed fields, not
	// only the privilege: restore relies on this.
	rec := make([]byte, 72)
	binary.LittleEndian.PutUint16(rec[0:], 24)
	putCStr(rec[3:11], "1234")
	putName(rec[11:35], deviceNames[0].name)
	binary.LittleEndian.PutUint32(rec[35:], 8722973)
	putCStr(rec[40:47], "1")
	rec[47] = 0xAA // padding this struct does not model
	putCStr(rec[48:72], "4057")

	u := decodeUser(rec, 72)
	u.Name = "Test Name"
	out, err := EncodeUser(u, 72)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeName(out[11:35]); got != "Test Name" {
		t.Fatalf("name = %q, want Test Name", got)
	}
	if out[47] != 0xAA {
		t.Fatalf("unmodelled byte changed: %#x", out[47])
	}
	if got := cstr(out[3:11]); got != "1234" {
		t.Fatalf("password = %q, want the device's 1234", got)
	}
	if got := binary.LittleEndian.Uint32(out[35:]); got != 8722973 {
		t.Fatalf("card = %d", got)
	}
}
