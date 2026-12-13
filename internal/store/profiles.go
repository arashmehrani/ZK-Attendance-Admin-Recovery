package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Profile is one saved connection. The database lives next to the executable.
type Profile struct {
	ID       int64
	Name     string
	Mode     string // "tcp", "serial" or "usb"; empty reads as "tcp"
	Host     string // IP address or COM port
	Port     int    // TCP port, or baud rate for a serial connection
	CommKey  uint32
	Timeout  int
	LastUsed time.Time
}

type Profiles struct{ db *sql.DB }

const profilesSchema = `CREATE TABLE IF NOT EXISTS profiles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	host TEXT NOT NULL,
	port INTEGER NOT NULL,
	comm_key INTEGER NOT NULL,
	timeout INTEGER NOT NULL,
	last_used TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'tcp'
)`

// OpenProfiles opens (and if needed creates) the profile database.
func OpenProfiles(path string) (*Profiles, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(profilesSchema); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(settingsSchema); err != nil {
		db.Close()
		return nil, err
	}
	if err := addModeColumn(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Profiles{db: db}, nil
}

// addModeColumn upgrades a database written before profiles knew the transport.
func addModeColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(profiles)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == "mode" {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.Exec(`ALTER TABLE profiles ADD COLUMN mode TEXT NOT NULL DEFAULT 'tcp'`)
	return err
}

func (p *Profiles) Close() error { return p.db.Close() }

// Save inserts or updates a profile by name.
func (p *Profiles) Save(pr Profile) error {
	if pr.Name == "" {
		return fmt.Errorf("profile name is required")
	}
	if pr.LastUsed.IsZero() {
		pr.LastUsed = time.Now()
	}
	if pr.Mode == "" {
		pr.Mode = "tcp"
	}
	_, err := p.db.Exec(`INSERT INTO profiles(name, mode, host, port, comm_key, timeout, last_used)
		VALUES(?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			mode = excluded.mode, host = excluded.host, port = excluded.port,
			comm_key = excluded.comm_key, timeout = excluded.timeout, last_used = excluded.last_used`,
		pr.Name, pr.Mode, pr.Host, pr.Port, pr.CommKey, pr.Timeout, pr.LastUsed.Format(time.RFC3339))
	return err
}

// List returns the profiles, most recently used first.
func (p *Profiles) List() ([]Profile, error) {
	rows, err := p.db.Query(`SELECT id, name, mode, host, port, comm_key, timeout, last_used
		FROM profiles ORDER BY datetime(last_used) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		var pr Profile
		var used string
		if err := rows.Scan(&pr.ID, &pr.Name, &pr.Mode, &pr.Host, &pr.Port, &pr.CommKey, &pr.Timeout, &used); err != nil {
			return nil, err
		}
		pr.LastUsed, _ = time.Parse(time.RFC3339, used)
		out = append(out, pr)
	}
	return out, rows.Err()
}

func (p *Profiles) Delete(id int64) error {
	_, err := p.db.Exec(`DELETE FROM profiles WHERE id = ?`, id)
	return err
}

// Last returns the most recently used profile.
func (p *Profiles) Last() (Profile, bool, error) {
	list, err := p.List()
	if err != nil || len(list) == 0 {
		return Profile{}, false, err
	}
	return list[0], true, nil
}
