package store

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"zk-attendance-admin-recovery/internal/zk"
)

// LoadBackup reads a users-*.json file written by WriteBackup.
func LoadBackup(path string) (*Backup, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b Backup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("not a backup file: %v", err)
	}
	if b.Serial == "" && len(b.Users) == 0 {
		return nil, fmt.Errorf("not a backup file: no serial number and no users")
	}
	return &b, nil
}

// Change is one record that differs between the backup and the device.
type Change struct {
	Current zk.User // as it is on the device now
	Target  zk.User // what will be written: Current with the backed-up fields
}

// Plan is what a restore would do. Nothing is written until the operator
// confirms it.
type Plan struct {
	Changes   []Change
	Missing   []string // in the backup, no longer on the device
	Mismatch  []string // the UID now belongs to a different user ID
	Unchanged int
}

func (p Plan) Summary() string {
	return fmt.Sprintf("%d to update · %d unchanged · %d missing · %d skipped",
		len(p.Changes), p.Unchanged, len(p.Missing), len(p.Mismatch))
}

// Details lists the first limit changes in plain words.
func (p Plan) Details(limit int) string {
	var b strings.Builder
	for i, c := range p.Changes {
		if i == limit {
			fmt.Fprintf(&b, "…and %d more\n", len(p.Changes)-limit)
			break
		}
		fmt.Fprintf(&b, "• user %s: %s\n", c.Target.UserID, diffText(c))
	}
	for i, m := range p.Missing {
		if i == 5 {
			fmt.Fprintf(&b, "…and %d more missing\n", len(p.Missing)-5)
			break
		}
		fmt.Fprintf(&b, "• %s — not on the device\n", m)
	}
	for i, m := range p.Mismatch {
		if i == 5 {
			fmt.Fprintf(&b, "…and %d more skipped\n", len(p.Mismatch)-5)
			break
		}
		fmt.Fprintf(&b, "• %s\n", m)
	}
	return strings.TrimRight(b.String(), "\n")
}

// PlanRestore matches backup rows to device users by UID and works out which
// records differ.
//
// A UID whose user ID changed is skipped: records are keyed on UID, so writing
// there would overwrite a different person. Rows are never created or deleted,
// and passwords are left alone because the backup does not hold them.
func PlanRestore(b *Backup, device []zk.User) Plan {
	var p Plan
	byUID := make(map[uint16]zk.User, len(device))
	for _, u := range device {
		byUID[u.UID] = u
	}
	for _, want := range b.Users {
		cur, ok := byUID[want.UID]
		if !ok {
			p.Missing = append(p.Missing, fmt.Sprintf("uid %d (user %s)", want.UID, want.UserID))
			continue
		}
		if cur.UserID != want.UserID {
			p.Mismatch = append(p.Mismatch, fmt.Sprintf("uid %d now holds user %s, backup says %s — skipped", want.UID, cur.UserID, want.UserID))
			continue
		}
		if cur.Name == want.Name && cur.Card == want.Card && cur.GroupID == want.GroupID && cur.Privilege == want.Privilege {
			p.Unchanged++
			continue
		}
		target := cur // keeps raw (and therefore the password on the device)
		target.Name = want.Name
		target.Card = want.Card
		if want.GroupID != "" { // a backup without group info must not wipe it
			target.GroupID = want.GroupID
		}
		target.Privilege = want.Privilege
		p.Changes = append(p.Changes, Change{Current: cur, Target: target})
	}
	return p
}

func diffText(c Change) string {
	var parts []string
	if c.Current.Name != c.Target.Name {
		parts = append(parts, fmt.Sprintf("name %q → %q", c.Current.Name, c.Target.Name))
	}
	if c.Current.Card != c.Target.Card {
		parts = append(parts, fmt.Sprintf("card %d → %d", c.Current.Card, c.Target.Card))
	}
	if c.Current.GroupID != c.Target.GroupID {
		parts = append(parts, fmt.Sprintf("group %s → %s", c.Current.GroupID, c.Target.GroupID))
	}
	if c.Current.Privilege != c.Target.Privilege {
		parts = append(parts, fmt.Sprintf("privilege %d → %d", c.Current.Privilege, c.Target.Privilege))
	}
	return strings.Join(parts, ", ")
}
