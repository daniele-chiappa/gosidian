package projects

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// Stores open on one file, as the CLI and the server have, keep each
// other's changes (BUG-176).
func TestStore_ConcurrentStores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no lock among processes there")
	}
	path := filepath.Join(t.TempDir(), "projects.json")
	var wg sync.WaitGroup
	for p := range 4 {
		wg.Go(func() {
			s, err := Open(path)
			if err != nil {
				t.Error(err)
				return
			}
			for i := range 10 {
				if err := s.SetMember("alpha", fmt.Sprintf("u%d-%d", p, i), LevelRead); err != nil {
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
	if got := s.MembersCount("alpha"); got != 40 {
		t.Errorf("%d members, want 40", got)
	}
}
