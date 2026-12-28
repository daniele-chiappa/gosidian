package webauth

import (
	"cmp"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// The accounts of a directory's people. An account stands for an entry of
// the directory, not for the name typed at the sign-in: a name changes, has
// more spellings than one, and is given again to someone else.

// LDAPAuthenticator verifies a username/password against an external directory.
// internal/ldap implements it; a nil value passed to Authenticate means LDAP is
// disabled.
type LDAPAuthenticator interface {
	// Authenticate gives, with the right password, what tells the entry of
	// username from any other: "<attribute>:<value>", the steadiest first.
	Authenticate(username, password string) (entry []string, err error)
	// Decoy spends, for username, the directory's part of a login without
	// its password and without binding to its entry: the round a login of
	// a local account pays too, so that the time does not tell a local
	// account from a directory's name (IMP-250). It reports nothing.
	Decoy(username string)
}

// directoryName is the name that finds an LDAP account's entry.
func (u *User) directoryName() string { return cmp.Or(u.LDAPName, u.Username) }

// nameKey is a username as a directory compares it: whatever its case, its
// spaces and the form of its characters.
func nameKey(name string) string {
	return strings.ToLower(norm.NFKC.String(strings.Join(strings.Fields(name), " ")))
}

// findLDAPAccount returns a copy of the account of the directory's entry that
// username found. It is the one that stands for the entry, whatever its
// name; else the one with the name, if it stands for no entry yet: the one
// that has it as it is written, or else in another case, a disabled one
// first. nil with no error is an entry without an account: reclaim says that
// its name is of a disabled account of another entry, to be renamed.
//
// A name that is a local account's, written otherwise, or the enabled
// account's of another entry, is refused.
func (s *Store) findLDAPAccount(username string, entry []string) (found *User, reclaim bool, err error) {
	key := nameKey(username)
	better := func(u, than *User) bool { return than == nil || than.Enabled() && !u.Enabled() }
	var local bool
	var other, exact, same *User // by the name: of another entry, of none yet
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.file.Users {
		u := s.file.Users[i]
		switch {
		case u.AuthSource != "ldap":
			local = local || nameKey(u.Username) == key
		case u.LDAPEntry != "" && slices.Contains(entry, u.LDAPEntry):
			if better(&u, found) {
				found = &u
			}
		case u.LDAPEntry != "":
			if nameKey(u.Username) == key && (other == nil || u.Enabled()) {
				other = &u
			}
		case u.directoryName() == username:
			exact = &u
		case nameKey(u.directoryName()) == key:
			if better(&u, same) {
				same = &u
			}
		}
	}
	switch byName := cmp.Or(exact, same); {
	case found != nil:
		if byName != nil && byName.Enabled() {
			log.Printf("webauth: a sign-in as %q goes to the account %q, tied to its entry of the directory: %q is left over", username, found.Username, byName.Username)
		}
		return found, false, nil
	case local && exact == nil:
		return nil, false, ErrInvalidCredentials
	case other != nil && (other.Enabled() || byName != nil):
		// An account of the same name without an entry was the other's too.
		return nil, false, ErrOtherEntry
	default:
		return byName, other != nil && byName == nil, nil
	}
}

// ldapAccount is findLDAPAccount for a sign-in: an entry without an account
// gets one, a guest, and a disabled account is refused.
func (s *Store) ldapAccount(username string, entry []string) (*User, error) {
	u, reclaim, err := s.findLDAPAccount(username, entry)
	if err == nil && u == nil {
		if u, err = s.addLDAPUser(username, entry, reclaim); err != nil {
			// A sign-in or an account made at the same time has the name.
			if u, _, err = s.findLDAPAccount(username, entry); err == nil && u == nil {
				err = ErrOtherEntry
			}
		}
	}
	switch {
	case err != nil:
		return nil, err
	case !u.Enabled():
		return nil, ErrAccountDisabled
	}
	return u, nil
}

// recordEntry writes on the LDAP account u, after a sign-in that is good in
// full, the entry it stands for and the name that found it. Two enabled
// accounts of one name, as before v2.197.0 a name in another case made
// them, are left without: the entry would go to the one that signs in
// first, and close the other. A failure is logged and no more: the sign-in
// is good.
func (s *Store) recordEntry(u *User, username string, entry []string) {
	name := username
	if nameKey(name) == nameKey(u.Username) {
		name = ""
	}
	if len(entry) == 0 || u.LDAPEntry == entry[0] && u.LDAPName == name {
		return
	}
	err := s.updateUser(u.ID, func(cur *User) (bool, error) {
		if cur.LDAPEntry != u.LDAPEntry {
			return false, nil // changed meanwhile: the next sign-in looks again
		}
		if cur.LDAPEntry == "" {
			for i := range s.file.Users {
				o := &s.file.Users[i]
				if o.ID != cur.ID && o.AuthSource == "ldap" && o.Enabled() && o.LDAPEntry == "" && nameKey(o.directoryName()) == nameKey(username) {
					log.Printf("webauth: %q and %q are two accounts of one name of the directory: disable the one left over, and the other is tied to its entry", cur.Username, o.Username)
					return false, nil
				}
			}
		}
		cur.LDAPEntry, cur.LDAPName = entry[0], name
		return true, nil
	})
	if err != nil {
		log.Printf("webauth: the directory's entry of %q is not saved: %v", u.Username, err)
	}
}

// ConfirmLDAP checks again the password of the signed-in LDAP account id:
// the directory's, for the entry the account stands for and no other that
// has its name now.
func (s *Store) ConfirmLDAP(id, password string, ldap LDAPAuthenticator) error {
	u, ok := s.UserByID(id)
	if !ok || u.AuthSource != "ldap" || ldap == nil {
		return ErrInvalidCredentials
	}
	entry, err := ldap.Authenticate(u.directoryName(), password)
	if err != nil || u.LDAPEntry != "" && !slices.Contains(entry, u.LDAPEntry) {
		return ErrInvalidCredentials
	}
	return nil
}

// ForgetLDAPEntries unties the LDAP account id from its entry, or every one
// when id is "", and returns how many were tied: the next sign-in with its
// name ties it again. For a directory made again, whose entries are the same
// people under new identifiers.
func (s *Store) ForgetLDAPEntries(id string) (int, error) {
	unlock, err := s.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	n := 0
	for i := range s.file.Users {
		if u := &s.file.Users[i]; u.LDAPEntry != "" && (id == "" || u.ID == id) {
			u.LDAPEntry = ""
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}

// AddLDAPUser provisions a guest account for an LDAP-authenticated user, with no
// local password. Fails if the username already exists.
func (s *Store) AddLDAPUser(username string) (*User, error) {
	return s.addLDAPUser(username, nil, false)
}

// addLDAPUser is AddLDAPUser for an entry of the directory; with reclaim, a
// disabled account that has the username is renamed (AddUserReclaiming).
func (s *Store) addLDAPUser(username string, entry []string, reclaim bool) (*User, error) {
	if username == "" {
		return nil, errors.New("username required")
	}
	now := time.Now().UTC()
	u := User{
		ID:         deriveUserID(username, now),
		Username:   username,
		Role:       RoleGuest,
		AuthSource: "ldap",
		Restricted: true, // new accounts start with their grants only (IMP-101 phase 3)
		CreatedAt:  now,
	}
	if len(entry) > 0 {
		u.LDAPEntry = entry[0]
	}
	created, archived, err := s.addUser(u, reclaim)
	if archived != nil {
		log.Printf("webauth: %q is the name of another entry of the directory now: its disabled account is renamed %q, and a new guest account has the name", username, archived.Username)
	}
	return created, err
}
