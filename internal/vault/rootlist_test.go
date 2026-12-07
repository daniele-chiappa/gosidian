package vault

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The listing of the vault root is kept while the root's mtime stays
// (IMP-250, point 5): the MCP check of a member's token with no project
// list read the root at every request, 20 µs with 20 projects, 110 with
// 200. A project made, renamed or deleted, from outside too, changes the
// mtime, and the next call reads the root again; a listing whose mtime is
// still within the clock's grain is not kept.
func TestProjectNames_RootListingKeptByItsMtime(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	setOld := func(ago time.Duration) {
		t.Helper()
		old := time.Now().Add(-ago)
		if err := os.Chtimes(root, old, old); err != nil {
			t.Fatal(err)
		}
	}
	setOld(time.Minute)
	v := New(root)
	reads := 0
	orig := readDir
	readDir = func(p string) ([]fs.DirEntry, error) {
		if p == root {
			reads++
		}
		return orig(p)
	}
	t.Cleanup(func() { readDir = orig })
	names := func(want ...string) {
		t.Helper()
		got, err := v.ProjectNames()
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("ProjectNames = %v %v, want %v", got, err, want)
		}
	}

	names("a", "b")
	names("a", "b")
	if reads != 1 {
		t.Errorf("two calls with the same mtime read the root %d times, want 1", reads)
	}

	// A project made from outside: the mtime is new, and too young to keep.
	if err := os.Mkdir(filepath.Join(root, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	names("a", "b", "c")
	names("a", "b", "c")
	if reads != 3 {
		t.Errorf("a young mtime: %d reads, want 3", reads)
	}

	// Renamed from outside, once the mtime is old enough to keep.
	setOld(30 * time.Second)
	names("a", "b", "c")
	if err := os.Rename(filepath.Join(root, "c"), filepath.Join(root, "d")); err != nil {
		t.Fatal(err)
	}
	names("a", "b", "d")
	setOld(20 * time.Second)
	names("a", "b", "d")
	if err := os.Remove(filepath.Join(root, "d")); err != nil {
		t.Fatal(err)
	}
	names("a", "b")
}

// skipTop decides as skipDir does for every folder of the root.
func TestSkipTop_AsSkipDir(t *testing.T) {
	root := t.TempDir()
	for _, stateRel := range []string{"", "state", "ops/state"} {
		v := New(root)
		v.stateRel = stateRel
		v.hasIN = func(string) bool { return true }
		for _, name := range []string{"notes", ".git", ".gosidian", "node_modules", "state", "ops", "IN", "statex"} {
			if got, want := v.skipTop(name), v.skipDir(root, filepath.Join(root, name)); got != want {
				t.Errorf("state %q, %q: skipTop %v, skipDir %v", stateRel, name, got, want)
			}
		}
	}
}

// staleEntry is a DirEntry whose Info is the one read with the listing, as
// os.ReadDir gives on a filesystem that reports no type (DT_UNKNOWN).
type staleEntry struct {
	fs.DirEntry
	info fs.FileInfo
}

func (e staleEntry) Info() (fs.FileInfo, error) { return e.info, nil }

// A project's date is read when asked, not from the kept listing, whose
// entries may hold the date of their read (from the review).
func TestProjects_DateNotFromTheKeptListing(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	orig := readDir
	readDir = func(p string) ([]fs.DirEntry, error) {
		entries, err := orig(p)
		for i, e := range entries {
			info, _ := e.Info()
			entries[i] = staleEntry{e, fakeInfo{info, old}}
		}
		return entries, err
	}
	t.Cleanup(func() { readDir = orig })
	ps, err := New(root).Projects()
	if err != nil || len(ps) != 1 {
		t.Fatal(ps, err)
	}
	st, _ := os.Stat(filepath.Join(root, "a"))
	if !ps[0].ModTime.Equal(st.ModTime()) {
		t.Errorf("date %s, want the folder's %s", ps[0].ModTime, st.ModTime())
	}
}

type fakeInfo struct {
	fs.FileInfo
	mod time.Time
}

func (f fakeInfo) ModTime() time.Time { return f.mod }
