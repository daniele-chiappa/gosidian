// Package secrets keeps the secrets of the pipelines (API keys of the LLM
// providers and of the plugins, IMP-167/168, ADR-035) in a file of the
// state dir, each value sealed with AES-256-GCM under a key that comes
// from the environment (GOSIDIAN_SECRETS_KEY), never from the state dir:
// a backup of the state dir does not carry the keys in clear.
//
// A secret belongs to projects: a note resolves only the ones of its own
// (GetFor). What the owner writes in the server's configuration resolves
// any (Get).
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
)

// mu guards the file within the process: every Store on it, and the
// changes made without one (ProjectRenamed, ProjectRemoved).
var mu sync.Mutex

// EnvVar is the variable that holds the key: 32 bytes in base64
// (`openssl rand -base64 32`).
const EnvVar = "GOSIDIAN_SECRETS_KEY"

// FileName is the file of the secrets in the state dir.
const FileName = "secrets.json"

// ErrNoKey: the server has no key, so no secret can be read or written.
var ErrNoKey = errors.New("secrets need a key: set " + EnvVar + " (32 bytes in base64, openssl rand -base64 32)")

// ErrNotFound: no secret with that name.
var ErrNotFound = errors.New("no such secret")

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

// ParseKey reads the key: 32 bytes, base64 (standard or URL alphabet).
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ErrNoKey
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			if len(b) != 32 {
				return nil, fmt.Errorf("%s is %d bytes, it must be 32 (openssl rand -base64 32)", EnvVar, len(b))
			}
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s is not base64 (openssl rand -base64 32)", EnvVar)
}

type sealed struct {
	Nonce   string    `json:"nonce"`
	Data    string    `json:"data"`
	Updated time.Time `json:"updated"`
	// Projects are the projects whose notes may use it, All is set when
	// every project's may. A version before v2.198.0 reads the file and
	// drops both from every secret when it writes one.
	Projects map[string]grant `json:"projects,omitempty"`
	All      *grant           `json:"all_projects,omitempty"`
}

type file struct {
	Version int               `json:"version"`
	Secrets map[string]sealed `json:"secrets"`
}

// Store is the secrets file.
type Store struct {
	path string
	aead cipher.AEAD
	// since is when a project took its name (SetSince); nil: not known.
	since func(project string) time.Time
}

// Open opens the secrets of path with key (from ParseKey).
func Open(path string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, ErrNoKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	s := &Store{path: path, aead: aead}
	// A file sealed with another key is an error now, not at the first
	// pipeline that needs a secret.
	f, err := load(path)
	if err != nil {
		return nil, err
	}
	for name, v := range f.Secrets {
		if _, err := s.open(name, v); err != nil {
			return nil, fmt.Errorf("secret %q does not open with this key: is %s the one it was written with? %w", name, EnvVar, err)
		}
	}
	return s, nil
}

func load(path string) (file, error) {
	f := file{Version: 1, Secrets: map[string]sealed{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("%s: %w", path, err)
	}
	if f.Secrets == nil {
		f.Secrets = map[string]sealed{}
	}
	return f, nil
}

func save(path string, f file) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secrets-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// update reads the file at path, lets change modify it, and writes it when
// change says it did. The CLI and the server both write it (BUG-176).
func update(path string, change func(*file) (changed bool, err error)) error {
	unlock, err := statefile.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	mu.Lock()
	defer mu.Unlock()
	f, err := load(path)
	if err != nil {
		return err
	}
	changed, err := change(&f)
	if err != nil || !changed {
		return err
	}
	return save(path, f)
}

func (s *Store) open(name string, v sealed) (string, error) {
	nonce, err := base64.StdEncoding.DecodeString(v.Nonce)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(v.Data)
	if err != nil {
		return "", err
	}
	// The name is the additional data: a value moved under another name
	// does not open.
	plain, err := s.aead.Open(nil, nonce, data, []byte(name))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Get returns a secret's value, whatever its projects: for the names the
// owner writes in the server's configuration, and gosidian's own. A name
// that comes from a note goes through GetFor.
func (s *Store) Get(name string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	f, err := load(s.path)
	if err != nil {
		return "", err
	}
	v, ok := f.Secrets[name]
	if !ok {
		return "", fmt.Errorf("%w: %q (gosidian secret set %s)", ErrNotFound, name, name)
	}
	return s.open(name, v)
}

// Set stores a secret. One with the same name gets the new value and keeps
// its projects; a new one has none.
func (s *Store) Set(name, value string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("secret name %q: lowercase letters, digits, _ . -, starting with a letter", name)
	}
	if value == "" {
		return errors.New("an empty secret")
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	return update(s.path, func(f *file) (bool, error) {
		v := f.Secrets[name]
		v.Nonce = base64.StdEncoding.EncodeToString(nonce)
		v.Data = base64.StdEncoding.EncodeToString(s.aead.Seal(nil, nonce, []byte(value), []byte(name)))
		v.Updated = time.Now().UTC()
		f.Secrets[name] = v
		return true, nil
	})
}

// Delete removes a secret, its projects with it.
func (s *Store) Delete(name string) error {
	return update(s.path, func(f *file) (bool, error) {
		if _, ok := f.Secrets[name]; !ok {
			return false, fmt.Errorf("%w: %q", ErrNotFound, name)
		}
		delete(f.Secrets, name)
		return true, nil
	})
}

// Entry is a secret as a listing shows it: never its value.
type Entry struct {
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"`
	// Projects are the projects whose notes may use it, by name; All: every
	// project's; Reserved: none may, it is gosidian's own.
	Projects []string `json:"projects,omitempty"`
	All      bool     `json:"all_projects,omitempty"`
	Reserved bool     `json:"reserved,omitempty"`
}

// Unassigned says whether the secret waits for an owner to say whose it is.
func (e Entry) Unassigned() bool { return !e.All && !e.Reserved && len(e.Projects) == 0 }

// List lists the secrets, by name.
func (s *Store) List() ([]Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	f, err := load(s.path)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(f.Secrets))
	for n, v := range f.Secrets {
		e := Entry{Name: n, Updated: v.Updated, Reserved: Reserved(n), All: v.All != nil}
		for p, g := range v.Projects {
			if s.stands(p, g) {
				e.Projects = append(e.Projects, p)
			}
		}
		sort.Strings(e.Projects)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
