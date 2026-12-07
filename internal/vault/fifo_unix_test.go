//go:build unix

package vault

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// mkfifo makes a named pipe at rel and returns a func that unblocks a
// reader stuck opening it, by opening it for writing.
func mkfifo(t *testing.T, root, rel string) func() {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skip("no named pipes here:", err)
	}
	return func() {
		if f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	}
}

// within runs fn and fails the test if it has not returned in time, after
// unblock: a named pipe with no writer held its reader's open for ever.
func within(t *testing.T, what string, unblock func(), fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		unblock()
		<-done
		t.Fatalf("%s waited on a named pipe", what)
	}
}

// A named pipe called like a note is no note: the scan opened it, and the
// open waited for a writer that never came, so the server never started.
func TestVault_ScanSkipsANamedPipe(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/a.md", "# a")
	unblock := mkfifo(t, v.Root, "p/pipe.md")
	idx := openIndex(t)
	var st ScanStats
	var err error
	within(t, "the scan", unblock, func() { st, err = v.Scan(idx) })
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if st.Notes != 1 {
		t.Errorf("notes %d, want 1", st.Notes)
	}
	if n, _ := idx.Note("p/pipe.md"); n != nil {
		t.Error("the pipe is indexed")
	}
}

// A write over it, which reads the note it replaces first, does not wait
// either: there is no note there, so the write makes one, as anywhere a
// note is not.
func TestVault_SaveOverANamedPipeMakesANote(t *testing.T) {
	v := newTestVault(t)
	unblock := mkfifo(t, v.Root, "p/pipe.md")
	var err error
	within(t, "Save", unblock, func() { err = v.Save("p/pipe.md", []byte("# pipe\n")) })
	if err != nil {
		t.Fatalf("Save over a named pipe: %v", err)
	}
	st, err := os.Lstat(filepath.Join(v.Root, "p", "pipe.md"))
	if err != nil || !st.Mode().IsRegular() {
		t.Errorf("after Save: %v, %v; want a regular file", st, err)
	}
}

// A read of it, by a request or by the watcher, finds no note at once: a
// note not there, which the API answers with a 404, not a 500 that named
// the vault's path.
func TestVault_LoadOfANamedPipeFindsNoNote(t *testing.T) {
	v := newTestVault(t)
	unblock := mkfifo(t, v.Root, "p/pipe.md")
	var err error
	within(t, "Load", unblock, func() { _, err = v.Load("p/pipe.md") })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load of a named pipe: %v, want a not-exist error", err)
	}
}

// A socket called like a note cannot be opened at all (ENXIO), which the
// scan took for an error, and the server did not start.
func TestVault_ScanSkipsASocket(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/a.md", "# a")
	l, err := net.Listen("unix", filepath.Join(v.Root, "p", "s.md"))
	if err != nil {
		t.Skip("no unix sockets here:", err)
	}
	defer l.Close()
	idx := openIndex(t)
	st, err := v.Scan(idx)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if st.Notes != 1 {
		t.Errorf("notes %d, want 1", st.Notes)
	}
	if _, err := v.Load("p/s.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load of a socket: %v, want a not-exist error", err)
	}
}
