package webauth

import (
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// Every refused login costs one bcrypt comparison, whether the name has an
// account or not, so the time of the answer does not tell; a disabled
// account is said only after the right password (IMP-250).
func TestLogin_OneComparisonWhateverTheName(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	bob, err := s.AddUser("bob", "bobpass123", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DisableUser(bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLDAPUser("carol"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	compareHash = func(hash, password []byte) error {
		calls++
		return bcrypt.CompareHashAndPassword(hash, password)
	}
	t.Cleanup(func() { compareHash = bcrypt.CompareHashAndPassword })

	for _, c := range []struct {
		name, user, password string
		want                 error
	}{
		{"a name with no account", "nobody", "whatever1", ErrInvalidCredentials},
		{"a wrong password", "owner", "wrongpass1", ErrInvalidCredentials},
		{"a disabled account, a wrong password", "bob", "wrongpass1", ErrInvalidCredentials},
		{"a disabled account, its password", "bob", "bobpass123", ErrAccountDisabled},
		{"an LDAP account with LDAP off", "carol", "whatever1", ErrInvalidCredentials},
	} {
		calls = 0
		_, err := s.Authenticate(c.user, c.password, "", nil)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if calls != 1 {
			t.Errorf("%s: %d bcrypt comparisons, want 1", c.name, calls)
		}
	}
	// The disabled account through LDAP: the directory first.
	ld := &fakeLDAP{ok: map[string]string{"dave": "ldappass1"}}
	dave, err := s.Authenticate("dave", "ldappass1", "", ld)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DisableUser(dave.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate("dave", "wrongpass1", "", ld); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("disabled LDAP account, wrong password: %v, want ErrInvalidCredentials", err)
	}
	if _, err := s.Authenticate("dave", "ldappass1", "", ld); !errors.Is(err, ErrAccountDisabled) {
		t.Errorf("disabled LDAP account, its password: %v, want ErrAccountDisabled", err)
	}
}

// countingLDAP counts the directory's rounds, a login's and a decoy's.
type countingLDAP struct {
	fakeLDAP
	rounds int
}

func (c *countingLDAP) Authenticate(username, password string) ([]string, error) {
	c.rounds++
	return c.fakeLDAP.Authenticate(username, password)
}

func (c *countingLDAP) Decoy(string) { c.rounds++ }

// With LDAP on, every login costs one bcrypt comparison and one round in
// the directory, whatever the name (IMP-250): a local account cost a
// bcrypt and no directory, a name for the directory the directory and no
// bcrypt, so the time told the local accounts from the other names.
func TestLogin_WithLDAPOneComparisonAndOneRoundWhateverTheName(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	bob, err := s.AddUser("bob", "bobpass123", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DisableUser(bob.ID); err != nil {
		t.Fatal(err)
	}
	ld := &countingLDAP{fakeLDAP: fakeLDAP{ok: map[string]string{"alice": "ldappass1", "carol": "ldappass1"}}}
	carol, err := s.Authenticate("carol", "ldappass1", "", ld)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DisableUser(carol.User.ID); err != nil {
		t.Fatal(err)
	}
	calls := 0
	compareHash = func(hash, password []byte) error {
		calls++
		return bcrypt.CompareHashAndPassword(hash, password)
	}
	t.Cleanup(func() { compareHash = bcrypt.CompareHashAndPassword })

	for _, c := range []struct {
		name, user, password string
		want                 error
	}{
		{"a local account, its password", "owner", "ownerpass1", nil},
		{"a local account, a wrong password", "owner", "wrongpass1", ErrInvalidCredentials},
		{"a disabled local account, a wrong password", "bob", "wrongpass1", ErrInvalidCredentials},
		{"a disabled local account, its password", "bob", "bobpass123", ErrAccountDisabled},
		{"a name nobody has", "nobody", "whatever1", ErrInvalidCredentials},
		{"a directory's name, the first time", "alice", "ldappass1", nil},
		{"a directory's account, its password", "alice", "ldappass1", nil},
		{"a directory's account, a wrong password", "alice", "wrongpass1", ErrInvalidCredentials},
		{"a disabled directory's account, its password", "carol", "ldappass1", ErrAccountDisabled},
	} {
		calls, ld.rounds = 0, 0
		_, err := s.Authenticate(c.user, c.password, "", ld)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if calls != 1 || ld.rounds != 1 {
			t.Errorf("%s: %d bcrypt comparisons and %d rounds in the directory, want 1 and 1", c.name, calls, ld.rounds)
		}
	}
}
