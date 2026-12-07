//go:build unix

package vault

import (
	"errors"
	"os"
	"syscall"
)

// syncDir brings a folder's entries to disk, so a name renamed or made in
// it survives a power cut. A filesystem that cannot sync a folder (EINVAL,
// ENOTSUP) has nothing to sync. A variable for the tests.
var syncDir = func(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}
