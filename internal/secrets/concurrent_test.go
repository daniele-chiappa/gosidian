package secrets

import (
	"bytes"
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
	path := filepath.Join(t.TempDir(), FileName)
	key := bytes.Repeat([]byte{7}, 32)
	var wg sync.WaitGroup
	for p := range 4 {
		wg.Go(func() {
			s, err := Open(path, key)
			if err != nil {
				t.Error(err)
				return
			}
			for i := range 10 {
				if err := s.Set(fmt.Sprintf("s%d-%d", p, i), "value"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	s, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 40 {
		t.Errorf("%d secrets, want 40", len(list))
	}
}
