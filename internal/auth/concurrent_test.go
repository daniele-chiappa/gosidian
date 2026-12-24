package auth

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
)

// Stores open on one file, as the CLI and the server have, keep each
// other's changes (BUG-176): a token revoked by one does not come back with
// the last use another one records.
func TestStore_ConcurrentRevokeAndTouch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no lock among processes there")
	}
	path := filepath.Join(t.TempDir(), "tokens.json")
	open := func() *Store {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const n = 40
	first := open()
	var gone, used []string
	for i := range n {
		for _, kind := range []string{"gone", "used"} {
			_, tok, err := first.Create(fmt.Sprintf("%s-%d", kind, i), nil, []string{ScopeRead}, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if kind == "gone" {
				gone = append(gone, tok.ID)
			} else {
				used = append(used, tok.ID)
			}
		}
	}
	cli, server := open(), open()
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, id := range gone {
			if err := cli.Revoke(id); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Go(func() {
		for _, id := range used {
			server.Touch(id)
		}
	})
	wg.Wait()
	for _, tok := range open().List() {
		if strings.HasPrefix(tok.Name, "gone") {
			t.Errorf("%s was revoked and is back", tok.Name)
		} else if tok.LastUsedAt.IsZero() {
			t.Errorf("%s lost its last use", tok.Name)
		}
	}
}

// A request that only reads does not wait for a process that holds the
// file's lock.
func TestStore_ReadsDoNotWaitForTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	plain, tok, err := s.Create("reader", nil, []string{ScopeRead}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	s.Touch(tok.ID)
	unlock, err := statefile.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	done := make(chan error, 1)
	go func() { _, err := s.Validate(plain); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Validate waits for the file's lock")
	}
}

func TestSpaTokens_ConcurrentStores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no lock among processes there")
	}
	path := filepath.Join(t.TempDir(), "spa_tokens.json")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			s, err := OpenSpaTokens(path)
			if err != nil {
				t.Error(err)
				return
			}
			for range 10 {
				if _, _, err := s.Create("u1", "test"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	s, err := OpenSpaTokens(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Count(); got != 40 {
		t.Errorf("%d sessions, want 40", got)
	}
}
