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
