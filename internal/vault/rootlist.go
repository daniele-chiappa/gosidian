package vault

import (
	"io/fs"
	"os"
	"sync"
	"time"
)

// readDir is os.ReadDir; the tests count the reads of the root.
var readDir = os.ReadDir

// rootRacy is how old the root's mtime must be for its listing to be kept:
// the kernel stamps a directory with a coarse clock, so two changes a few
// milliseconds apart can leave the same mtime, and a listing read between
// them would look current.
const rootRacy = 2 * time.Second

// rootListing keeps the listing of the vault root with the root's mtime
// when it was read (IMP-250, point 5). A project made, renamed or deleted,
// by gosidian or from outside, changes the mtime: no watcher has to say so.
type rootListing struct {
	mu      sync.Mutex
	mtime   time.Time
	entries []fs.DirEntry
}

// readRoot is os.ReadDir of the vault root, from the kept listing while the
// root's mtime is the one it was read at: one stat instead of a read (with
// 20 projects, 20 µs at every MCP request of a member's token with no
// project list). The entries are shared: the callers only read them.
func (v *Vault) readRoot() ([]fs.DirEntry, error) {
	st, err := os.Stat(v.Root)
	if err != nil {
		return nil, err
	}
	mtime := st.ModTime()
	v.root.mu.Lock()
	if v.root.entries != nil && v.root.mtime.Equal(mtime) {
		entries := v.root.entries
		v.root.mu.Unlock()
		return entries, nil
	}
	v.root.mu.Unlock()
	// Read after the stat: a change in between gives a listing newer than
	// mtime, which the next stat finds changed, never an older one.
	entries, err := readDir(v.Root)
	if err != nil {
		return nil, err
	}
	if time.Since(mtime) > rootRacy {
		v.root.mu.Lock()
		v.root.mtime, v.root.entries = mtime, entries
		v.root.mu.Unlock()
	}
	return entries, nil
}
