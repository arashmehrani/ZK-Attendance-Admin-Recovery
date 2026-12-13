package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestProfiles(t *testing.T) {
	p, err := OpenProfiles(filepath.Join(t.TempDir(), "profiles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if _, ok, err := p.Last(); err != nil || ok {
		t.Fatalf("empty database: ok=%v err=%v", ok, err)
	}
	old := time.Now().Add(-time.Hour)
	if err := p.Save(Profile{Name: "office", Host: "10.0.0.5", Port: 4370, CommKey: 0, Timeout: 10, LastUsed: old}); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(Profile{Name: "gate", Host: "172.17.8.250", Port: 4370, CommKey: 1234, Timeout: 15}); err != nil {
		t.Fatal(err)
	}
	list, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "gate" {
		t.Fatalf("list = %+v", list)
	}

	// Saving the same name updates it.
	if err := p.Save(Profile{Name: "gate", Host: "172.17.8.251", Port: 4370, CommKey: 4321, Timeout: 20}); err != nil {
		t.Fatal(err)
	}
	last, ok, err := p.Last()
	if err != nil || !ok {
		t.Fatalf("last: %v %v", ok, err)
	}
	if last.Host != "172.17.8.251" || last.CommKey != 4321 || last.Timeout != 20 {
		t.Fatalf("updated profile = %+v", last)
	}

	if err := p.Delete(last.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = p.List()
	if len(list) != 1 || list[0].Name != "office" {
		t.Fatalf("after delete = %+v", list)
	}
	if err := p.Save(Profile{}); err == nil {
		t.Fatal("a profile without a name was accepted")
	}
}

func TestProfileKeepsTransport(t *testing.T) {
	p, err := OpenProfiles(filepath.Join(t.TempDir(), "profiles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if err := p.Save(Profile{Name: "counter", Mode: "serial", Host: "COM3", Port: 115200, Timeout: 10}); err != nil {
		t.Fatal(err)
	}
	list, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Mode != "serial" || list[0].Host != "COM3" || list[0].Port != 115200 {
		t.Fatalf("serial profile = %+v", list)
	}
}

// A database written before profiles knew the transport still opens, and its
// rows read as TCP.
func TestProfilesMigrateOldTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE profiles (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE,
		host TEXT NOT NULL,
		port INTEGER NOT NULL,
		comm_key INTEGER NOT NULL,
		timeout INTEGER NOT NULL,
		last_used TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO profiles(name, host, port, comm_key, timeout, last_used)
		VALUES('old', '10.0.0.9', 4370, 0, 10, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	p, err := OpenProfiles(path)
	if err != nil {
		t.Fatalf("open an old profile database: %v", err)
	}
	defer p.Close()

	list, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Mode != "tcp" || list[0].Host != "10.0.0.9" {
		t.Fatalf("migrated rows = %+v", list)
	}
	if err := p.Save(Profile{Name: "com", Mode: "serial", Host: "COM4", Port: 115200, Timeout: 10}); err != nil {
		t.Fatalf("save a serial profile after the upgrade: %v", err)
	}
}
