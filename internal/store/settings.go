package store

import "database/sql"

// The settings table is a small key/value store for interface state that must
// survive a restart, such as the chosen language. It shares the profile
// database so the application still writes a single file next to the exe.
const settingsSchema = `CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
)`

// Setting reads one value. ok is false when the key was never written.
func (p *Profiles) Setting(key string) (value string, ok bool, err error) {
	err = p.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetSetting writes or replaces one value.
func (p *Profiles) SetSetting(key, value string) error {
	_, err := p.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
