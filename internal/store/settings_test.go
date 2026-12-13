package store

import (
	"path/filepath"
	"testing"
)

func TestSettingRoundTrip(t *testing.T) {
	p, err := OpenProfiles(filepath.Join(t.TempDir(), "profiles.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer p.Close()

	if _, ok, err := p.Setting("language"); err != nil || ok {
		t.Fatalf("missing key: got ok=%v err=%v, want ok=false", ok, err)
	}
	if err := p.SetSetting("language", "fa"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, ok, err := p.Setting("language")
	if err != nil || !ok || got != "fa" {
		t.Fatalf("read back: got %q ok=%v err=%v", got, ok, err)
	}
	// A second write must replace, not duplicate.
	if err := p.SetSetting("language", "en"); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if got, _, _ := p.Setting("language"); got != "en" {
		t.Fatalf("overwrite read back: got %q", got)
	}
}
