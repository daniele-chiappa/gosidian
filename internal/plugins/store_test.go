package plugins

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

const storeHelperEnv = "GOSIDIAN_TEST_STORE_HELPER"

// TestStoreHelper is the other process of TestStore_ConcurrentProcesses: it
// accepts ten plugins, one write each.
func TestStoreHelper(t *testing.T) {
	path := os.Getenv(storeHelperEnv)
	if path == "" {
		t.Skip("run by TestStore_ConcurrentProcesses")
	}
	s := newStore(path)
	for i := range 10 {
		if err := s.set(fmt.Sprintf("%s-%d", os.Getenv("NAME"), i), &Accepted{SHA: "x"}); err != nil {
			t.Fatal(err)
		}
	}
}

// Processes that accept different plugins at the same time keep each
// other's (BUG-174): every one is in the file at the end.
func TestStore_ConcurrentProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no lock among processes there")
	}
	path := filepath.Join(t.TempDir(), FileName)
	const procs = 6
	var wg sync.WaitGroup
	for p := range procs {
		wg.Go(func() {
			c := exec.Command(os.Args[0], "-test.run=^TestStoreHelper$")
			c.Env = append(os.Environ(), storeHelperEnv+"="+path, fmt.Sprintf("NAME=p%d", p))
			if out, err := c.CombinedOutput(); err != nil {
				t.Errorf("process %d: %v\n%s", p, err, out)
			}
		})
	}
	wg.Wait()
	got, err := newStore(path).all()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != procs*10 {
		t.Errorf("%d plugins accepted, want %d", len(got), procs*10)
	}
}
