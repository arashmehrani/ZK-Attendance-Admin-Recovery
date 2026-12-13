package ui

import (
	"testing"

	"zk-attendance-admin-recovery/internal/zk"
)

func TestFilterUsers(t *testing.T) {
	// Stored names use the Arabic letter forms the terminal writes (see the
	// Windows-1256 fixture in internal/zk); the queries use Farsi forms.
	users := []zk.User{
		{UID: 24, UserID: "4057", Name: "جعفر صمدي فكرت", Card: 8722973},
		{UID: 48, UserID: "4035", Name: "آرش مهراني", Card: 2968781},
		{UID: 1, UserID: "1001", Name: "Ali Rezaei"},
	}

	farsiYeh := "ی" // ی
	farsiKaf := "ک" // ک

	cases := []struct {
		query string
		want  int
		why   string
	}{
		{"", 3, "empty query keeps everything"},
		{"   ", 3, "blank query keeps everything"},
		{"جعفر", 1, "name"},
		{"صمد" + farsiYeh, 1, "Farsi yeh finds the Arabic yeh on the device"},
		{"ف" + farsiKaf + "رت", 1, "Farsi kaf finds the Arabic kaf on the device"},
		{"4035", 1, "user id"},
		{"8722973", 1, "card"},
		{"ali", 1, "case-insensitive"},
		{"zzz", 0, "no match"},
	}
	for _, c := range cases {
		if got := filterUsers(users, c.query); len(got) != c.want {
			t.Errorf("filterUsers(%q) = %d rows, want %d (%s)", c.query, len(got), c.want, c.why)
		}
	}

	// A card of 0 means "no card" and must not match every query.
	noCard := []zk.User{{UID: 1, UserID: "555", Name: "Ali"}}
	if got := filterUsers(noCard, "0"); len(got) != 0 {
		t.Errorf("query \"0\" matched a user without a card: %d rows", len(got))
	}
}

func TestSearchAcceptsPersianDigits(t *testing.T) {
	users := []zk.User{{UID: 1, UserID: "4035", Name: "Arash", Card: 8722973}}
	for _, q := range []string{"۴۰۳۵", "٤٠٣٥", "۸۷۲۲۹۷۳"} {
		if got := filterUsers(users, q); len(got) != 1 {
			t.Errorf("filterUsers(%q) = %d rows, want 1", q, len(got))
		}
	}
}

func TestAsciiDigits(t *testing.T) {
	if got := asciiDigits("۱۲۳٤٥٦"); got != "123456" {
		t.Errorf("asciiDigits = %q, want 123456", got)
	}
	if got := asciiDigits("abc-42"); got != "abc-42" {
		t.Errorf("asciiDigits changed non-digits: %q", got)
	}
}
