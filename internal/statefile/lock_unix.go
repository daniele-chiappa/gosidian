//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package statefile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockWait is how long Lock waits for another holder. A variable for the
// tests.
var lockWait = 10 * time.Second

// Lock takes the lock of the state file at path, among processes and within
// this one, and returns what releases it: the CLI and the server that both
// read the file, change it and replace it would each drop the other's
// change. It waits for the holder, up to lockWait and then ErrBusy: a
// stopped process must not stop the server's writes for good.
//
// The lock is on a file of its own beside it (path.lock), which stays: the
// file itself is replaced at every write, and a lock on it would be on the
// old one. It is empty and readable by all, so one a command run as root
// left does not shut the server out. A process that dies releases its lock.
// On a filesystem that has no locks there is none, as before.
func Lock(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	name := path + ".lock"
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o644)
	if errors.Is(err, fs.ErrPermission) {
		f, err = os.Open(name)
	}
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for pause := time.Millisecond; ; pause = min(2*pause, 20*time.Millisecond) {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return func() {
				// Not by the close alone: a child being started holds a
				// copy of the descriptor until its exec.
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.ENOTSUP), errors.Is(err, syscall.EOPNOTSUPP), errors.Is(err, syscall.ENOSYS),
			errors.Is(err, syscall.ENOLCK), errors.Is(err, syscall.EBADF):
			_ = f.Close()
			return func() {}, nil
		case !errors.Is(err, syscall.EWOULDBLOCK):
			_ = f.Close()
			return nil, &os.PathError{Op: "flock", Path: name, Err: err}
		case time.Now().After(deadline):
			_ = f.Close()
			return nil, fmt.Errorf("%s: %w", path, ErrBusy)
		}
		time.Sleep(pause)
	}
}
