package vault

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestParseDurability(t *testing.T) {
	for in, want := range map[string]Durability{"": DurableBatch, "batch": DurableBatch, "always": DurableAlways, "none": DurableNone} {
		got, err := ParseDurability(in)
		if err != nil || got != want {
			t.Errorf("ParseDurability(%q) = %v, %v; want %v", in, got, err, want)
		}
		if in != "" && got.String() != in {
			t.Errorf("%v.String() = %q, want %q", got, got.String(), in)
		}
	}
	if _, err := ParseDurability("sometimes"); err == nil {
		t.Error("ParseDurability(sometimes): no error")
	}
}

// With durability batch the writes of a batch wait for SyncBatch, which
// brings them to disk together; a write on its own is synced as always
// (IMP-185). With always and none nothing waits for a SyncBatch.
func TestDurability_BatchWaitsForSyncBatch(t *testing.T) {
	allowed := map[string]bool{".png": true}
	pending := func(v *Vault) int {
		v.batch.mu.Lock()
		defer v.batch.mu.Unlock()
		return len(v.batch.dirs)
	}

	v := newTestVault(t)
	if err := v.Save("p/single.md", []byte("# one")); err != nil {
		t.Fatal(err)
	}
	if n := pending(v); n != 0 {
		t.Fatalf("a write on its own waits for SyncBatch: %d folders", n)
	}
	if err := v.SaveBatched("p/a/n.md", []byte("# a")); err != nil {
		t.Fatal(err)
	}
	if err := v.SaveAttachmentBatched("p/attachments/x.png", []byte("png"), allowed); err != nil {
		t.Fatal(err)
	}
	if canSyncFS {
		if n := pending(v); n != 2 {
			t.Fatalf("%d folders wait for SyncBatch, want 2", n)
		}
	}
	if err := v.SyncBatch(); err != nil {
		t.Fatal(err)
	}
	if n := pending(v); n != 0 {
		t.Fatalf("after SyncBatch %d folders still wait", n)
	}
	for _, rel := range []string{"p/a/n.md", "p/attachments/x.png"} {
		if _, err := os.Stat(filepath.Join(v.Root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}

	// A folder gone before SyncBatch is skipped.
	if err := v.SaveBatched("p/gone/n.md", []byte("# g")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(v.Root, "p", "gone")); err != nil {
		t.Fatal(err)
	}
	if err := v.SyncBatch(); err != nil {
		t.Fatalf("SyncBatch after a folder went: %v", err)
	}

	for _, d := range []Durability{DurableAlways, DurableNone} {
		v := newTestVault(t)
		v.SetDurability(d)
		if err := v.SaveBatched("p/n.md", []byte("# n")); err != nil {
			t.Fatal(err)
		}
		if n := pending(v); n != 0 {
			t.Errorf("durability %v: %d folders wait for SyncBatch", d, n)
		}
	}
}

// A write synced on its own syncs the folder it renamed its file into, and
// the folders above each one it made: the file's bytes were on disk, but a
// power cut before the filesystem committed the rename could lose a new
// note or bring back the one before (IMP-258). A write left to SyncBatch,
// or with durability none, syncs no folder.
func TestDurability_SyncedWriteSyncsItsFolders(t *testing.T) {
	var synced []string
	orig := syncDir
	syncDir = func(dir string) error {
		synced = append(synced, dir)
		return orig(dir)
	}
	t.Cleanup(func() { syncDir = orig })

	v := newTestVault(t)
	write(t, v.Root, "p/old.md", "# old")
	abs := func(rel string) string { return filepath.Join(v.Root, filepath.FromSlash(rel)) }
	check := func(what string, want ...string) {
		t.Helper()
		slices.Sort(synced)
		slices.Sort(want)
		if !slices.Equal(synced, want) {
			t.Errorf("%s synced %q, want %q", what, synced, want)
		}
		synced = nil
	}

	if err := v.Save("p/new.md", []byte("# new")); err != nil {
		t.Fatal(err)
	}
	check("a note in a folder there", abs("p"))
	if err := v.Save("p/x/y/deep.md", []byte("# deep")); err != nil {
		t.Fatal(err)
	}
	check("a note in two new folders", abs("p"), abs("p/x"), abs("p/x/y"))
	if err := v.SaveAttachment("p/attachments/a.png", []byte("png"), map[string]bool{".png": true}); err != nil {
		t.Fatal(err)
	}
	check("an attachment", abs("p"), abs("p/attachments"))

	if err := v.SaveBatched("p/z/b.md", []byte("# b")); err != nil {
		t.Fatal(err)
	}
	if canSyncFS {
		check("a write of a batch")
	}
	synced = nil
	v.SetDurability(DurableNone)
	if err := v.Save("p/w/none.md", []byte("# none")); err != nil {
		t.Fatal(err)
	}
	check("a write with durability none")
}

// A folder's sync that fails comes after the file is in place: the write
// has happened, so it succeeds, and the failure goes to the log. It failed,
// and its callers skipped the index, the audit and the cache of a note that
// had changed; a folder gone meanwhile (ENOENT) wrote the note again, which
// could bring back one removed at that moment.
func TestDurability_AFolderSyncThatFailsLeavesTheWriteDone(t *testing.T) {
	orig := syncDir
	t.Cleanup(func() { syncDir = orig })
	v := newTestVault(t)
	write(t, v.Root, "p/n.md", "# old")
	abs := filepath.Join(v.Root, "p", "n.md")

	syncDir = func(string) error { return syscall.EIO }
	if err := v.Save("p/n.md", []byte("# new")); err != nil {
		t.Errorf("Save with a folder sync failing: %v", err)
	}
	if b, _ := os.ReadFile(abs); string(b) != "# new" {
		t.Errorf("note %q, want # new", b)
	}

	syncDir = func(string) error {
		_ = os.Remove(abs) // removed by another request meanwhile
		return &os.PathError{Op: "open", Path: filepath.Dir(abs), Err: syscall.ENOENT}
	}
	if err := v.Save("p/n.md", []byte("# again")); err != nil {
		t.Errorf("Save with the folder gone: %v", err)
	}
	if _, err := os.Stat(abs); !os.IsNotExist(err) {
		t.Errorf("the note was written again after its folder sync: %v", err)
	}
}

// The log line of a folder sync that fails quotes the note's path: a name
// with a line end does not write a second line into the server's log.
func TestDurability_AFolderSyncThatFailsLogsOneLine(t *testing.T) {
	orig, out := syncDir, log.Writer()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { syncDir = orig; log.SetOutput(out) })
	v := newTestVault(t)
	syncDir = func(string) error { return syscall.EIO }
	if err := v.Save("p/a\nvault: forged.md", []byte("# a")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := buf.String()
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if !strings.Contains(line, `a\nvault: forged.md" is written, but its folder is not synced`) {
			t.Errorf("log line %q, want the path quoted, in one line", line)
		}
	}
}
