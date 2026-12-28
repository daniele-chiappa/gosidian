package webauth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gosidian/gosidian/internal/statefile"
)

// directory is a fake one: its people by name, which it takes in any case.
type directory map[string]person

type person struct {
	password string
	entry    []string
}

func (d directory) Authenticate(username, password string) ([]string, error) {
	if p, ok := d[strings.ToLower(strings.TrimSpace(username))]; ok && p.password == password {
		return p.entry, nil
	}
	return nil, errors.New("ldap: invalid credentials")
}

func (directory) Decoy(string) {}

// legacyLDAP adds an LDAP account as v2.197.0 left it: tied to no entry.
func legacyLDAP(t *testing.T, s *Store, username string) *User {
	t.Helper()
	u, err := s.AddLDAPUser(username)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// signIn signs in and wants the account id, or err.
func signIn(t *testing.T, s *Store, d directory, username, password, id string, want error) *User {
	t.Helper()
	got, err := s.Authenticate(username, password, "", d)
	if !errors.Is(err, want) || (err == nil && id != "" && got.User.ID != id) {
		t.Errorf("sign-in as %q: %+v, %v; want the account %q, error %v", username, got.User, err, id, want)
	}
	return got.User
}

func accountOf(t *testing.T, s *Store, id string) *User {
	t.Helper()
	u, ok := s.UserByID(id)
	if !ok {
		t.Fatalf("no account %s", id)
	}
	return u
}

// An entry renamed in the directory is the same person: the same account,
// under the name it had, also for the password asked again, and disabled
// when that is.
func TestLDAPEntry_RenamedKeepsTheAccount(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	d := directory{"alice": {"alicepass", []string{"entryUUID:1", "dn:uid=alice"}}}
	alice := signIn(t, s, d, "alice", "alicepass", "", nil)
	d["alicia"] = person{"alicepass", []string{"entryUUID:1", "dn:uid=alicia"}}
	delete(d, "alice")

	signIn(t, s, d, "alicia", "alicepass", alice.ID, nil)
	if u := accountOf(t, s, alice.ID); u.Username != "alice" || u.LDAPName != "alicia" || u.LDAPEntry != "entryUUID:1" {
		t.Errorf("the account = %+v", u)
	}
	if err := s.ConfirmLDAP(alice.ID, "alicepass", d); err != nil {
		t.Errorf("the password asked again: %v", err)
	}
	if err := s.ConfirmLDAP(alice.ID, "wrong", d); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("a wrong password asked again: %v", err)
	}
	if n := len(s.ListUsers()); n != 2 {
		t.Errorf("%d accounts, want 2", n)
	}
	if err := s.DisableUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	signIn(t, s, d, "alicia", "alicepass", "", ErrAccountDisabled)
}

// A name given again to another person does not open the account of the
// one who had it, nor confirm a password for it. While that account is
// enabled the newcomer is refused; once it is disabled they get one of their
// own, a guest without grants, and the old one is renamed and kept.
func TestLDAPEntry_NameGivenToAnotherPerson(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	d := directory{"alice": {"alicepass", []string{"entryUUID:1", "dn:uid=alice"}}}
	old := signIn(t, s, d, "alice", "alicepass", "", nil)
	if err := s.SetRole(old.ID, RoleMember); err != nil {
		t.Fatal(err)
	}
	// The same DN too: only the identifier tells the two apart.
	d["alice"] = person{"newpass", []string{"entryUUID:2", "dn:uid=alice"}}
	for _, name := range []string{"alice", "Alice"} {
		signIn(t, s, d, name, "newpass", "", ErrOtherEntry)
	}
	if err := s.ConfirmLDAP(old.ID, "newpass", d); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("the newcomer's password confirms for the old account: %v", err)
	}
	if err := s.DisableUser(old.ID); err != nil {
		t.Fatal(err)
	}
	created := signIn(t, s, d, "alice", "newpass", "", nil)
	if created == nil || created.ID == old.ID || created.Username != "alice" || created.Role != RoleGuest || !created.Restricted {
		t.Fatalf("the newcomer's account = %+v", created)
	}
	if u := accountOf(t, s, old.ID); u.Enabled() || !strings.HasPrefix(u.Username, "alice~disabled-") {
		t.Errorf("the old account = %+v", u)
	}
	signIn(t, s, d, "Alice", "newpass", created.ID, nil)
	d["alicia"] = person{"alicepass", []string{"entryUUID:1", "dn:uid=alicia"}}
	signIn(t, s, d, "alicia", "alicepass", "", ErrAccountDisabled)
}

// An account of before is found by its name and tied to its entry at the
// first sign-in that is good in full: not by a wrong second factor, nor
// while it is disabled.
func TestLDAPEntry_RecordedAtTheNextSignIn(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	s.SetTOTPMode(TOTPOptional)
	alice := legacyLDAP(t, s, "alice")
	secret, _, err := s.GenerateTOTPSecret("alice", "test")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := s.EnrollTOTP(alice.ID, secret)
	if err != nil {
		t.Fatal(err)
	}
	d := directory{"alice": {"alicepass", []string{"entryUUID:1", "dn:uid=alice"}}}
	signIn(t, s, d, "alice", "alicepass", "", ErrInvalidSecondFactor)
	if u := accountOf(t, s, alice.ID); u.LDAPEntry != "" {
		t.Errorf("tied to %q without its second factor", u.LDAPEntry)
	}
	if res, err := s.Authenticate("Alice", "alicepass", codes[0], d); err != nil || res.User.ID != alice.ID {
		t.Fatalf("sign-in: %+v, %v", res.User, err)
	}
	if u := accountOf(t, s, alice.ID); u.LDAPEntry != "entryUUID:1" || u.LDAPName != "" {
		t.Errorf("after the sign-in: entry %q, name %q", u.LDAPEntry, u.LDAPName)
	}
	// The second factor stays, under a new name of the entry too.
	d["alicia"] = d["alice"]
	signIn(t, s, d, "alicia", "alicepass", "", ErrInvalidSecondFactor)

	bob := legacyLDAP(t, s, "bob")
	if err := s.DisableUser(bob.ID); err != nil {
		t.Fatal(err)
	}
	d["bob"] = person{"bobpass", []string{"entryUUID:3", "dn:uid=bob"}}
	signIn(t, s, d, "BOB", "bobpass", "", ErrAccountDisabled)
	if u := accountOf(t, s, bob.ID); u.LDAPEntry != "" {
		t.Errorf("a disabled account tied to %q", u.LDAPEntry)
	}
}

// Two accounts of before whose names differ by case alone go on as they
// were, each by its spelling, until one is disabled: then the other is tied
// to the entry, and has every spelling.
func TestLDAPEntry_TwoAccountsOfOneName(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	lower, upper := legacyLDAP(t, s, "alice"), legacyLDAP(t, s, "Alice")
	d := directory{"alice": {"alicepass", []string{"entryUUID:1", "dn:uid=alice"}}}
	signIn(t, s, d, "Alice", "alicepass", upper.ID, nil)
	signIn(t, s, d, "alice", "alicepass", lower.ID, nil)
	if a, b := accountOf(t, s, lower.ID), accountOf(t, s, upper.ID); a.LDAPEntry != "" || b.LDAPEntry != "" {
		t.Errorf("tied to an entry: %q, %q", a.LDAPEntry, b.LDAPEntry)
	}
	if err := s.DisableUser(upper.ID); err != nil {
		t.Fatal(err)
	}
	signIn(t, s, d, "Alice", "alicepass", "", ErrAccountDisabled)
	for _, name := range []string{"alice", "Alice", "ALICE"} {
		signIn(t, s, d, name, "alicepass", lower.ID, nil)
	}
	// The name given again opens neither.
	d["alice"] = person{"newpass", []string{"entryUUID:2", "dn:uid=alice"}}
	signIn(t, s, d, "alice", "newpass", "", ErrOtherEntry)
	signIn(t, s, d, "Alice", "newpass", "", ErrOtherEntry)
}

// A directory without an attribute that stays gives the DN: it tells a
// name given again under another DN, and not an entry moved from one. When
// the directory begins to give the attribute the account takes it; when it
// gives it no more, the DN is not enough.
func TestLDAPEntry_TheDNWithoutAnAttribute(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	d := directory{"alice": {"alicepass", []string{"dn:cn=alice hill"}}}
	alice := signIn(t, s, d, "alice", "alicepass", "", nil)
	signIn(t, s, d, "alice", "alicepass", alice.ID, nil)
	d["alice"] = person{"newpass", []string{"dn:cn=alice wood"}}
	signIn(t, s, d, "alice", "newpass", "", ErrOtherEntry)

	d["alice"] = person{"alicepass", []string{"entryUUID:1", "dn:cn=alice hill"}}
	signIn(t, s, d, "alice", "alicepass", alice.ID, nil)
	if u := accountOf(t, s, alice.ID); u.LDAPEntry != "entryUUID:1" {
		t.Errorf("tied to %q, want the attribute", u.LDAPEntry)
	}
	d["alice"] = person{"alicepass", []string{"dn:cn=alice hill"}}
	signIn(t, s, d, "alice", "alicepass", "", ErrOtherEntry)
}

// A local account keeps its name from the directory, and takes no entry;
// an entry that has an account keeps it, even renamed to a local name.
func TestLDAPEntry_ALocalAccountOfTheName(t *testing.T) {
	s := newStore(t)
	owner := setupOwner(t, s, "owner", "ownerpass1")
	d := directory{
		"alice": {"alicepass", []string{"entryUUID:1", "dn:uid=alice"}},
		"owner": {"dirpass1", []string{"entryUUID:9", "dn:uid=owner"}},
	}
	alice := signIn(t, s, d, "alice", "alicepass", "", nil)
	signIn(t, s, d, "owner", "ownerpass1", owner, nil)
	signIn(t, s, d, "owner", "dirpass1", "", ErrInvalidCredentials)
	signIn(t, s, d, "Owner", "dirpass1", "", ErrInvalidCredentials)
	if u := accountOf(t, s, owner); u.LDAPEntry != "" || u.LDAPName != "" {
		t.Errorf("the local account = %+v", u)
	}
	d["owner"] = d["alice"]
	signIn(t, s, d, "owner", "alicepass", "", ErrInvalidCredentials)
	signIn(t, s, d, "Owner", "alicepass", alice.ID, nil)

	// An LDAP account made beside a local one of the name, when that was
	// possible, still signs in by its own spelling, and by that alone.
	if _, err := s.AddUser("Bob", "bobslocal1", RoleMember); err != nil {
		t.Fatal(err)
	}
	bob := legacyLDAP(t, s, "bob")
	d["bob"] = person{"bobpass", []string{"entryUUID:5"}}
	signIn(t, s, d, "BOB", "bobpass", "", ErrInvalidCredentials)
	signIn(t, s, d, "bob", "bobpass", bob.ID, nil)
}

// A directory made again has the same people under new identifiers: once
// untied, each account is tied again at the next sign-in, to the entry of
// the name it last signed in with.
func TestForgetLDAPEntries(t *testing.T) {
	s := newStore(t)
	setupOwner(t, s, "owner", "ownerpass1")
	d := directory{"alice": {"alicepass", []string{"entryUUID:1"}}, "bob": {"bobpass", []string{"entryUUID:2"}}}
	alice, bob := signIn(t, s, d, "alice", "alicepass", "", nil), signIn(t, s, d, "bob", "bobpass", "", nil)
	d["alicia"] = d["alice"]
	signIn(t, s, d, "alicia", "alicepass", alice.ID, nil)

	d = directory{"alicia": {"alicepass", []string{"entryUUID:11"}}, "bob": {"bobpass", []string{"entryUUID:12"}},
		"alice": {"newpass", []string{"entryUUID:13"}}}
	signIn(t, s, d, "bob", "bobpass", "", ErrOtherEntry)
	if n, err := s.ForgetLDAPEntries(bob.ID); n != 1 || err != nil {
		t.Errorf("one: %d, %v", n, err)
	}
	signIn(t, s, d, "bob", "bobpass", bob.ID, nil)
	if n, err := s.ForgetLDAPEntries(""); n != 2 || err != nil {
		t.Errorf("all: %d, %v", n, err)
	}
	// alice is someone else's name by now, and does not open the account.
	signIn(t, s, d, "alice", "newpass", "", ErrOtherEntry)
	signIn(t, s, d, "alicia", "alicepass", alice.ID, nil)
	signIn(t, s, d, "bob", "bobpass", bob.ID, nil)
}

// A sign-in is good even when what it records cannot be saved.
func TestLDAPEntry_ASaveThatFails(t *testing.T) {
	s := newStore(t)
	alice := legacyLDAP(t, s, "alice")
	writeAccounts = func(string, []byte, os.FileMode) (statefile.Stamp, error) {
		return statefile.Stamp{}, errors.New("read-only file system")
	}
	t.Cleanup(func() { writeAccounts = statefile.Write })
	d := directory{"alice": {"alicepass", []string{"entryUUID:1"}}}
	signIn(t, s, d, "alice", "alicepass", alice.ID, nil)
}

// First sign-ins at the same moment, with a name in several cases, make one
// account.
func TestLDAPEntry_FirstSignInsAtOnce(t *testing.T) {
	s := newStore(t)
	d := directory{"alice": {"alicepass", []string{"entryUUID:1"}}}
	var wg sync.WaitGroup
	for _, name := range []string{"alice", "Alice", "ALICE", "aLice", "alicE", "alice "} {
		wg.Go(func() {
			if _, err := s.Authenticate(name, "alicepass", "", d); err != nil {
				t.Errorf("%q: %v", name, err)
			}
		})
	}
	wg.Wait()
	if users := s.ListUsers(); len(users) != 1 {
		t.Errorf("%d accounts, want 1: %+v", len(users), users)
	}
}

// The accounts file of v2.197.0 is taken as it is, and what this version
// writes adds to it two fields and nothing else, which v2.197.0 leaves out.
func TestLDAPEntry_TheAccountsFileOfBefore(t *testing.T) {
	const before = `{
  "version": 2,
  "users": [
    {
      "id": "aaaaaaaaaaaaaaaa",
      "username": "alice",
      "hash": "",
      "auth_source": "ldap",
      "role": "member",
      "restricted": true,
      "created_at": "2026-01-02T03:04:05Z"
    }
  ]
}`
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := directory{"alicia": {"alicepass", []string{"entryUUID:1"}}, "alice": {"alicepass", []string{"entryUUID:1"}}}
	signIn(t, s, d, "alice", "alicepass", "aaaaaaaaaaaaaaaa", nil)
	signIn(t, s, d, "alicia", "alicepass", "aaaaaaaaaaaaaaaa", nil)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if !strings.Contains(l, `"ldap_entry": "entryUUID:1"`) && !strings.Contains(l, `"ldap_name": "alicia"`) {
			lines = append(lines, l)
		}
	}
	if !slices.Equal(lines, strings.Split(before, "\n")) {
		t.Errorf("the file, without the two fields:\n%s", strings.Join(lines, "\n"))
	}
	if !json.Valid(data) || strings.Count(string(data), "\n") != strings.Count(before, "\n")+2 {
		t.Errorf("the file:\n%s", data)
	}
}
