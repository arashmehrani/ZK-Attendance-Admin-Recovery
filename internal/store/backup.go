package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zk-attendance-admin-recovery/internal/zk"
)

// Backup is the snapshot written before any change to the device.
//
// Passwords are not included, only whether one is set: the file is a record of
// the table for a human, not a credential store.
type Backup struct {
	ExportedAt string       `json:"exportedAt"`
	Serial     string       `json:"serial"`
	Firmware   string       `json:"firmware"`
	RecordSize int          `json:"recordSize"`
	Users      []BackupUser `json:"users"`
}

type BackupUser struct {
	UID         uint16 `json:"uid"`
	UserID      string `json:"userId"`
	Name        string `json:"name"`
	Privilege   uint8  `json:"privilege"`
	Card        uint32 `json:"card"`
	GroupID     string `json:"groupId"`
	PasswordSet bool   `json:"passwordSet"`
}

// WriteBackup writes users-<serial>-<timestamp>.json into dir and returns the path.
func WriteBackup(dir, serial, firmware string, recordSize int, users []zk.User) (string, error) {
	b := Backup{
		ExportedAt: time.Now().Format(time.RFC3339),
		Serial:     serial,
		Firmware:   firmware,
		RecordSize: recordSize,
		Users:      make([]BackupUser, 0, len(users)),
	}
	for _, u := range users {
		b.Users = append(b.Users, BackupUser{
			UID:         u.UID,
			UserID:      u.UserID,
			Name:        u.Name,
			Privilege:   u.Privilege,
			Card:        u.Card,
			GroupID:     u.GroupID,
			PasswordSet: u.Password != "",
		})
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("users-%s-%s.json", safeName(serial), time.Now().Format("20060102-150405-000")))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func safeName(s string) string {
	if s == "" {
		s = "unknown"
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '_'
	}, s)
}
