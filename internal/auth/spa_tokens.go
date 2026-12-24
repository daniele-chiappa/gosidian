package auth

// SpaTokenStore persists short-lived browser session tokens issued by the
// SPA login endpoint (POST /api/v1/login). It is intentionally separate
// from the MCP token Store: agent tokens live in tokens.json, browser
// sessions in spa_tokens.json. The two have different lifecycles
// (sliding-TTL refresh vs. long-lived agent capability) and different
// audiences (vue-i18n localStorage cookie vs. agent runtime config), so
// keeping them apart simplifies audit and rotation.
//
// Threat model: a stolen SPA token grants whatever role the originating
// user holds. Mitigations:
//   - Stored only as SHA-256 hash on disk (the plaintext exists once at
//     create time and ships in the response body).
//   - Sliding TTL 24h, hard expiry 7d by default ([webauth] session_ttl
//     and session_max_ttl, SetTTL). Refresh extends the window without re-entering
//     credentials so usability stays close to "keep me logged in" while
//     bounded; Validate does not extend it.
//   - Idle revocation: a token not refreshed within the sliding TTL is
//     expired, and pruned by the cleanup goroutine.
//   - Owner can revoke any user's tokens via /api/v1/admin/users.
//
// The SPA carries the token in an Authorization: Bearer header. Despite
// the conventional XSS warnings around localStorage storage, the SPA
// runs CSP strict (no unsafe-inline / unsafe-eval) and renders markdown
// through DOMPurify, so realistic XSS exfiltration vectors are limited.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
)

// SPA token defaults. Sliding TTL governs the time-since-last-use window
// after which a token must be refreshed; hard TTL caps the absolute
// lifetime regardless of activity. main sets both from webauth.session_ttl
// and session_max_ttl via SpaTokenStore.SetTTL (BUG-143).
const (
	defaultSpaSlidingTTL = 24 * time.Hour
	defaultSpaHardTTL    = 7 * 24 * time.Hour
	spaTokenPrefix       = "gsp_"
)

// SpaToken is the on-disk shape (kept tight; the Hash is a SHA-256 hex
// digest of the plaintext, never the plaintext itself).
type SpaToken struct {
	ID         string    `json:"id"`      // first 8 hex of Hash, displayable
	Hash       string    `json:"hash"`    // sha256 hex of plaintext
	UserID     string    `json:"user_id"` // webauth user.ID
	UserAgent  string    `json:"user_agent,omitempty"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at"`  // sliding deadline
	HardExpiry time.Time `json:"hard_expiry"` // absolute deadline
	LastSeenAt time.Time `json:"last_seen_at"`
}

// SpaTokenStore is concurrent-safe and reloads transparently when the
// underlying file changes (mirrors auth.Store). The cleanup goroutine
// StartCleanup starts prunes expired entries at the interval it is given.
type SpaTokenStore struct {
	path        string
	mu          sync.RWMutex
	tokens      []SpaToken
	stamp       statefile.Stamp
	slidingTTL  time.Duration
	hardTTL     time.Duration
	cleanupStop chan struct{}
}

type spaTokenFile struct {
	Tokens []SpaToken `json:"tokens"`
}

// OpenSpaTokens loads the store from disk. A missing file is not an
// error; the store is initialised empty and the file appears on first
// Create.
func OpenSpaTokens(path string) (*SpaTokenStore, error) {
	s := &SpaTokenStore{
		path:        path,
		slidingTTL:  defaultSpaSlidingTTL,
		hardTTL:     defaultSpaHardTTL,
		cleanupStop: make(chan struct{}),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetTTL overrides the sliding/hard TTL pair: the configured session
// lengths at startup (BUG-143), shorter ones in tests.
func (s *SpaTokenStore) SetTTL(sliding, hard time.Duration) {
	s.mu.Lock()
	s.slidingTTL = sliding
	s.hardTTL = hard
	s.mu.Unlock()
}

// StartCleanup launches a goroutine that prunes expired entries on
// every interval. Call once at startup; Close stops it.
func (s *SpaTokenStore) StartCleanup(interval time.Duration) {
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				_ = s.PruneExpired()
			case <-s.cleanupStop:
				return
			}
		}
	}()
}

// Close stops the cleanup goroutine. Idempotent.
func (s *SpaTokenStore) Close() {
	select {
	case <-s.cleanupStop:
		return
	default:
		close(s.cleanupStop)
	}
}

func (s *SpaTokenStore) load() error {
	data, stamp, err := statefile.Read(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.tokens = nil
			s.stamp = statefile.Stamp{}
			return nil
		}
		return err
	}
	var sf spaTokenFile
	if len(data) > 0 {
		if err := json.Unmarshal(data, &sf); err != nil {
			s.stamp = stamp // as Store.load
			return fmt.Errorf("parse spa token file: %w", err)
		}
	}
	s.tokens = sf.Tokens
	s.stamp = stamp
	return nil
}

// reloadIfStale re-reads the file when it is no longer the one loaded
// (statefile.Check), as Store.reloadIfStale.
func (s *SpaTokenStore) reloadIfStale() {
	changed, gone := statefile.Check(s.path, s.stamp)
	if gone {
		if !s.stamp.IsZero() || len(s.tokens) > 0 {
			s.tokens = nil
			s.stamp = statefile.Stamp{}
		}
		return
	}
	if changed {
		before := s.stamp
		if err := s.load(); err != nil && s.stamp != before {
			log.Printf("auth: %s: %v; the sessions read before it stay, and the next change saved writes them over it", s.path, err)
		}
	}
}

// lock starts a change: the file's lock among processes, then s.mu, then the
// file read again when it is no longer the one held (BUG-176). A change
// the CLI made between the reload and the save was lost. The file's lock comes
// first, so what only reads never waits for another process.
func (s *SpaTokenStore) lock() (unlock func(), err error) {
	release, err := statefile.Lock(s.path)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.reloadIfStale()
	return func() {
		s.mu.Unlock()
		release()
	}, nil
}

func (s *SpaTokenStore) save() error {
	data, err := json.MarshalIndent(spaTokenFile{Tokens: s.tokens}, "", "  ")
	if err != nil {
		return err
	}
	stamp, err := statefile.Write(s.path, data, 0o600)
	if err != nil {
		return err
	}
	s.stamp = stamp
	return nil
}

// Create issues a new SPA token for the given user. Returns the
// plaintext (which the caller must ship to the client and never
// persist) plus the stored shape.
func (s *SpaTokenStore) Create(userID, userAgent string) (plaintext string, tok SpaToken, err error) {
	if userID == "" {
		return "", SpaToken{}, errors.New("userID required")
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", SpaToken{}, err
	}
	plaintext = spaTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	hash := tokenHash(plaintext)
	unlock, err := s.lock()
	if err != nil {
		return "", SpaToken{}, err
	}
	defer unlock()
	// The lifetimes under the lock, which SetTTL takes.
	now := time.Now().UTC()
	hard := now.Add(s.hardTTL)
	tok = SpaToken{
		ID:         hash[:8],
		Hash:       hash,
		UserID:     userID,
		UserAgent:  userAgent,
		IssuedAt:   now,
		ExpiresAt:  s.slidingDeadline(now, hard),
		HardExpiry: hard,
		LastSeenAt: now,
	}
	s.tokens = append(s.tokens, tok)
	if err := s.save(); err != nil {
		// Not kept: nobody holds its plaintext.
		s.tokens = s.tokens[:len(s.tokens)-1]
		return "", SpaToken{}, err
	}
	return plaintext, tok, nil
}

// Validate checks the plaintext, advances LastSeenAt (without saving on
// the hot path — saving happens on Refresh) and returns the stored
// token entry. Returns an error for invalid, expired, or
// hard-expired tokens.
func (s *SpaTokenStore) Validate(plaintext string) (*SpaToken, error) {
	hash := tokenHash(plaintext)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	now := time.Now().UTC()
	for i := range s.tokens {
		if s.tokens[i].Hash != hash {
			continue
		}
		if now.After(s.tokens[i].HardExpiry) {
			return nil, errors.New("token hard-expired")
		}
		if now.After(s.tokens[i].ExpiresAt) {
			return nil, errors.New("token expired (refresh required)")
		}
		s.tokens[i].LastSeenAt = now
		t := s.tokens[i]
		return &t, nil
	}
	return nil, errors.New("token not found")
}

// Check is Validate without the use it records: a check that the session
// is still good, made on the user's behalf by a stream that stays open. It
// leaves LastSeenAt alone, which an idle tab with its event stream would
// otherwise keep at now.
func (s *SpaTokenStore) Check(plaintext string) (*SpaToken, error) {
	hash := tokenHash(plaintext)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	now := time.Now().UTC()
	for i := range s.tokens {
		if s.tokens[i].Hash != hash {
			continue
		}
		if now.After(s.tokens[i].HardExpiry) || now.After(s.tokens[i].ExpiresAt) {
			return nil, errors.New("token expired")
		}
		t := s.tokens[i]
		return &t, nil
	}
	return nil, errors.New("token not found")
}

// Refresh extends the sliding TTL of an existing token. The hard expiry
// is not extended — it caps absolute lifetime so a refresh chain cannot
// keep a leaked token alive forever. Returns the unchanged plaintext
// (refresh keeps the same token value; only metadata updates).
func (s *SpaTokenStore) Refresh(plaintext string) (*SpaToken, error) {
	hash := tokenHash(plaintext)
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	now := time.Now().UTC()
	for i := range s.tokens {
		if s.tokens[i].Hash != hash {
			continue
		}
		if now.After(s.tokens[i].HardExpiry) {
			return nil, errors.New("token hard-expired (login required)")
		}
		prev := s.tokens[i]
		s.tokens[i].ExpiresAt = s.slidingDeadline(now, s.tokens[i].HardExpiry)
		s.tokens[i].LastSeenAt = now
		if err := s.save(); err != nil {
			// The refresh answers an error: the session is not extended
			// either, in memory, where it kept being valid past what the
			// file says.
			s.tokens[i] = prev
			return nil, err
		}
		t := s.tokens[i]
		return &t, nil
	}
	return nil, errors.New("token not found")
}

// slidingDeadline is now plus the sliding TTL, at most the hard expiry:
// the deadline a client reads never promises more than the session has
// left (BUG-143).
func (s *SpaTokenStore) slidingDeadline(now, hard time.Time) time.Time {
	if d := now.Add(s.slidingTTL); d.Before(hard) {
		return d
	}
	return hard
}

// Revoke removes the token matching the plaintext. No-op if absent.
func (s *SpaTokenStore) Revoke(plaintext string) error {
	return s.RevokeByHash(tokenHash(plaintext))
}

// RevokeByID removes the token by its display ID (first 8 hex of Hash).
// Used by the admin UI which never sees plaintexts.
func (s *SpaTokenStore) RevokeByID(id string) error {
	_, err := s.remove(func(t SpaToken) bool { return t.ID == id })
	return err
}

// RevokeByHash removes the token by its sha256 hex digest: the session
// requireAuth or the event stream finds expired, and Revoke.
func (s *SpaTokenStore) RevokeByHash(hash string) error {
	_, err := s.remove(func(t SpaToken) bool { return t.Hash == hash })
	return err
}

// RevokeByUser removes every token for the given userID. Returns the
// count revoked. Mirrors the cascade used by auth.Store on user
// disable.
func (s *SpaTokenStore) RevokeByUser(userID string) int {
	revoked, err := s.remove(func(t SpaToken) bool { return t.UserID == userID })
	if err != nil {
		log.Printf("auth: revoking the sessions of user %s: %v", userID, err)
	}
	return revoked
}

// RevokeByUserExcept removes every token of userID but the one whose
// plaintext is keep: the other sessions of an account that just changed
// its password (IMP-063). Returns the count revoked.
func (s *SpaTokenStore) RevokeByUserExcept(userID, keep string) int {
	keepHash := tokenHash(keep)
	revoked, err := s.remove(func(t SpaToken) bool { return t.UserID == userID && t.Hash != keepHash })
	if err != nil {
		log.Printf("auth: revoking the other sessions of user %s: %v", userID, err)
	}
	return revoked
}

// PruneExpired removes hard-expired or sliding-expired tokens from the
// store, and returns the save's error.
func (s *SpaTokenStore) PruneExpired() error {
	now := time.Now().UTC()
	_, err := s.remove(func(t SpaToken) bool { return now.After(t.HardExpiry) || now.After(t.ExpiresAt) })
	return err
}

// remove drops the sessions drop picks and saves when it dropped any: how
// many, and the save's error.
func (s *SpaTokenStore) remove(drop func(SpaToken) bool) (int, error) {
	unlock, err := s.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	n := len(s.tokens)
	s.tokens = slices.DeleteFunc(s.tokens, drop)
	if removed := n - len(s.tokens); removed > 0 {
		return removed, s.save()
	}
	return 0, nil
}

// ListByUser returns the active (non-expired) tokens for a user, sorted
// by IssuedAt descending. Used by the SPA admin UI to show a "where am
// I logged in" panel.
func (s *SpaTokenStore) ListByUser(userID string) []SpaToken {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	out := make([]SpaToken, 0)
	for _, t := range s.tokens {
		if t.UserID != userID {
			continue
		}
		if now.After(t.HardExpiry) || now.After(t.ExpiresAt) {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IssuedAt.After(out[j].IssuedAt) })
	return out
}

// Count returns the number of stored entries (including expired ones
// not yet pruned).
func (s *SpaTokenStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.tokens)
}
