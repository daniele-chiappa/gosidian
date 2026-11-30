package webauth

import (
	"os"
	"path/filepath"
	"testing"
)

// An account disabled by another process (the CLI) is not enabled again by
// the server's next change, even when the file the CLI wrote has the time
// of the one the server read: it is another file, and the mutator reads it
// first (statefile.Check, BUG-111).
func TestDisabledElsewhereInTheSameTick(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	s1, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	setupOwner(t, s1, "admin", "ownerpass1")
	alice, err := s1.AddUser("alice", "alicepass1", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s1.AddUser("bob", "bobpass123", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.DisableUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	// A change that saves: new accounts start restricted.
	if err := s1.SetRestricted(bob.ID, false); err != nil {
		t.Fatal(err)
	}
	s3, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := s3.UserByID(alice.ID); !ok || u.Enabled() {
		t.Errorf("alice, disabled elsewhere, is enabled again on disk: %+v", u)
	}
	if u, ok := s3.UserByID(bob.ID); !ok || u.Restricted {
		t.Errorf("the server's own change is lost: %+v", u)
	}
}
