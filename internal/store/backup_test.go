package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zk-attendance-admin-recovery/internal/zk"
)

func TestWriteBackupRedactsPasswords(t *testing.T) {
	dir := t.TempDir()
	users := []zk.User{
		{UID: 1, UserID: "1001", Name: "Ali Rezaei", Privilege: 14, Password: "4321", Card: 778899, GroupID: "1"},
		{UID: 2, UserID: "1002", Name: "Sara", Privilege: 0, Password: "", GroupID: "1"},
	}
	path, err := WriteBackup(dir, "SN 12/34", "Ver 6.60", 72, users)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("wrote to %s, want %s", path, dir)
	}
	if !strings.HasPrefix(filepath.Base(path), "users-SN_12_34-") {
		t.Fatalf("file name %q does not start with the sanitised serial", filepath.Base(path))
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	if strings.Contains(body, "4321") {
		t.Fatal("backup contains a plaintext password")
	}
	for _, want := range []string{`"userId": "1001"`, `"privilege": 14`, `"recordSize": 72`, `"passwordSet": true`, `"passwordSet": false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("backup is missing %s", want)
		}
	}
}
