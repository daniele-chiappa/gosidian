package webauth

import (
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// Stores open on one file, as the CLI and the server have, keep each
// other's changes (BUG-176).
func TestStore_ConcurrentStores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no lock among processes there")
	}
	path := filepath.Join(t.TempDir(), "auth.json")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			s, err := Open(path)
			if err != nil {
				t.Error(err)
				return
			}
			for range 10 {
				if err := invite(s); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s.ListInvites()); got != 40 {
		t.Errorf("%d invites, want 40", got)
	}
}

func invite(s *Store) error {
	_, err := s.CreateInvite("owner", time.Hour)
	return err
}
