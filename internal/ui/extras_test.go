package ui

import (
	"testing"
	"time"

	"zk-attendance-admin-recovery/internal/zk"
)

func TestPresentRowsAttachesUsers(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local)
	users := []zk.User{{UID: 7, UserID: "4057", Name: "Sara"}}

	att := []zk.Attendance{
		{UID: 7, UserID: "4057", Time: now.Add(-time.Hour)},
		{UID: 7, UserID: "4057", Time: now.Add(-2 * time.Hour)},
	}
	rows := presentRows(att, users, false, now)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].User.Name != "Sara" || rows[0].User.UserID != "4057" || rows[0].Count != 2 {
		t.Errorf("row = %+v, want Sara/4057 with 2 punches", rows[0])
	}

	// Legacy 8-byte records put the UID in the user ID field.
	legacy := []zk.Attendance{{UID: 7, UserID: "7", Time: now}}
	rows = presentRows(legacy, users, false, now)
	if len(rows) != 1 || rows[0].User.Name != "Sara" {
		t.Errorf("legacy row = %+v, want it matched to Sara by UID", rows)
	}

	// Today-only counting ignores older punches but keeps the last punch.
	mixed := []zk.Attendance{
		{UID: 7, UserID: "4057", Time: now.AddDate(0, 0, -1)},
		{UID: 7, UserID: "4057", Time: now.Add(-time.Minute)},
	}
	rows = presentRows(mixed, users, true, now)
	if len(rows) != 1 || rows[0].Count != 1 {
		t.Errorf("today-only rows = %+v, want 1 row with 1 punch", rows)
	}
}

func TestSplitAttendanceIncludesTheChosenDay(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.Local)
	rows := []zk.Attendance{
		{UserID: "1", Time: day.Add(-time.Hour)},     // day before
		{UserID: "1", Time: day.Add(time.Hour)},      // chosen day, morning
		{UserID: "1", Time: day.Add(23 * time.Hour)}, // chosen day, last hour
		{UserID: "1", Time: day.Add(24 * time.Hour)}, // midnight after
		{UserID: "1", Time: day.Add(30 * time.Hour)}, // two days later
	}
	before, after := splitAttendance(rows, day)
	if len(before) != 3 {
		t.Fatalf("before = %d rows, want 3 (everything up to and including %s)", len(before), day.Format("2006-01-02"))
	}
	if len(after) != 2 {
		t.Fatalf("after = %d rows, want 2", len(after))
	}
}
