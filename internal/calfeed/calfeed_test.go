package calfeed

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calendar-feeds.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f, secret, err := s.Create("team/turni.md", "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 43 || len(f.ID) != 12 || f.Hash == "" {
		t.Fatalf("%+v %q", f, secret)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), secret) {
		t.Fatal("the secret is in the file")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	if got, ok := s.Lookup(secret); !ok || got.ID != f.ID {
		t.Errorf("lookup %+v %v", got, ok)
	}
	for _, bad := range []string{"", secret[:42], secret + "x", strings.Repeat("A", 43), "../" + secret[3:]} {
		if _, ok := s.Lookup(bad); ok {
			t.Errorf("%q found", bad)
		}
	}
	// A new link of the same account replaces its link; another's stays.
	f2, secret2, _ := s.Create("team/turni.md", "u1")
	g, _, _ := s.Create("team/turni.md", "u2")
	if _, ok := s.Lookup(secret); ok {
		t.Error("the old secret still works")
	}
	if got, ok := s.Of("team/turni.md", "u1"); !ok || got.ID != f2.ID || len(s.All()) != 2 || !s.Has("team/turni.md") {
		t.Errorf("of %+v, all %d", got, len(s.All()))
	}
	// Read again from the file.
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Lookup(secret2); !ok || got.UserID != "u1" {
		t.Errorf("reopened %+v %v", got, ok)
	}
	// A rename of the folder, then of the note; then a delete.
	if err := s.Renamed("team/", "staff/"); err != nil {
		t.Fatal(err)
	}
	if err := s.Renamed("staff/turni.md", "staff/shifts.md"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(g.ID); got.Path != "staff/shifts.md" {
		t.Errorf("renamed %+v", got)
	}
	if _, ok, _ := s.Revoke(g.ID); !ok {
		t.Error("revoke")
	}
	if _, ok, _ := s.Revoke(g.ID); ok {
		t.Error("revoked twice")
	}
	if err := s.Deleted("staff/"); err != nil {
		t.Fatal(err)
	}
	if len(s.All()) != 0 || s.Has("staff/shifts.md") {
		t.Errorf("left %+v", s.All())
	}
	var none *Store
	if none.Has("x") {
		t.Error("a nil store has links")
	}
}
