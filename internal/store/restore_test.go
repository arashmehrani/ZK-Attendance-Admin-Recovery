package store

import (
	"os"
	"path/filepath"
	"testing"

	"zk-attendance-admin-recovery/internal/zk"
)

func TestPlanRestore(t *testing.T) {
	device := []zk.User{
		{UID: 1, UserID: "1001", Name: "Ali", Privilege: 0, Password: "1234", Card: 5, GroupID: "1"},
		{UID: 2, UserID: "1002", Name: "Sara", Privilege: 14, GroupID: "1"},
		{UID: 3, UserID: "9999", Name: "Other", Privilege: 0}, // UID reused by someone else
		{UID: 4, UserID: "1004", Name: "Not in backup", Privilege: 0},
	}
	backup := &Backup{Users: []BackupUser{
		{UID: 1, UserID: "1001", Name: "Ali Rezaei", Privilege: 14, Card: 5, GroupID: "1"},
		{UID: 2, UserID: "1002", Name: "Sara", Privilege: 14, GroupID: "1"},
		{UID: 3, UserID: "1003", Name: "Gone", Privilege: 0},
		{UID: 9, UserID: "1009", Name: "Missing", Privilege: 0},
	}}

	p := PlanRestore(backup, device)
	if len(p.Changes) != 1 {
		t.Fatalf("%d changes, want 1: %s", len(p.Changes), p.Summary())
	}
	if p.Unchanged != 1 || len(p.Missing) != 1 || len(p.Mismatch) != 1 {
		t.Fatalf("plan = %s", p.Summary())
	}

	c := p.Changes[0]
	if c.Target.Name != "Ali Rezaei" || c.Target.Privilege != 14 {
		t.Fatalf("target = %+v", c.Target)
	}
	if c.Target.Card != 5 || c.Target.GroupID != "1" || c.Target.UserID != "1001" {
		t.Fatalf("restore changed fields it should keep: %+v", c.Target)
	}
	// The password is not in the backup and must stay what the device has.
	if c.Target.Password != "1234" {
		t.Fatalf("password = %q, want the device's 1234", c.Target.Password)
	}
	if got := diffText(c); got == "" {
		t.Fatal("empty diff text")
	}
}

func TestPlanRestoreNeverTouchesAReusedUID(t *testing.T) {
	device := []zk.User{{UID: 5, UserID: "2000", Name: "New Person"}}
	backup := &Backup{Users: []BackupUser{{UID: 5, UserID: "1000", Name: "Old Person", Privilege: 14}}}
	p := PlanRestore(backup, device)
	if len(p.Changes) != 0 || len(p.Mismatch) != 1 {
		t.Fatalf("plan = %+v", p)
	}
}

func TestLoadBackup(t *testing.T) {
	dir := t.TempDir()
	good, err := WriteBackup(dir, "SN1", "fw", 72, []zk.User{
		{UID: 1, UserID: "1001", Name: "جعفر صمدي فكرت", Privilege: 14},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadBackup(good)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Users) != 1 || b.Users[0].Name != "جعفر صمدي فكرت" || b.Users[0].Privilege != 14 {
		t.Fatalf("loaded %+v", b.Users)
	}

	junk := filepath.Join(dir, "junk.json")
	if err := os.WriteFile(junk, []byte(`{"hello": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBackup(junk); err == nil {
		t.Fatal("a file that is not a backup was accepted")
	}
}
