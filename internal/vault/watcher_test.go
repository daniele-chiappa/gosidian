package vault

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/index"
)

// TestWatcher_NewSubdirRace covers the race where a subdirectory and a file
// inside are created in rapid succession. Without the rescan-on-create the
// file's CREATE event is lost because the watch on the subdir wasn't active
// yet. The fix walks the new directory immediately after adding the watch.
func TestWatcher_NewSubdirRace(t *testing.T) {
	v := newTestVault(t)
	idx := openIndex(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, nil)
	}()

	// Give the watcher a moment to install its initial watches. This is a
	// readiness sleep, not a sleep-then-assert: the assertion below polls
	// with a 2s deadline. Watch exposes no "ready" signal to wait on
	// (BUG-032 survey); adding one for a test alone was judged not worth it.
	time.Sleep(150 * time.Millisecond)

	// Create dir + file in tight sequence — this is the race.
	subdir := filepath.Join(v.Root, "fresh")
	if err := os.Mkdir(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "note.md"), []byte("# hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Wait long enough for the debounce + index upsert.
	deadline := time.Now().Add(2 * time.Second)
	var found bool
	for time.Now().Before(deadline) {
		if n, _ := idx.Note("fresh/note.md"); n != nil {
			found = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done

	if !found {
		t.Errorf("watcher did not index fresh/note.md after subdir race")
	}
}

// A save renames a temporary file over the note (BUG-106): the watcher sees
// the note change, not the temporary file, and a state dir inside the vault
// stays out of the index (BUG-098).
func TestWatcher_SaveByRename(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/n.md", "# old")
	write(t, v.Root, "state/x.md", "# state")
	v.SetStateDir(filepath.Join(v.Root, "state"))
	idx := openIndex(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, nil)
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above

	if err := v.Save("p/n.md", []byte("---\ntitle: new\n---\n\nsaved whole")); err != nil {
		t.Fatal(err)
	}
	write(t, v.Root, "state/y.md", "# state")
	deadline := time.Now().Add(2 * time.Second)
	var title string
	for time.Now().Before(deadline) {
		if n, _ := idx.Note("p/n.md"); n != nil && n.Title == "new" {
			title = n.Title
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if title != "new" {
		t.Errorf("the watcher did not index the saved note")
	}
	for _, p := range []string{"state/x.md", "state/y.md"} {
		if n, _ := idx.Note(p); n != nil {
			t.Errorf("%s is indexed", p)
		}
	}
	if all, _ := idx.AllNotes(); len(all) != 1 {
		t.Errorf("index holds %d notes, want only p/n.md", len(all))
	}
}

// A node_modules created while the server runs is not indexed, nor is a
// hidden folder (BUG-115, S5-9); a folder moved out of the vault takes its
// notes out of the index (S5-15).
func TestWatcher_SkippedFoldersAndRemovedFolders(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/keep.md", "# keep")
	write(t, v.Root, "p/sub/a.md", "# a")
	idx := openIndex(t)
	if err := v.ScanInto(idx); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, nil)
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above

	staged := filepath.Join(t.TempDir(), "node_modules")
	write(t, staged, "pkg/README.md", "# readme")
	if err := os.Rename(staged, filepath.Join(v.Root, "p", "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(v.Root, "p", "sub"), filepath.Join(t.TempDir(), "sub")); err != nil {
		t.Fatal(err)
	}
	write(t, v.Root, "p/new.md", "# new") // the last event, a sign the others were handled
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n, _ := idx.Note("p/new.md"); n != nil {
			if gone, _ := idx.Note("p/sub/a.md"); gone == nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if n, _ := idx.Note("p/sub/a.md"); n != nil {
		t.Error("a note of a folder moved out is still indexed")
	}
	if n, _ := idx.Note("p/node_modules/pkg/README.md"); n != nil {
		t.Error("a node_modules created at run time was indexed")
	}
	if n, _ := idx.Note("p/keep.md"); n == nil {
		t.Error("an untouched note left the index")
	}
}

// A burst of removals is handled in full by at most watchWorkers goroutines
// at once: handled on the timers' goroutines, 14,792 attachments moved to
// the trash together ran as many index queries at the same time (BUG-123).
func TestWatcher_BurstHandledByBoundedWorkers(t *testing.T) {
	v := newTestVault(t)
	const notes = 300
	for n := range notes {
		write(t, v.Root, fmt.Sprintf("p/n%03d.md", n), "# n")
	}
	idx := openIndex(t)
	if err := v.ScanInto(idx); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var running, peak atomic.Int64
	onChange := func(string) {
		if r := running.Add(1); r > peak.Load() {
			peak.Store(r)
		}
		time.Sleep(2 * time.Millisecond) // long enough for handlers to overlap
		running.Add(-1)
	}
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, onChange)
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above

	for n := range notes {
		if err := os.Remove(filepath.Join(v.Root, "p", fmt.Sprintf("n%03d.md", n))); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if all, _ := idx.AllNotes(); len(all) == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if all, _ := idx.AllNotes(); len(all) != 0 {
		t.Errorf("%d removed notes still indexed", len(all))
	}
	if p := peak.Load(); p > watchWorkers {
		t.Errorf("%d paths handled at once, want at most %d", p, watchWorkers)
	}
}

// onChange gets the path that changed, so the event it sends reaches the
// readers of that project: it got nothing, and only the owner saw changes
// made on disk (IMP-160, S2-9).
func TestWatcher_OnChangeGetsThePath(t *testing.T) {
	v := newTestVault(t)
	idx := openIndex(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 8)
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, func(rel string) { got <- rel })
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above
	if err := os.MkdirAll(filepath.Join(v.Root, "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(v.Root, "proj", "n.md"), []byte("# n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case rel := <-got:
		if rel != "proj/n.md" {
			t.Errorf("onChange(%q), want proj/n.md", rel)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no onChange")
	}
	cancel()
	<-done
}

// The watcher drops the tree's list of bases and canvases and tells the
// tree, for a canvas written on disk, a folder moved in with one and a
// folder holding one moved out (IMP-249 point 2): the kept list never
// waits for its age where the watcher sees the change.
func TestWatcher_BasesAndCanvases(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/n.md", "# n")
	write(t, v.Root, "p/old/a.canvas", "{}")
	idx := openIndex(t)
	if err := v.ScanInto(idx); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 32)
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, func(rel string) { got <- rel })
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above
	list := func() []string {
		all, err := v.ListBasesAndCanvases("")
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	// wait waits for onChange(rel), then for the list to be want.
	wait := func(rel string, want ...string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case r := <-got:
				if r != rel {
					continue
				}
				if l := list(); !slices.Equal(l, want) {
					t.Errorf("after %s: %v, want %v", rel, l, want)
				}
				return
			case <-deadline:
				t.Fatalf("no onChange(%s); the list is %v", rel, list())
			}
		}
	}
	if l := list(); !slices.Equal(l, []string{"p/old/a.canvas"}) {
		t.Fatalf("before: %v", l)
	}
	write(t, v.Root, "p/b.base", "views: []\n")
	wait("p/b.base", "p/b.base", "p/old/a.canvas")

	staged := filepath.Join(t.TempDir(), "in")
	write(t, staged, "c.canvas", "{}")
	if err := os.Rename(staged, filepath.Join(v.Root, "p", "in")); err != nil {
		t.Fatal(err)
	}
	wait("p/in/c.canvas", "p/b.base", "p/in/c.canvas", "p/old/a.canvas")

	if err := os.Rename(filepath.Join(v.Root, "p", "old"), filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	wait("p/old", "p/b.base", "p/in/c.canvas")
	cancel()
	<-done
}

// The watcher leaves alone a note the index already holds as it is on disk,
// as after a write through the server, and only stores its new mtime
// (IMP-185). Upserting the same content again would fire notes_hash_guard
// and clear the hash, so a hash that stays proves the skip. An edit from
// outside is still indexed.
func TestWatcher_SkipsWhatTheIndexHolds(t *testing.T) {
	v := newTestVault(t)
	idx := openIndex(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 8)
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, func(rel string) { got <- rel })
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above
	if err := os.MkdirAll(filepath.Join(v.Root, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	waitChange := func() {
		t.Helper()
		select {
		case rel := <-got:
			if rel != "p/n.md" {
				t.Fatalf("onChange(%q), want p/n.md", rel)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no onChange")
		}
	}
	doc := func(body string) index.NoteDoc {
		return index.NoteDoc{Path: "p/n.md", Title: titleFromPath("p/n.md"), Body: body}
	}

	// Indexed first, so the watcher cannot get there before the upsert.
	if err := idx.Upsert(doc("# n\n\nbody")); err != nil {
		t.Fatal(err)
	}
	write(t, v.Root, "p/n.md", "# n\n\nbody")
	waitChange()
	st, ok, err := idx.StampOf("p/n.md")
	if err != nil || !ok {
		t.Fatalf("StampOf: %v, indexed %v", err, ok)
	}
	if st.Hash == "" {
		t.Error("the watcher indexed p/n.md again: notes_hash_guard cleared its hash")
	}
	info, err := os.Stat(filepath.Join(v.Root, "p", "n.md"))
	if err != nil {
		t.Fatal(err)
	}
	if st.ModTime != info.ModTime().Unix() || st.Size != info.Size() {
		t.Errorf("stamp mtime %d size %d, want the file's %d %d", st.ModTime, st.Size, info.ModTime().Unix(), info.Size())
	}

	write(t, v.Root, "p/n.md", "# n\n\nedited outside")
	waitChange()
	st, _, _ = idx.StampOf("p/n.md")
	if want := index.ContentHash(doc("# n\n\nedited outside")); st.Hash != want {
		t.Errorf("after an outside edit hash %q, want %q", st.Hash, want)
	}
	cancel()
	<-done
}

// A folder renamed in its case alone: the event of the old name finds it
// gone and dropped the notes under it from the index, and the renamed ones
// with them, the index's LIKE ignoring case.
func TestWatcher_FolderRenamedInCase(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/docs/a.md", "# a")
	idx := openIndex(t)
	if err := v.ScanInto(idx); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- v.Watch(ctx, idx, nil)
	}()
	time.Sleep(150 * time.Millisecond) // readiness, as above
	if err := os.Rename(filepath.Join(v.Root, "p", "docs"), filepath.Join(v.Root, "p", "Docs")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n, _ := idx.Note("p/Docs/a.md"); n != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // past the old name's 100 ms
	cancel()
	<-done
	if n, _ := idx.Note("p/Docs/a.md"); n == nil {
		t.Error("the note of the renamed folder left the index")
	}
	if n, _ := idx.Note("p/docs/a.md"); n != nil {
		t.Error("the note under the old name is still indexed")
	}
}
