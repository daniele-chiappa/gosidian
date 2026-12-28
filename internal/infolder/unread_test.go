package infolder

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/vault"
)

// breakReads makes the reads of the paths in bad fail with their error, as a
// disk does: the tests may run as root, whom no permission stops.
func (f *fixture) breakReads(bad map[string]error) {
	open := f.s.open
	f.s.open = func(p string) (io.ReadCloser, error) {
		if err := bad[p]; err != nil {
			return nil, &fs.PathError{Op: "open", Path: filepath.Join(f.v.Root, p), Err: err}
		}
		return open(p)
	}
}

func (f *fixture) file(t *testing.T, p string) File {
	t.Helper()
	r, err := f.s.store.File("p", p)
	if err != nil {
		t.Fatal(p, err)
	}
	return r
}

// quiet lets the quiet time pass, and scans.
func (f *fixture) quiet(t *testing.T) {
	t.Helper()
	f.now = f.now.Add(61 * time.Second)
	f.scan(t)
}

// A file that cannot be read says why, and its batch closes without it,
// naming it. Once it reads it is new, in a batch of its own.
func TestUnread_TheBatchClosesWithoutIt(t *testing.T) {
	f := newFixture(t)
	bad := map[string]error{"p/IN/a/locked.pdf": syscall.EACCES}
	f.breakReads(bad)
	f.write(t, "p/IN/a/x.pdf", "x")
	f.write(t, "p/IN/a/locked.pdf", "locked")
	f.scan(t)
	r := f.file(t, "p/IN/a/locked.pdf")
	if r.Status != StatusError || r.Error != "permission denied" || r.SHA256 != "" {
		t.Fatalf("%+v", r)
	}
	f.quiet(t)
	batches, files := f.sink.take()
	if len(batches) != 1 || len(files[0]) != 1 || files[0][0].Path != "p/IN/a/x.pdf" || batches[0].Files != 1 || batches[0].Bytes != 1 {
		t.Fatalf("%+v %v", batches, files)
	}
	if l := batches[0].LeftOut; len(l) != 1 || l[0] != (LeftOut{Path: "p/IN/a/locked.pdf", Error: "permission denied"}) {
		t.Fatalf("left out: %+v", l)
	}
	f.quiet(t)
	if got := f.told(); got != "" {
		t.Fatalf("told %s", got)
	}
	delete(bad, "p/IN/a/locked.pdf")
	f.scan(t)
	if r := f.file(t, "p/IN/a/locked.pdf"); r.Status != StatusNew || r.Error != "" || r.SHA256 != sha("locked") || r.Batch == batches[0].ID {
		t.Fatalf("once it reads: %+v", r)
	}
	f.quiet(t)
	if got := f.told(); got != "[a p/IN/a/locked.pdf]" {
		t.Fatalf("told %s", got)
	}
}

// A batch of files none of which reads starts nothing; one readable before
// the batch closes stays in it.
func TestUnread_AloneAndInTime(t *testing.T) {
	f := newFixture(t)
	bad := map[string]error{"p/IN/a/1.pdf": syscall.EIO, "p/IN/b/2.pdf": syscall.EIO}
	f.breakReads(bad)
	f.write(t, "p/IN/a/1.pdf", "1")
	f.write(t, "p/IN/b/2.pdf", "2")
	f.scan(t)
	if r := f.file(t, "p/IN/a/1.pdf"); r.Error != "input/output error" {
		t.Fatalf("%+v", r)
	}
	delete(bad, "p/IN/b/2.pdf")
	f.now = f.now.Add(30 * time.Second)
	f.scan(t)
	f.quiet(t)
	f.quiet(t)
	if got := f.told(); got != "[b p/IN/b/2.pdf]" {
		t.Fatalf("told %s", got)
	}
}

// A file set aside while it could not be read stays set aside.
func TestUnread_AChosenStatusStays(t *testing.T) {
	f := newFixture(t)
	bad := map[string]error{"p/IN/a/1.pdf": syscall.EACCES}
	f.breakReads(bad)
	f.write(t, "p/IN/a/1.pdf", "1")
	f.scan(t)
	if err := f.s.SetStatus("p", []string{"p/IN/a/1.pdf"}, StatusIgnored, ""); err != nil {
		t.Fatal(err)
	}
	f.quiet(t)
	delete(bad, "p/IN/a/1.pdf")
	f.scan(t)
	f.quiet(t)
	if r := f.file(t, "p/IN/a/1.pdf"); r.Status != StatusIgnored || r.Error != "" || r.SHA256 == "" {
		t.Fatalf("%+v", r)
	}
	if got := f.told(); got != "" {
		t.Fatalf("told %s", got)
	}
}

// A file that goes as it is read, and a server out of file handles, are no
// error of the file.
func TestUnread_NotTheFilesFault(t *testing.T) {
	for _, err := range []error{fs.ErrNotExist, syscall.ENOTDIR, syscall.EMFILE, vault.ErrNotIN} {
		f := newFixture(t)
		f.breakReads(map[string]error{"p/IN/a/1.pdf": err})
		f.write(t, "p/IN/a/1.pdf", "1")
		f.scan(t)
		if r := f.file(t, "p/IN/a/1.pdf"); r.Status != StatusNew || r.Error != "" {
			t.Errorf("%v: %+v", err, r)
		}
	}
}

// slowDisk is a file whose read takes a while, then fails.
type slowDisk struct{ took time.Duration }

func (d slowDisk) Read([]byte) (int, error) { time.Sleep(d.took); return 0, syscall.EIO }
func (slowDisk) Close() error               { return nil }

// A read that failed after a while is not tried at every scan.
func TestUnread_ASlowReadWaits(t *testing.T) {
	f := newFixture(t)
	f.s.opts.Every = 100 * time.Millisecond
	tries := 0
	f.s.open = func(string) (io.ReadCloser, error) { tries++; return slowDisk{20 * time.Millisecond}, nil }
	f.write(t, "p/IN/a/1.pdf", "1")
	f.scan(t)
	f.scan(t)
	if tries != 1 {
		t.Fatalf("%d tries at once", tries)
	}
	f.now = f.now.Add(time.Minute)
	f.scan(t)
	if tries != 2 {
		t.Fatalf("%d tries a minute later", tries)
	}
}

// A folder that cannot be listed shows as a row that says so; the files
// known in it stay, and the rest of the IN folder goes on.
func TestUnread_AFolder(t *testing.T) {
	f := newFixture(t)
	f.write(t, "p/IN/a/sub/known.pdf", "k")
	f.scan(t)
	f.quiet(t)
	f.sink.take()
	walk, broken := f.s.walk, true
	f.s.walk = func(rel string, fn func(vault.INEntry) error, failed func(vault.INEntry, error) error) error {
		return walk(rel, func(e vault.INEntry) error {
			if broken && strings.HasPrefix(e.Path, "p/IN/a/sub/") {
				return failed(vault.INEntry{Path: "p/IN/a/sub", Dir: true, Size: -1}, &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES})
			}
			return fn(e)
		}, failed)
	}
	f.write(t, "p/IN/a/sub/later.pdf", "l")
	f.write(t, "p/IN/b/x.pdf", "x")
	f.scan(t)
	f.quiet(t)
	if got := f.told(); got != "[b p/IN/b/x.pdf]" {
		t.Fatalf("told %s", got)
	}
	if r := f.file(t, "p/IN/a/sub"); r.Status != StatusError || r.Error != "folder: permission denied" || r.Size != -1 || r.Dir != "a" {
		t.Fatalf("%+v", r)
	}
	if r := f.file(t, "p/IN/a/sub/known.pdf"); r.SHA256 != sha("k") {
		t.Fatalf("%+v", r)
	}
	broken = false
	f.scan(t)
	f.quiet(t)
	if got := f.told(); got != "[a p/IN/a/sub/later.pdf]" {
		t.Fatalf("told %s", got)
	}
	if _, err := f.s.store.File("p", "p/IN/a/sub"); !errors.Is(err, ErrNotFound) {
		t.Fatal("the folder's row is still there:", err)
	}
}

// The same with the disk's permissions, for who is not root.
func TestUnread_Permissions(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	f := newFixture(t)
	f.write(t, "p/IN/a/x.pdf", "x")
	f.write(t, "p/IN/a/locked.pdf", "locked")
	f.write(t, "p/IN/shut/in.pdf", "in")
	f.write(t, "p/IN/nox/in.pdf", "in")
	abs := func(p string) string { return filepath.Join(f.v.Root, filepath.FromSlash(p)) }
	chmod := func(p string, m os.FileMode) {
		t.Helper()
		if err := os.Chmod(abs(p), m); err != nil {
			t.Fatal(err)
		}
	}
	chmod("p/IN/a/locked.pdf", 0)
	chmod("p/IN/shut", 0)
	chmod("p/IN/nox", 0o600) // its names can be listed, not its files
	t.Cleanup(func() { os.Chmod(abs("p/IN/shut"), 0o755); os.Chmod(abs("p/IN/nox"), 0o755) })
	f.scan(t)
	f.quiet(t)
	if got := f.told(); got != "[a p/IN/a/x.pdf]" {
		t.Fatalf("told %s", got)
	}
	for p, want := range map[string]string{"p/IN/a/locked.pdf": "permission denied", "p/IN/shut": "folder: permission denied", "p/IN/nox/in.pdf": "permission denied"} {
		if r := f.file(t, p); r.Error != want || r.Status != StatusError {
			t.Errorf("%s: %+v", p, r)
		}
	}
	chmod("p/IN/a/locked.pdf", 0o644)
	chmod("p/IN/shut", 0o755)
	chmod("p/IN/nox", 0o755)
	f.scan(t)
	f.quiet(t)
	page, err := f.s.store.List("p", Query{})
	if err != nil || len(page.Files) != 4 {
		t.Fatal(page, err)
	}
	for _, r := range page.Files {
		if r.Status != StatusNew || r.Error != "" || r.SHA256 == "" {
			t.Errorf("%+v", r)
		}
	}
	if b, _ := f.sink.take(); len(b) != 3 {
		t.Errorf("%d batches told, want one of each folder", len(b))
	}
}
