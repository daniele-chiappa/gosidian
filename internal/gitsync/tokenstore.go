package gitsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"github.com/gosidian/gosidian/internal/statefile"
)

// TokenStore reads the git sync token (a PAT) an operator may keep in
// gitsync.json in the state dir, {"token": "…"}, in cleartext because git
// push needs it as it is, and reads it again when the file changes, without
// a restart. Nothing in gosidian writes the file any more: the web UI that
// did went with v2.0. The environment's token (cfg.TokenEnv) wins over it.
type TokenStore struct {
	path  string
	mu    sync.Mutex
	token string
	stamp statefile.Stamp
}

// OpenTokenStore reads the token file at path. No file, or no folder for
// it, is no token; a file that is not JSON is an error.
func OpenTokenStore(path string) (*TokenStore, error) {
	t := &TokenStore{path: path}
	if err := t.load(); err != nil {
		return nil, err
	}
	return t, nil
}

// load reads the file, its time and size taken from the bytes it read
// (statefile.Read). Caller holds mu, or is OpenTokenStore. On an error the
// token and stamp stay: the next Get tries again.
func (t *TokenStore) load() error {
	data, stamp, err := statefile.Read(t.path)
	if errors.Is(err, fs.ErrNotExist) {
		t.token, t.stamp = "", statefile.Stamp{}
		return nil
	}
	if err != nil {
		return err
	}
	var tf struct {
		Token string `json:"token"`
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &tf); err != nil {
			return fmt.Errorf("parse gitsync token file: %w", err)
		}
	}
	t.token, t.stamp = tf.Token, stamp
	return nil
}

// Get returns the current token, or "" when there is none.
func (t *TokenStore) Get() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if changed, gone := statefile.Check(t.path, t.stamp); gone {
		t.token, t.stamp = "", statefile.Stamp{}
	} else if changed {
		_ = t.load()
	}
	return t.token
}
