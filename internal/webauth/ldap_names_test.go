package webauth

import (
	"errors"
	"strings"
	"testing"
)

// foldLDAP is a directory as they are: it takes a name whatever its case,
// and leaves out the spaces around it.
type foldLDAP struct{ fakeLDAP }

func (f *foldLDAP) Authenticate(username, password string) ([]string, error) {
	return f.fakeLDAP.Authenticate(strings.ToLower(strings.TrimSpace(username)), password)
}

// The directory finds one entry for a name written in many ways: a login
// is the account that entry has, not one more for each way, which a
// disabled account, or one with a second factor, would come back as.
func TestLDAP_OneAccountWhateverTheCase(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "Owner", "ownerpass1")
	ld := &foldLDAP{fakeLDAP{ok: map[string]string{"alice": "ldappass1", "owner": "ldappass1"}}}
	first, err := s.Authenticate("alice", "ldappass1", "", ld)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alice", "ALICE", " alice"} {
		got, err := s.Authenticate(name, "ldappass1", "", ld)
		if err != nil || got.User.ID != first.User.ID {
			t.Errorf("%q: %+v, %v, want the account of alice", name, got.User, err)
		}
		if _, err := s.Authenticate(name, "wrong", "", ld); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%q, wrong password: %v", name, err)
		}
	}
	if err := s.DisableUser(first.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate("Alice", "ldappass1", "", ld); !errors.Is(err, ErrAccountDisabled) {
		t.Errorf("a disabled account, its name in another case: %v, want ErrAccountDisabled", err)
	}
	// A local account keeps its name from the directory, in any case.
	if got, err := s.Authenticate("owner", "ldappass1", "", ld); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("the name of a local account in another case: %+v, %v", got.User, err)
	}
	if n := len(s.ListUsers()); n != 2 {
		t.Errorf("%d accounts, want 2", n)
	}
}
