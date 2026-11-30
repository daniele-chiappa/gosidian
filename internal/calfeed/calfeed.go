// Package calfeed keeps the secret links of the calendar notes (IMP-240,
// F3): a link gives the calendars of one note as .ics, read only, to a
// phone's calendar that subscribes to it. A link is an account's, for one
// note: who reads the note asks for it and revokes it, the admin revokes
// any. The store, a JSON file of the state dir, holds the SHA-256 of each
// secret, never the secret: the link is shown once, when it is made. A
// note renamed takes its links along, a note deleted closes them.
package calfeed

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Feed is the link of a note for an account.
type Feed struct {
	// ID names the link where the secret may not be shown: in the admin's
	// list, in the audit, and in the UIDs of its events, which a note
	// renamed keeps.
	ID string `json:"id"`
	// Hash is the hex SHA-256 of the secret.
	Hash    string    `json:"hash"`
	Path    string    `json:"path"`
	UserID  string    `json:"user_id"`
	Created time.Time `json:"created"`
}

// secretRe is a secret as Create makes it: 32 bytes, base64url.
var secretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Store is the links of the instance.
type Store struct {
	mu    sync.Mutex
	path  string
	feeds []Feed
}

type file struct {
	Feeds []Feed `json:"feeds"`
}

// Open reads the links from path, a file of the state dir; a file that is
// not there is no links.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	s.feeds = f.Feeds
	return s, nil
}

func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Create makes the link of path for an account, in place of the one it
// had: the secret comes back once.
func (s *Store) Create(path, userID string) (Feed, string, error) {
	var raw [32]byte
	var id [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Feed{}, "", err
	}
	if _, err := rand.Read(id[:]); err != nil {
		return Feed{}, "", err
	}
	secret := base64.RawURLEncoding.EncodeToString(raw[:])
	f := Feed{ID: hex.EncodeToString(id[:]), Hash: hashOf(secret), Path: path, UserID: userID, Created: time.Now().UTC().Truncate(time.Second)}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.feeds), func(o Feed) bool { return o.Path == path && o.UserID == userID })
	next = append(next, f)
	if err := s.save(next); err != nil {
		return Feed{}, "", err
	}
	return f, secret, nil
}

// Lookup is the link of a secret.
func (s *Store) Lookup(secret string) (Feed, bool) {
	if !secretRe.MatchString(secret) {
		return Feed{}, false
	}
	h := hashOf(secret)
	return s.find(func(f Feed) bool { return f.Hash == h })
}

// Of is the link of path for an account.
func (s *Store) Of(path, userID string) (Feed, bool) {
	return s.find(func(f Feed) bool { return f.Path == path && f.UserID == userID })
}

// Get is the link with an id.
func (s *Store) Get(id string) (Feed, bool) {
	return s.find(func(f Feed) bool { return f.ID == id })
}

// find is the first link that matches.
func (s *Store) find(match func(Feed) bool) (Feed, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.feeds, match); i >= 0 {
		return s.feeds[i], true
	}
	return Feed{}, false
}

// Has says a note has a link, of any account.
func (s *Store) Has(path string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.feeds, func(f Feed) bool { return f.Path == path })
}

// All is every link, by note and date.
func (s *Store) All() []Feed {
	s.mu.Lock()
	out := slices.Clone(s.feeds)
	s.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Created.Before(out[j].Created)
	})
	return out
}

// Revoke closes the link with an id; false when there is none.
func (s *Store) Revoke(id string) (Feed, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.feeds, func(f Feed) bool { return f.ID == id })
	if i < 0 {
		return Feed{}, false, nil
	}
	f := s.feeds[i]
	if err := s.save(slices.Delete(slices.Clone(s.feeds), i, i+1)); err != nil {
		return Feed{}, false, err
	}
	return f, true, nil
}

// under says path is from, or inside it when from is a folder (it ends
// with /).
func under(path, from string) bool {
	if strings.HasSuffix(from, "/") {
		return strings.HasPrefix(path, from)
	}
	return path == from
}

// Renamed moves the links of a note, or of the notes of a folder when from
// and to end with /.
func (s *Store) Renamed(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.feeds)
	moved := false
	for i := range next {
		if under(next[i].Path, from) {
			next[i].Path = to + strings.TrimPrefix(next[i].Path, from)
			moved = true
		}
	}
	if !moved {
		return nil
	}
	return s.save(next)
}

// Deleted closes the links of a note, or of the notes of a folder when path
// ends with /.
func (s *Store) Deleted(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(s.feeds), func(f Feed) bool { return under(f.Path, path) })
	if len(next) == len(s.feeds) {
		return nil
	}
	return s.save(next)
}

// save writes the links and makes them the store's; the caller holds mu.
func (s *Store) save(feeds []Feed) error {
	data, err := json.MarshalIndent(file{Feeds: feeds}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".calendar-feeds-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	s.feeds = feeds
	return nil
}
