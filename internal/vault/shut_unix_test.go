//go:build unix

package vault

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// shut closes rel to the user of the tests until they end.
func shut(t *testing.T, root, rel string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, st.Mode().Perm()) })
}

// A folder and a note closed to the server do not end the scan, which kept
// the server from starting (BUG-185), and what the index held of them stays,
// while a note removed elsewhere goes.
func TestVault_ScanGoesOnPastWhatItCannotRead(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/a.md", "# a")
	write(t, v.Root, "p/gone.md", "# gone")
	write(t, v.Root, "p/closed/b.md", "# b\n\nfindable\n")
	write(t, v.Root, "p/closed/sub/c.md", "# c")
	write(t, v.Root, "p/closed-not/d.md", "# d")
	write(t, v.Root, "p/note.md", "# note")
	write(t, v.Root, "q/new/e.md", "# e")
	idx := openIndex(t)
	if err := os.Rename(filepath.Join(v.Root, "q"), filepath.Join(v.Root, ".q")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Scan(idx); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(v.Root, ".q"), filepath.Join(v.Root, "q")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"p/gone.md", "p/closed-not/d.md"} {
		if err := os.Remove(filepath.Join(v.Root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, v.Root, "p/a.md", "# a, changed")
	shut(t, v.Root, "p/closed")
	shut(t, v.Root, "p/note.md")
	shut(t, v.Root, "q/new")

	st, err := v.Scan(idx)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if st.Notes != 1 || st.Reindexed != 1 || st.Dropped != 2 {
		t.Errorf("stats %+v, want 1 note, 1 re-indexed, 2 dropped", st)
	}
	var got []string
	for _, s := range st.Shut {
		if !errors.Is(s.Err, fs.ErrPermission) {
			t.Errorf("%s: %v, want a permission error", s.Path, s.Err)
		}
		got = append(got, s.Path)
	}
	if want := []string{"p/closed", "q/new", "p/note.md"}; !slices.Equal(got, want) {
		t.Errorf("shut %v, want %v", got, want)
	} else if st.Shut[0].Notes != 2 || st.Shut[1].Notes != 0 || st.Shut[2].Notes != 1 {
		t.Errorf("kept %+v, want 2, 0 and 1 notes", st.Shut)
	}
	for rel, want := range map[string]bool{"p/a.md": true, "p/closed/b.md": true, "p/closed/sub/c.md": true,
		"p/note.md": true, "p/gone.md": false, "p/closed-not/d.md": false, "q/new/e.md": false} {
		if n, _ := idx.Note(rel); (n != nil) != want {
			t.Errorf("%s indexed: %v, want %v", rel, n != nil, want)
		}
	}

	// Open again, the next scan reads it.
	for _, rel := range []string{"p/closed", "p/note.md", "q/new"} {
		if err := os.Chmod(filepath.Join(v.Root, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if st, err = v.Scan(idx); err != nil || st.Notes != 5 || st.Dropped != 0 || len(st.Shut) != 0 {
		t.Errorf("after they open: %+v, %v; want 5 notes, none dropped, none shut", st, err)
	}
}

// The vault itself closed is still an error: there is nothing to serve.
func TestVault_ScanOfAClosedVaultFails(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/a.md", "# a")
	idx := openIndex(t)
	shut(t, v.Root, ".")
	if _, err := v.Scan(idx); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("scan of a closed vault: %v, want a permission error", err)
	}
}

// What must know every file still fails on a closed folder: a mirror would
// take its notes for removed.
func TestVault_ProjectNotesFailsOnAClosedFolder(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/a.md", "# a")
	write(t, v.Root, "p/closed/b.md", "# b")
	shut(t, v.Root, "p/closed")
	if _, err := v.ProjectNotes("p"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("ProjectNotes: %v, want a permission error", err)
	}
}

// The tree keeps its bases, and a project the count of its notes, when a
// folder is closed: the list came empty, and the count stopped at it.
func TestVault_ListingsPassAClosedFolder(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/closed/b.md", "# b")
	write(t, v.Root, "p/z.md", "# z")
	write(t, v.Root, "p/z.base", "views: []\n")
	shut(t, v.Root, "p/closed")
	files, err := v.ListBasesAndCanvases("p")
	if err != nil || !slices.Equal(files, []string{"p/z.base"}) {
		t.Errorf("bases %v, %v; want p/z.base", files, err)
	}
	ps, err := v.Projects()
	if err != nil || len(ps) != 1 || ps[0].NoteCount != 1 {
		t.Errorf("projects %+v, %v; want p with 1 note", ps, err)
	}
}

// The watcher starts with a closed folder in the vault, which left the whole
// vault unwatched, and a note closed after it was indexed stays in the index.
func TestWatch_GoesOnPastWhatItCannotRead(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/closed/b.md", "# b")
	write(t, v.Root, "p/note.md", "# note")
	idx := openIndex(t)
	if _, err := v.Scan(idx); err != nil {
		t.Fatal(err)
	}
	shut(t, v.Root, "p/closed")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	changed := make(chan string, 16)
	go func() { ended <- v.Watch(ctx, idx, func(rel string) { changed <- rel }) }()

	// Closed before the rename that the watcher sees.
	tmp := filepath.Join(v.Root, ".note.tmp")
	if err := os.WriteFile(tmp, []byte("# note, closed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the watches are being set
	if err := os.Rename(tmp, filepath.Join(v.Root, "p", "note.md")); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for seen := false; !seen; {
		select {
		case err := <-ended:
			t.Fatalf("the watch ended: %v", err)
		case rel := <-changed:
			if rel == "p/note.md" {
				t.Error("the closed note is told as changed")
			}
			seen = rel == "p/z.md"
		case <-tick.C: // again and again, should the first come before the watch
			write(t, v.Root, "p/z.md", "# z "+time.Now().String())
		case <-deadline:
			t.Fatal("a new note is not seen")
		}
	}
	for _, rel := range []string{"p/note.md", "p/closed/b.md", "p/z.md"} {
		if n, _ := idx.Note(rel); n == nil {
			t.Errorf("%s is not in the index", rel)
		}
	}
}
