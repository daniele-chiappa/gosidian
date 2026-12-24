//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLock(t *testing.T) {
	defer func(d time.Duration) { lockWait = d }(lockWait)
	lockWait = 50 * time.Millisecond
	path := filepath.Join(t.TempDir(), "state", "tokens.json")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal("a folder that is not there yet:", err)
	}
	if _, err := Lock(path); !errors.Is(err, ErrBusy) {
		t.Errorf("a second holder: %v, want ErrBusy", err)
	}
	lockWait = 10 * time.Second
	time.AfterFunc(30*time.Millisecond, unlock)
	again, err := Lock(path)
	if err != nil {
		t.Fatal("after the release:", err)
	}
	again()
	// A lock file this process may only read, as one root made, still locks.
	if err := os.Chmod(path+".lock", 0o444); err != nil {
		t.Fatal(err)
	}
	unlock, err = Lock(path)
	if err != nil {
		t.Fatal("a lock file only readable:", err)
	}
	unlock()
}
