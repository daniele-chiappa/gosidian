// Package statefile reads and replaces the JSON files of the state
// directory (MCP tokens, web sessions, accounts, projects, the push token,
// the automations' memory), and tells a store when the file on disk is no
// longer the one it holds. The CLI changes some of them while the server
// runs (a token revoked, an account disabled), so a store checks before it
// answers.
package statefile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrBusy refuses a change to a file another process has kept locked all
// the time Lock waits.
var ErrBusy = errors.New("another process is changing the file")

// Stamp is the version of a file a store holds: the file itself and its
// modification time, as they were for the bytes it read or wrote. The zero
// Stamp is no file.
type Stamp struct {
	info os.FileInfo
}

// IsZero reports whether the stamp is of no file.
func (s Stamp) IsZero() bool { return s.info == nil }

// Read reads the file at path and stamps those same bytes. The stat is of
// the open file: a stat after the read could pair a newer file's time with
// the older bytes, and the store would never read the newer ones.
func Read(path string) ([]byte, Stamp, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Stamp{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, Stamp{}, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, Stamp{}, err
	}
	return data, Stamp{st}, nil
}

// Check stats the file at path against the stamp. changed: it is another
// file (every writer replaces it with a rename, Write), or it has another
// modification time or size; gone: there is no file. A time alone missed a
// write landing in the same tick as the store's own, on a coarse clock; the
// size catches an edit in place that a read caught halfway, in the same
// tick. Any other stat error is neither.
func Check(path string, s Stamp) (changed, gone bool) {
	st, err := os.Stat(path)
	if err != nil {
		return false, errors.Is(err, fs.ErrNotExist)
	}
	return s.info == nil || !os.SameFile(s.info, st) || !st.ModTime().Equal(s.info.ModTime()) || st.Size() != s.info.Size(), false
}

// Write replaces the file at path with data, with mode perm, making its
// folder first: a temporary file of its own beside it, renamed over it, so
// a reader sees the old file or the new one and two writers (the server
// and the CLI) never write the same temporary file. The stamp is the new
// file's.
func Write(path string, data []byte, perm os.FileMode) (Stamp, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Stamp{}, err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return Stamp{}, err
	}
	tmp := f.Name()
	st, err := writeAndStat(f, data, perm)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return Stamp{}, err
	}
	return Stamp{st}, nil
}

// writeAndStat writes data to f with mode perm, stats it and closes it.
func writeAndStat(f *os.File, data []byte, perm os.FileMode) (os.FileInfo, error) {
	_, err := f.Write(data)
	if err == nil {
		err = f.Chmod(perm)
	}
	var st os.FileInfo
	if err == nil {
		st, err = f.Stat()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return st, err
}
