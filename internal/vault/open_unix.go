//go:build unix

package vault

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// openNoWait opens a file to read without waiting on it: a named pipe
// opens at once instead of waiting for a writer. A regular file reads as
// with os.Open. A socket, which cannot be opened (ENXIO), is errNoFile.
func openNoWait(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ENXIO) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errNoFile}
	}
	return f, err
}
