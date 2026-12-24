// Package webauth provides multi-user login for the gosidian web UI.
//
// Model (v1.4 onwards):
//   - 1..N accounts stored as a JSON list in auth.json, in the state dir, with
//     bcrypt password hashes, optional TOTP secrets, and a role (owner |
//     member). The first user ever provisioned becomes owner and is the
//     only account allowed to manage users and invite new members.
//   - Invites are single-use, time-limited tokens stored alongside users in
//     the same file; they are created by the owner, served once via the UI,
//     and consumed on signup.
//   - Browser sessions are bearer tokens issued at login by internal/auth
//     (SpaTokenStore); this package checks the credentials and holds the
//     accounts those tokens point to.
//   - With no account at all, the server creates the owner at the first
//     start, with a one-time password (ProvisionInitialOwner, IMP-044): the
//     web UI is never open without a sign-in, except for the read-only
//     guest of open mode (BUG-018).
//
// Legacy single-user auth.json files (pre-v1.4) are migrated in-place on
// Open(): the lone account becomes the owner, the invites list starts empty.
//
// The package exposes a Store (persisted accounts) and helpers to validate
// credentials. The HTTP wiring lives in internal/api/v1.
package webauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

// hashCost is the bcrypt cost of new password hashes. Verification reads the
// cost from the hash itself, so any cost verifies.
var hashCost = bcrypt.DefaultCost

// compareHash is bcrypt's comparison of a password, or of a recovery code
// minted before IMP-250, with its hash; a test counts its calls.
var compareHash = bcrypt.CompareHashAndPassword

// noAccountHash is what a login compares the password with when it has no
// hash to compare it with: no account by that name, or an LDAP account with
// LDAP off. It costs what an account's hash costs, so the answer takes as
// long as a wrong password's and does not tell which names exist.
var noAccountHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("no account has this password"), hashCost)
	return h
})

// noAccount spends a wrong password's time on password and answers like one.
func noAccount(password string) error {
	_ = compareHash(noAccountHash(), []byte(password))
	return ErrInvalidCredentials
}

// SetHashCostForTests makes new hashes use bcrypt's minimum cost; call it
// from TestMain. At the default cost the fixtures' accounts made the
// race-enabled suites take minutes (IMP-113). Such hashes still verify but
// are cheap to crack, so outside a test binary it does nothing.
func SetHashCostForTests() {
	if testing.Testing() {
		hashCost = bcrypt.MinCost
	}
}

// Role defines the levels of privilege. Owner is singular and manages users +
// sees all tokens. Member can create notes + their own tokens. Guest (v2.2) is
// read-only and limited to projects flagged public.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleMember Role = "member"
	// RoleGuest is the restricted, read-only role (v2.2). Guests may only read
	// notes in projects flagged public; they cannot write, manage anything, or
	// mint MCP tokens. The first login of an LDAP user auto-provisions a guest.
	RoleGuest Role = "guest"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	switch r {
	case RoleOwner, RoleMember, RoleGuest:
		return true
	}
	return false
}

// CanAdmin reports whether the role may manage users, tokens, invites, audit,
// and global settings. Owner only.
func (r Role) CanAdmin() bool { return r == RoleOwner }

// CanWrite reports whether the role may create/edit/delete notes and projects.
// Owner and member; guests are read-only.
func (r Role) CanWrite() bool { return r == RoleOwner || r == RoleMember }

// TOTP global modes (set via Store.SetTOTPMode from config) and per-user
// override values (User.TOTPPolicy). Effective enforcement is resolved by
// totpActive: a per-user override wins over the global mode.
const (
	TOTPOff      = "off"
	TOTPOptional = "optional"
	TOTPRequired = "required"

	TOTPInherit  = "" // follow the global mode
	TOTPEnabled  = "enabled"
	TOTPDisabled = "disabled"
)

// User is a single account in the accounts file.
type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Hash     string `json:"hash"`                  // bcrypt
	TOTPSec  string `json:"totp_secret,omitempty"` // base32; empty = not enrolled
	// TOTPPolicy is the per-user two-factor override: "" (inherit the global
	// mode), "enabled" (force TOTP on), or "disabled" (exempt this user).
	TOTPPolicy string `json:"totp_policy,omitempty"`
	// RecoveryCodes are the single-use fallbacks for a lost authenticator,
	// minted with the secret (see recovery.go). Hashed; empty when not
	// enrolled.
	RecoveryCodes []RecoveryCode `json:"recovery_codes,omitempty"`
	// AuthSource is "" / "local" for password accounts, or "ldap" for accounts
	// auto-provisioned on first LDAP login (no local password hash).
	AuthSource string `json:"auth_source,omitempty"`
	Role       Role   `json:"role"`
	// MustChangePassword marks a password the owner chose (an account
	// created or reset from Admin): until the account sets its own, every
	// route but the change itself is refused (IMP-063).
	MustChangePassword bool `json:"must_change_password,omitempty"`
	// Restricted makes the account ignore project visibility: it sees only
	// the projects it holds a grant on, directly or through a team (like a
	// Gitea "restricted user"). Set on every account created from v2.32 on;
	// accounts from before keep the field absent (false). IMP-101 phase 3.
	Restricted bool `json:"restricted,omitempty"`
	// NoCreateProjects withdraws the member capability of creating projects
	// (absent = may create). Guests never create, whatever the field says.
	NoCreateProjects bool       `json:"no_create_projects,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	DisabledAt       *time.Time `json:"disabled_at,omitempty"`
}

// Enabled reports whether the user is active (not disabled).
func (u *User) Enabled() bool { return u != nil && u.DisabledAt == nil }

// CanCreateProjects reports whether the account may create projects: a role
// that writes, without the capability withdrawn. The owner always may.
func (u *User) CanCreateProjects() bool {
	if u == nil {
		return false
	}
	if u.Role == RoleOwner {
		return true
	}
	return u.Role.CanWrite() && !u.NoCreateProjects
}

// Invite is a single-use owner-minted registration ticket.
type Invite struct {
	Token      string     `json:"token"`      // plaintext; shown once, stored for lookup
	CreatedBy  string     `json:"created_by"` // user id
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ConsumedBy string     `json:"consumed_by,omitempty"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
}

// Pending reports whether the invite is still available (not consumed, not
// expired, not revoked).
func (i *Invite) Pending() bool {
	return i != nil && i.ConsumedAt == nil && time.Now().Before(i.ExpiresAt)
}

// AccountsFile is the on-disk shape from v1.4. Version=2 to distinguish from
// the legacy v1 single-account shape, which has no `version` field.
type AccountsFile struct {
	Version int      `json:"version"`
	Users   []User   `json:"users"`
	Invites []Invite `json:"invites,omitempty"`
}

const accountsVersion = 2

// Store holds the on-disk accounts. All methods are safe for concurrent use.
type Store struct {
	path string

	mu       sync.RWMutex
	file     AccountsFile
	stamp    statefile.Stamp // the file loaded or written; zero when absent
	totpMode string          // global TOTP policy: off|optional|required (set at startup)
	// totpLast is the last time step whose code each account used
	// (UseTOTPCode). In memory: a code lives 90 seconds.
	totpLast map[string]int64
	now      func() time.Time // the TOTP checks' clock; nil is time.Now

	// onUserDisabled, if set, is called after a user is disabled so callers
	// can cascade side-effects (e.g. revoke MCP tokens owned by that user).
	// Called without holding Store.mu.
	onUserDisabled func(userID string)
	// onUserCreated, if set, is called after AddUser/AddLDAPUser persisted a
	// new account (never for Setup: the owner has no personal space), so
	// callers can provision what a new account starts with, e.g. its
	// personal project. replaced is the disabled account AddUserReclaiming
	// renamed to free the username, nil otherwise. Called without holding
	// Store.mu.
	onUserCreated func(u User, replaced *User)
}

// SetOnUserCreated installs the provisioning hook for new accounts. Safe to
// call at startup; not expected to change after that.
func (s *Store) SetOnUserCreated(fn func(u User, replaced *User)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onUserCreated = fn
}

// SetOnUserDisabled installs the cascade hook. Safe to call at startup; not
// expected to change after that.
func (s *Store) SetOnUserDisabled(fn func(userID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onUserDisabled = fn
}

// Open reads the accounts file. A missing file returns an empty Store
// (auth-disabled bootstrap). A legacy v1 single-account file is migrated to
// v2 in memory and persisted back on the next mutation.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, stamp, err := statefile.Read(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	if len(data) == 0 {
		return s, nil
	}
	file, err := parseAccountsFile(data)
	if err != nil {
		return nil, err
	}
	s.file = file
	s.stamp = stamp
	return s, nil
}

// reloadIfStale re-reads the accounts file when it is no longer the one
// loaded: another file, another time, or none (statefile.Check). Cheap: 1
// os.Stat, no I/O beyond that when the file is unchanged. Called from
// Enabled(), at the sign-in and at startup, so that an external `gosidian
// user setup` is visible to the server without a restart; every mutator
// reads the file first too (reloadLocked).
func (s *Store) reloadIfStale() {
	s.mu.RLock()
	stamp := s.stamp
	s.mu.RUnlock()
	if changed, gone := statefile.Check(s.path, stamp); !changed && !gone {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadLocked()
}

// reloadLocked is reloadIfStale for a caller holding s.mu for writing. Every
// mutator calls it first, so it changes the file as it is on disk, not the
// copy of the last sign-in: a `gosidian user` command run while the server
// was up (a password or a two-factor reset) was undone by the next change
// the server saved (BUG-111, S1-4).
func (s *Store) reloadLocked() {
	changed, gone := statefile.Check(s.path, s.stamp)
	if gone {
		if !s.stamp.IsZero() || len(s.file.Users) > 0 {
			s.file = AccountsFile{}
			s.stamp = statefile.Stamp{}
		}
		return
	}
	if !changed {
		return
	}
	data, stamp, err := statefile.Read(s.path)
	if err != nil {
		return
	}
	if len(data) == 0 {
		s.file = AccountsFile{}
		s.stamp = stamp
		return
	}
	file, perr := parseAccountsFile(data)
	if perr != nil {
		// Not read again until it changes: the accounts read before stay.
		s.stamp = stamp
		log.Printf("webauth: %s: %v; the accounts read before it stay, and the next change saved writes them over it", s.path, perr)
		return
	}
	s.file = file
	s.stamp = stamp
}

// parseAccountsFile handles both v2 (current) and legacy v1 shapes.
func parseAccountsFile(data []byte) (AccountsFile, error) {
	// Peek at the shape: v2 has "version"; v1 has "username" as a top-level
	// scalar. If "version" is present and >= 2 we trust the new shape.
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return AccountsFile{}, fmt.Errorf("parse auth file: %w", err)
	}
	if _, hasVersion := probe["version"]; hasVersion {
		var f AccountsFile
		if err := json.Unmarshal(data, &f); err != nil {
			return AccountsFile{}, fmt.Errorf("parse v2 auth file: %w", err)
		}
		return f, nil
	}
	// Legacy v1 single-user shape.
	var legacy struct {
		Username  string    `json:"username"`
		Hash      string    `json:"hash"`
		TOTPSec   string    `json:"totp_secret"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return AccountsFile{}, fmt.Errorf("parse legacy auth file: %w", err)
	}
	if legacy.Username == "" {
		// Empty object — treat as no users.
		return AccountsFile{Version: accountsVersion}, nil
	}
	u := User{
		ID:        deriveUserID(legacy.Username, legacy.UpdatedAt),
		Username:  legacy.Username,
		Hash:      legacy.Hash,
		TOTPSec:   legacy.TOTPSec,
		Role:      RoleOwner,
		CreatedAt: legacy.UpdatedAt,
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	return AccountsFile{
		Version: accountsVersion,
		Users:   []User{u},
	}, nil
}

// deriveUserID returns a stable opaque identifier: first 16 hex chars of
// sha256(username + unix nanos). Collision odds are negligible at
// team-ristretto scale.
func deriveUserID(username string, ts time.Time) string {
	seed := fmt.Sprintf("%s|%d", username, ts.UnixNano())
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])[:16]
}

// Enabled reports whether any user has been provisioned. When false, the
// REST API still requires a Bearer token on every data route — the v2 SPA
// has no implicit "open when no users" mode (that was the HTMX-era v1
// behaviour). With no users the web UI is unusable until `gosidian user
// setup` provisions an owner, unless GOSIDIAN_OPEN_MODE=readonly is set to
// admit anonymous read-only access to public projects. See BUG-018.
//
// Performs a lazy mtime check so an external `gosidian user setup` is
// visible without a restart. See reloadIfStale.
func (s *Store) Enabled() bool {
	s.reloadIfStale()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.file.Users) > 0
}

// Username returns the owner's username if any, otherwise an empty string:
// for the startup log and `gosidian user status`.
func (s *Store) Username() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u := s.firstOwnerLocked(); u != nil {
		return u.Username
	}
	return ""
}

// TOTPEnabled reports whether the owner's account has a TOTP secret: for the
// startup log and `gosidian user status`.
func (s *Store) TOTPEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.firstOwnerLocked()
	return u != nil && u.TOTPSec != ""
}

// firstOwnerLocked returns a pointer into s.file.Users; caller must hold
// s.mu (at least RLock).
func (s *Store) firstOwnerLocked() *User {
	for i := range s.file.Users {
		if s.file.Users[i].Role == RoleOwner && s.file.Users[i].Enabled() {
			return &s.file.Users[i]
		}
	}
	return nil
}

// FirstOwner returns a copy of the first enabled owner, or nil when no owner
// exists. Used by main.go at startup to migrate ownerless tokens.
func (s *Store) FirstOwner() *User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u := s.firstOwnerLocked(); u != nil {
		cp := *u
		return &cp
	}
	return nil
}

// ErrSetupWouldReplace is returned by Setup when accounts exist and none of
// them is the named owner: provisioning would have to wipe them (Replace).
var ErrSetupWouldReplace = errors.New("accounts already exist")

// Setup provisions the owner account for the CLI `gosidian user setup`. On an
// empty store it creates the owner. When the owner with this username exists
// it resets that account in place — new password, and a new TOTP secret only
// when withTOTP — keeping its id, so the MCP tokens and grants that reference
// it keep working, and leaving every other account alone. Otherwise it fails
// with ErrSetupWouldReplace (or a role error when the username is a
// non-owner): replacing existing accounts takes Replace. Returns the TOTP
// provisioning URI when withTOTP is true.
func (s *Store) Setup(username, password string, withTOTP bool, issuer string) (otpURI string, err error) {
	u, otpURI, err := newOwner(username, password, withTOTP, issuer)
	if err != nil {
		return "", err
	}
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	for i := range s.file.Users {
		cur := &s.file.Users[i]
		if cur.Username != username {
			continue
		}
		if cur.Role != RoleOwner {
			return "", fmt.Errorf("account %q exists with role %s, not owner", username, cur.Role)
		}
		cur.Hash = u.Hash
		cur.MustChangePassword = false // the owner chose it at the console
		cur.DisabledAt = nil           // a reset owner must be able to sign in
		if withTOTP {
			cur.TOTPSec = u.TOTPSec
			cur.RecoveryCodes = nil
		}
		return otpURI, s.saveOwnerLocked()
	}
	if len(s.file.Users) > 0 {
		return "", ErrSetupWouldReplace
	}
	s.file = AccountsFile{Version: accountsVersion, Users: []User{u}}
	return otpURI, s.saveOwnerLocked()
}

// saveOwnerLocked saves after the console set the owner's password: the
// password of the first start, if still on disk, is no longer the owner's.
func (s *Store) saveOwnerLocked() error {
	if err := s.saveLocked(); err != nil {
		return err
	}
	s.removeInitialPassword()
	return nil
}

// Replace wipes every account and invite and provisions username as the only
// owner, with a fresh id: tokens and grants of the removed accounts no longer
// resolve. It is what Setup did unconditionally before, kept behind the
// explicit `user setup --replace`.
func (s *Store) Replace(username, password string, withTOTP bool, issuer string) (otpURI string, err error) {
	u, otpURI, err := newOwner(username, password, withTOTP, issuer)
	if err != nil {
		return "", err
	}
	unlock, err := s.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	s.file = AccountsFile{Version: accountsVersion, Users: []User{u}}
	return otpURI, s.saveOwnerLocked()
}

// newOwner builds a fresh owner record, validating the credentials.
func newOwner(username, password string, withTOTP bool, issuer string) (User, string, error) {
	if username == "" {
		return User{}, "", errors.New("username required")
	}
	if err := validatePassword(password); err != nil {
		return User{}, "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), hashCost)
	if err != nil {
		return User{}, "", err
	}
	now := time.Now().UTC()
	u := User{
		ID:        deriveUserID(username, now),
		Username:  username,
		Hash:      string(hash),
		Role:      RoleOwner,
		CreatedAt: now,
	}
	var otpURI string
	if withTOTP {
		key, err := totp.Generate(totp.GenerateOpts{
			Issuer:      issuer,
			AccountName: username,
		})
		if err != nil {
			return User{}, "", err
		}
		u.TOTPSec = key.Secret()
		otpURI = key.URL()
	}
	return u, otpURI, nil
}

// Disable removes all accounts + invites. Used by tests and by the CLI
// `gosidian user disable --all`.
func (s *Store) Disable() error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	s.file = AccountsFile{}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.removeInitialPassword()
	return nil
}

// Login failure sentinels. Callers that need to tell a wrong password from a
// wrong second factor (the per-account limiter only counts the latter, so an
// attacker without the password cannot lock a victim out) compare with
// errors.Is; the messages are what the audit log has always recorded.
var (
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrAccountDisabled     = errors.New("account disabled")
	ErrInvalidSecondFactor = errors.New("invalid TOTP code")
)

// Verify checks a local account's credentials. When TOTP is enabled on the
// account, totpCode must be a valid TOTP for the current window, not used
// before (UseTOTPCode), or an unused recovery code (consumed). Returns the matched user on success, an error
// otherwise. Authenticate is the entry point that also covers LDAP.
func (s *Store) Verify(username, password, totpCode string) (*User, error) {
	u, err := s.verifyPassword(username, password)
	if err != nil {
		return nil, err
	}
	if _, err := s.secondFactor(u, totpCode); err != nil {
		return nil, err
	}
	return u, nil
}

// verifyPassword is the first-factor stage for local accounts: finds the
// account, checks the bcrypt hash, then that the account is enabled.
// Returns a copy of the user. The hash is checked on a copy taken under the
// read lock, after it: held across bcrypt, the lock made a writer wait, and
// every request reading an account behind it (sync.RWMutex blocks new
// readers once a writer waits). Every answer costs one bcrypt comparison: a
// name with no account, or a disabled one, answered at once, and the time
// told the names apart; a disabled account is said only after the right
// password.
func (s *Store) verifyPassword(username, password string) (*User, error) {
	s.mu.RLock()
	if len(s.file.Users) == 0 {
		s.mu.RUnlock()
		return nil, errors.New("auth disabled")
	}
	var found *User
	for i := range s.file.Users {
		if s.file.Users[i].Username == username {
			cp := s.file.Users[i]
			found = &cp
			break
		}
	}
	s.mu.RUnlock()
	if found == nil || found.Hash == "" {
		return nil, noAccount(password)
	}
	if err := compareHash([]byte(found.Hash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	if !found.Enabled() {
		return nil, ErrAccountDisabled
	}
	return found, nil
}

// secondFactor is the stage shared by local and LDAP logins. It is a no-op
// when the effective policy is inactive or no secret is enrolled
// (required-but-not-enrolled is surfaced via TOTPEnrollmentRequired and the
// enrolment gate, not here). Otherwise code must be a valid TOTP or an unused
// recovery code, which is consumed; the bool reports the latter so the login
// handler can tell the user how many codes are left.
func (s *Store) secondFactor(u *User, code string) (usedRecovery bool, err error) {
	s.mu.RLock()
	mode := s.totpMode
	s.mu.RUnlock()
	if !totpActive(mode, u) || u.TOTPSec == "" {
		return false, nil
	}
	if s.UseTOTPCode(u.ID, u.TOTPSec, code) {
		return false, nil
	}
	norm := normalizeRecoveryCode(code)
	if !looksLikeRecoveryCode(norm) {
		return false, ErrInvalidSecondFactor
	}
	ok, err := s.consumeRecoveryCode(u.ID, norm)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrInvalidSecondFactor
	}
	return true, nil
}

// LDAPAuthenticator verifies a username/password against an external directory.
// internal/ldap implements it; a nil value passed to Authenticate means LDAP is
// disabled.
type LDAPAuthenticator interface {
	Authenticate(username, password string) error
	// Decoy spends, for username, the directory's part of a login without
	// its password and without binding to its entry: the round a login of
	// a local account pays too, so that the time does not tell a local
	// account from a directory's name (IMP-250). It reports nothing.
	Decoy(username string)
}

// UserByUsername returns a copy of the account with the given username.
func (s *Store) UserByUsername(username string) (*User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.file.Users {
		if s.file.Users[i].Username == username {
			u := s.file.Users[i]
			return &u, true
		}
	}
	return nil, false
}

// AddLDAPUser provisions a guest account for an LDAP-authenticated user, with no
// local password. Fails if the username already exists.
func (s *Store) AddLDAPUser(username string) (*User, error) {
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
	created, _, err := s.addUser(u, false)
	return created, err
}

// AuthResult is what Authenticate returns on success: the user, plus whether
// the second factor was satisfied by a recovery code (the SPA then nudges the
// user to regenerate). User is re-read after a consumption so its
// RecoveryCodesRemaining is current.
type AuthResult struct {
	User             *User
	RecoveryCodeUsed bool
}

// Authenticate is the unified web-login entry point. A local username always
// shadows LDAP (an existing local account is never checked against the
// directory). ldap may be nil (LDAP disabled). With it, every login costs
// one bcrypt comparison and one round in the directory, whatever the name
// (IMP-250): a local account's pays a decoy round, a directory's a decoy
// comparison.
//   - local account → bcrypt password, then the shared second-factor stage;
//   - ldap account   → password verified against LDAP, second factor from the local record;
//   - unknown + LDAP → LDAP bind, then auto-provision a guest account.
func (s *Store) Authenticate(username, password, totpCode string, ldap LDAPAuthenticator) (AuthResult, error) {
	if username == "" || password == "" {
		return AuthResult{}, errors.New("missing credentials")
	}
	var u *User
	existing, found := s.UserByUsername(username)
	switch {
	case found && existing.AuthSource == "ldap":
		if ldap == nil {
			return AuthResult{}, noAccount(password)
		}
		// The directory first, as for a name it does not know: a disabled
		// account is said only after the right password. A local account's
		// bcrypt too, so the time is a local login's (IMP-250).
		err := ldap.Authenticate(username, password)
		_ = noAccount(password)
		if err != nil {
			return AuthResult{}, ErrInvalidCredentials
		}
		if !existing.Enabled() {
			return AuthResult{}, ErrAccountDisabled
		}
		u = existing

	case found:
		local, err := s.verifyPassword(username, password)
		if ldap != nil {
			// The round a directory's name costs (IMP-250).
			ldap.Decoy(username)
		}
		if err != nil {
			return AuthResult{}, err
		}
		u = local

	default:
		if ldap == nil {
			return AuthResult{}, noAccount(password)
		}
		err := ldap.Authenticate(username, password)
		_ = noAccount(password) // a local login's bcrypt (IMP-250)
		if err != nil {
			return AuthResult{}, ErrInvalidCredentials
		}
		added, err := s.AddLDAPUser(username)
		if err != nil {
			// Race: a concurrent login provisioned it. Re-fetch — but only
			// accept an LDAP-backed record. If a local account with this
			// username landed in the meantime, a successful LDAP bind says
			// nothing about it and must not open its session.
			e, ok := s.UserByUsername(username)
			if !ok || e.AuthSource != "ldap" {
				return AuthResult{}, ErrInvalidCredentials
			}
			added = e
		}
		u = added
	}

	used, err := s.secondFactor(u, totpCode)
	if err != nil {
		return AuthResult{}, err
	}
	if used {
		if fresh, ok := s.UserByID(u.ID); ok {
			u = fresh
		}
	}
	return AuthResult{User: u, RecoveryCodeUsed: used}, nil
}

// ListUsers returns a copy of the users slice (safe to mutate).
func (s *Store) ListUsers() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, len(s.file.Users))
	copy(out, s.file.Users)
	return out
}

// UserByID returns a copy of the user with the given id, or (nil, false).
func (s *Store) UserByID(id string) (*User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.file.Users {
		if s.file.Users[i].ID == id {
			u := s.file.Users[i]
			return &u, true
		}
	}
	return nil, false
}

// AddUser creates a user with role. Fails if username is already taken.
// Password must be >= 8 chars. Used by `gosidian user add`; a signup
// through an invite goes through RedeemInvite.
func (s *Store) AddUser(username, password string, role Role) (*User, error) {
	u, err := newLocalUser(username, password, role)
	if err != nil {
		return nil, err
	}
	created, _, err := s.addUser(u, false)
	return created, err
}

// AddUserReclaiming is AddUser for the admin, who may reuse the username of a
// disabled account. That account is renamed first (archivedUsernameLocked)
// and keeps its ID, so the audit trail still leads to it; the new account
// starts from nothing, and the old password and TOTP never come back. A
// username held by an enabled account is refused as in AddUser. archived is
// the renamed account, nil when none was.
func (s *Store) AddUserReclaiming(username, password string, role Role) (created, archived *User, err error) {
	u, err := newLocalUser(username, password, role)
	if err != nil {
		return nil, nil, err
	}
	return s.addUser(u, true)
}

// newLocalUser validates and builds a password account, not yet stored.
func newLocalUser(username, password string, role Role) (User, error) {
	if username == "" {
		return User{}, errors.New("username required")
	}
	if err := validatePassword(password); err != nil {
		return User{}, err
	}
	if !role.Valid() {
		return User{}, fmt.Errorf("unknown role %q", role)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), hashCost)
	if err != nil {
		return User{}, err
	}
	now := time.Now().UTC()
	return User{
		ID:         deriveUserID(username, now),
		Username:   username,
		Hash:       string(hash),
		Role:       role,
		Restricted: true, // new accounts start with their grants only (IMP-101 phase 3)
		CreatedAt:  now,
	}, nil
}

// addUser appends a new account, persists it and fires the creation hook
// outside the lock. With reclaim, a disabled account holding the username is
// renamed out of the way in the same save.
func (s *Store) addUser(u User, reclaim bool) (*User, *User, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, nil, err
	}
	held := -1
	for i, existing := range s.file.Users {
		if existing.Username != u.Username {
			continue
		}
		if !reclaim || existing.Enabled() {
			unlock()
			return nil, nil, fmt.Errorf("username %q already exists", u.Username)
		}
		held = i
	}
	if held >= 0 {
		s.file.Users[held].Username = s.archivedUsernameLocked(s.file.Users[held])
	}
	s.file.Users = append(s.file.Users, u)
	if err := s.saveLocked(); err != nil {
		s.file.Users = s.file.Users[:len(s.file.Users)-1]
		if held >= 0 {
			s.file.Users[held].Username = u.Username
		}
		unlock()
		return nil, nil, err
	}
	var archived *User
	if held >= 0 {
		cp := s.file.Users[held]
		archived = &cp
	}
	fn := s.onUserCreated
	unlock()
	if fn != nil {
		fn(u, archived)
	}
	cp := u
	return &cp, archived, nil
}

// archivedUsernameLocked is the name a disabled account takes when its
// username is reused: "<username>~disabled-<day it was disabled>", with a
// counter when another account already holds that name.
func (s *Store) archivedUsernameLocked(old User) string {
	base := old.Username + "~disabled-" + old.DisabledAt.UTC().Format("2006-01-02")
	name := base
	for n := 2; s.usernameTakenLocked(name); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

func (s *Store) usernameTakenLocked(name string) bool {
	for _, u := range s.file.Users {
		if u.Username == name {
			return true
		}
	}
	return false
}

// SetRestricted toggles whether the account ignores project visibility and
// sees only its grants. The owner is never restricted.
func (s *Store) SetRestricted(id string, restricted bool) error {
	return s.updateUser(id, func(u *User) (bool, error) {
		if u.Role == RoleOwner {
			return false, errors.New("the owner cannot be restricted")
		}
		changed := u.Restricted != restricted
		u.Restricted = restricted
		return changed, nil
	})
}

// updateUser applies fn to the account id, read again from the file first
// (BUG-111), and saves when fn says it changed it; "user %q not found"
// when there is none.
func (s *Store) updateUser(id string, fn func(u *User) (changed bool, err error)) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	for i := range s.file.Users {
		if s.file.Users[i].ID != id {
			continue
		}
		changed, err := fn(&s.file.Users[i])
		if err != nil || !changed {
			return err
		}
		return s.saveLocked()
	}
	return fmt.Errorf("user %q not found", id)
}

// SetCanCreateProjects grants or withdraws the capability of creating
// projects. The owner always may.
func (s *Store) SetCanCreateProjects(id string, can bool) error {
	return s.updateUser(id, func(u *User) (bool, error) {
		if u.Role == RoleOwner {
			return false, errors.New("the owner always creates projects")
		}
		changed := u.NoCreateProjects != !can
		u.NoCreateProjects = !can
		return changed, nil
	})
}

// DisableUser marks the user as disabled and invokes the cascade hook. An
// owner cannot be disabled (guards against lock-out).
func (s *Store) DisableUser(id string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	var fn func(string)
	var found bool
	for i := range s.file.Users {
		if s.file.Users[i].ID != id {
			continue
		}
		if s.file.Users[i].Role == RoleOwner {
			unlock()
			return errors.New("cannot disable the owner")
		}
		if !s.file.Users[i].Enabled() {
			unlock()
			return nil // already disabled
		}
		now := time.Now().UTC()
		s.file.Users[i].DisabledAt = &now
		found = true
		break
	}
	if !found {
		unlock()
		return fmt.Errorf("user %q not found", id)
	}
	if err := s.saveLocked(); err != nil {
		unlock()
		return err
	}
	fn = s.onUserDisabled
	unlock()
	if fn != nil {
		fn(id)
	}
	return nil
}

// SetRole changes a user's role between member and guest. The owner is a
// singleton and immutable (its role cannot be changed, nor can the owner role
// be assigned to another account here), so role must be member or guest and
// the target must not be the owner. A no-op (role already equal) returns nil.
func (s *Store) SetRole(id string, role Role) error {
	if role != RoleMember && role != RoleGuest {
		return fmt.Errorf("role must be member or guest, got %q", role)
	}
	return s.updateUser(id, func(u *User) (bool, error) {
		if u.Role == RoleOwner {
			return false, errors.New("cannot change the owner's role")
		}
		changed := u.Role != role
		u.Role = role
		return changed, nil
	})
}

// totpActive reports whether TOTP is enforced for u under the global mode. A
// per-user override wins: "enabled" forces it on, "disabled" exempts the user.
// Otherwise it follows the global mode: off=never, optional=only when the user
// has enrolled a secret, required=always.
func totpActive(mode string, u *User) bool {
	if mode != TOTPOptional && mode != TOTPRequired {
		// off / unset is a master switch: overrides dormant, field hidden, no
		// lockout. Per-user overrides only matter within an enabled global mode.
		return false
	}
	switch u.TOTPPolicy {
	case TOTPEnabled:
		return true
	case TOTPDisabled:
		return false
	}
	return mode == TOTPRequired || u.TOTPSec != ""
}

// SetTOTPMode sets the global two-factor policy. Unknown values normalize to
// "off". Wired by main from config at startup.
func (s *Store) SetTOTPMode(mode string) {
	switch mode {
	case TOTPOptional, TOTPRequired:
	default:
		mode = TOTPOff
	}
	s.mu.Lock()
	s.totpMode = mode
	s.mu.Unlock()
}

// TOTPMode returns the global two-factor policy ("off"|"optional"|"required").
func (s *Store) TOTPMode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.totpMode == "" {
		return TOTPOff
	}
	return s.totpMode
}

// TOTPEnrollmentRequired reports whether u must enrol a TOTP secret but has not
// yet (effective policy active + no secret). The login handler surfaces this so
// the SPA forces the enrolment interstitial before granting access.
func (s *Store) TOTPEnrollmentRequired(u *User) bool {
	if u == nil {
		return false
	}
	s.mu.RLock()
	mode := s.totpMode
	s.mu.RUnlock()
	return totpActive(mode, u) && u.TOTPSec == ""
}

// GenerateTOTPSecret produces a fresh secret + otpauth:// URI for username. The
// secret is NOT persisted: the caller confirms a code against it
// (ValidateTOTPCode) then activates it via EnrollTOTP.
func (s *Store) GenerateTOTPSecret(username, issuer string) (secret, uri string, err error) {
	if issuer == "" {
		issuer = "gosidian"
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: issuer, AccountName: username})
	if err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), nil
}

// ValidateTOTPCode reports whether code is valid for secret right now. Used by
// the enrolment confirm step before the secret is persisted; once it is,
// UseTOTPCode marks the code used.
func ValidateTOTPCode(secret, code string) bool {
	return totp.Validate(code, secret)
}

// totpPeriod is the life of a TOTP code, in seconds.
const totpPeriod = 30

// UseTOTPCode reports whether code is a TOTP code of secret now, from the
// time step before to the one after (the skew of totp.Validate, about 90
// seconds in all), of a step later than the last one the account used: it
// becomes the last one. A code is so good once (RFC 6238 §5.2): one seen
// over a shoulder, or in a log, opened a session for the rest of its 90
// seconds. The login and the recovery codes' renewal share an account's
// steps, and the code that confirmed the secret at the enrolment is used.
func (s *Store) UseTOTPCode(userID, secret, code string) bool {
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	step := now().Unix() / totpPeriod
	opts := hotp.ValidateOpts{Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}
	s.mu.Lock()
	defer s.mu.Unlock()
	last, used := s.totpLast[userID]
	if used && last > step+1 {
		// A step past the window: used while the clock ran ahead, it would
		// refuse every code until the clock got there again.
		used = false
	}
	// From the latest step: a code two steps share (one in a million) is
	// the later one, or it would be taken again as that one.
	for c := step + 1; c >= step-1; c-- {
		if used && c <= last {
			continue
		}
		if ok, _ := hotp.ValidateCustom(code, uint64(c), secret, opts); ok {
			if s.totpLast == nil {
				s.totpLast = map[string]int64{}
			}
			s.totpLast[userID] = c
			return true
		}
	}
	return false
}

// SetTOTPPolicy sets a user's per-user TOTP override: "" (inherit), "enabled"
// (force on), or "disabled" (exempt). Unknown values are rejected.
func (s *Store) SetTOTPPolicy(userID, policy string) error {
	switch policy {
	case TOTPInherit, TOTPEnabled, TOTPDisabled:
	default:
		return fmt.Errorf("unknown totp policy %q", policy)
	}
	return s.updateUser(userID, func(u *User) (bool, error) {
		u.TOTPPolicy = policy
		return true, nil
	})
}

// TOTPRequired reports whether u must keep a TOTP secret enrolled (cannot
// disenrol): a per-user "enabled" override, or the global "required" mode under
// inherit. Distinct from totpActive — required is independent of enrolment.
func (s *Store) TOTPRequired(u *User) bool {
	if u == nil {
		return false
	}
	s.mu.RLock()
	mode := s.totpMode
	s.mu.RUnlock()
	if mode != TOTPOptional && mode != TOTPRequired {
		return false // master off: nothing is required
	}
	switch u.TOTPPolicy {
	case TOTPEnabled:
		return true
	case TOTPDisabled:
		return false
	}
	return mode == TOTPRequired
}

// AnyTOTPEnrolled reports whether any account has a TOTP secret. Used by main
// to decide the backward-compat mode bump at startup.
func (s *Store) AnyTOTPEnrolled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.file.Users {
		if s.file.Users[i].TOTPSec != "" {
			return true
		}
	}
	return false
}

// CreateInvite generates a single-use registration ticket owned by creator.
// Returns the invite with its plaintext Token populated — caller must present
// it to the user exactly once (shown in the UI after POST).
func (s *Store) CreateInvite(creatorID string, ttl time.Duration) (Invite, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return Invite{}, err
	}
	now := time.Now().UTC()
	inv := Invite{
		Token:     "inv_" + base64.RawURLEncoding.EncodeToString(buf),
		CreatedBy: creatorID,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}
	unlock, err := s.lock()
	if err != nil {
		return Invite{}, err
	}
	defer unlock()
	s.file.Invites = append(s.file.Invites, inv)
	if err := s.saveLocked(); err != nil {
		s.file.Invites = s.file.Invites[:len(s.file.Invites)-1]
		return Invite{}, err
	}
	return inv, nil
}

// FindInvite looks up an invite by its plaintext token. Returns nil when the
// invite is unknown, consumed, or expired.
func (s *Store) FindInvite(token string) *Invite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.file.Invites {
		if s.file.Invites[i].Token == token && s.file.Invites[i].Pending() {
			inv := s.file.Invites[i]
			return &inv
		}
	}
	return nil
}

// ErrInviteInvalid refuses an invite that is unknown, consumed or expired.
var ErrInviteInvalid = errors.New("invite token unknown, consumed, or expired")

// ErrAccountsSave wraps a failure to write the accounts file: nothing of
// the change it carried was kept.
var ErrAccountsSave = errors.New("saving the accounts failed")

// RedeemInvite creates a member account from a pending invite and marks the
// invite consumed by it, in one save (BUG-099): the account was created
// first and the invite claimed after, so a failed claim left a disabled
// account holding the username, and a save error read as an expired invite.
// Errors: ErrInviteInvalid, a taken username ("already exists"), the
// account's own validation, or ErrAccountsSave with nothing changed.
func (s *Store) RedeemInvite(token, username, password string) (*User, error) {
	u, err := newLocalUser(username, password, RoleMember)
	if err != nil {
		return nil, err
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAccountsSave, err)
	}
	inv := -1
	for i := range s.file.Invites {
		if s.file.Invites[i].Token == token {
			inv = i
			break
		}
	}
	if inv < 0 || !s.file.Invites[inv].Pending() {
		unlock()
		return nil, ErrInviteInvalid
	}
	if s.usernameTakenLocked(u.Username) {
		unlock()
		return nil, fmt.Errorf("username %q already exists", u.Username)
	}
	now := time.Now().UTC()
	s.file.Users = append(s.file.Users, u)
	s.file.Invites[inv].ConsumedBy = u.ID
	s.file.Invites[inv].ConsumedAt = &now
	if err := s.saveLocked(); err != nil {
		s.file.Users = s.file.Users[:len(s.file.Users)-1]
		s.file.Invites[inv].ConsumedBy = ""
		s.file.Invites[inv].ConsumedAt = nil
		unlock()
		return nil, fmt.Errorf("%w: %v", ErrAccountsSave, err)
	}
	fn := s.onUserCreated
	unlock()
	if fn != nil {
		fn(u, nil)
	}
	cp := u
	return &cp, nil
}

// RevokeInvite deletes an invite (owner action). Consumed invites are still
// deletable as a housekeeping operation.
func (s *Store) RevokeInvite(token string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	for i := range s.file.Invites {
		if s.file.Invites[i].Token == token {
			s.file.Invites = append(s.file.Invites[:i], s.file.Invites[i+1:]...)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("invite %q not found", token)
}

// ListInvites returns a copy of all invites (pending + consumed + expired).
// Owner UI decides rendering; expired invites are filtered by the template.
func (s *Store) ListInvites() []Invite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Invite, len(s.file.Invites))
	copy(out, s.file.Invites)
	return out
}

// lock starts a change: the file's lock among processes, then s.mu, then the
// file read again when it is no longer the one held (BUG-176). A change
// the CLI made between the reload and the save was lost. The file's lock comes
// first, so what only reads never waits for another process.
func (s *Store) lock() (unlock func(), err error) {
	release, err := statefile.Lock(s.path)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.reloadLocked()
	return func() {
		s.mu.Unlock()
		release()
	}, nil
}

// saveLocked writes the accounts JSON to disk. Caller must hold s.mu.Lock().
// writeAccounts writes the accounts file; a seam for the tests of a
// failed save.
var writeAccounts = statefile.Write

func (s *Store) saveLocked() error {
	s.file.Version = accountsVersion
	data, err := json.MarshalIndent(s.file, "", "  ")
	if err != nil {
		return err
	}
	// The stamp of our own write, so reloadIfStale doesn't re-read it.
	stamp, err := writeAccounts(s.path, data, 0o600)
	if err != nil {
		return err
	}
	s.stamp = stamp
	return nil
}

// IsSecureRequest reports whether r looks like it came over TLS. It trusts
// the X-Forwarded-Proto header because gosidian is meant to sit behind a
// reverse proxy.
func IsSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return r.Header.Get("X-Forwarded-Proto") == "https"
}
