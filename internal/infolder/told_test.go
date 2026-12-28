package infolder

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/vault"
)

// stopSink is a sink the server stops in: it takes nothing.
type stopSink struct{}

func (stopSink) INBatch(Batch, []File) { panic("the server stopped") }

// reopen closes the service and opens its database again, as a restart.
func (f *fixture) reopen(t *testing.T, dbPath string) {
	t.Helper()
	if f.s != nil {
		f.s.Close()
	}
	s, err := Open(dbPath, f.v, func() []string { return []string{"p"} }, Options{Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.SetSink(f.sink)
	f.s = s
}

// told are the batches the sink was told of since the last call, each as
// its folder and its files.
func (f *fixture) told() string {
	batches, files := f.sink.take()
	out := ""
	for i, b := range batches {
		out += "[" + b.Dir
		for _, p := range paths(files[i]) {
			out += " " + p
		}
		out += "]"
	}
	return out
}

// A stop between the closing of a batch and the telling of it does not lose
// its runs: the batch is told at the next start, once.
func TestBatch_ToldAfterAStop(t *testing.T) {
	db := filepath.Join(t.TempDir(), "in.db")
	f := newFixture(t)
	f.reopen(t, db)
	f.write(t, "p/IN/a/x.pdf", "x")
	f.write(t, "p/IN/a/y.pdf", "y")
	f.scan(t)
	f.now = f.now.Add(61 * time.Second)
	f.s.SetSink(stopSink{})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the server did not stop")
			}
		}()
		_ = f.s.Scan("p")
	}()
	// A file of the batch that changed meanwhile is a later batch's.
	f.write(t, "p/IN/a/y.pdf", "y, changed")
	f.reopen(t, db)
	f.scan(t)
	if got := f.told(); got != "[a p/IN/a/x.pdf]" {
		t.Fatalf("told after the stop: %s", got)
	}
	f.reopen(t, db)
	f.now = f.now.Add(61 * time.Second)
	f.scan(t)
	f.scan(t)
	if got := f.told(); got != "[a p/IN/a/y.pdf]" {
		t.Fatalf("told after another start: %s", got)
	}
}

// A batch that closes while nobody is told of the batches is told to nobody
// later: the pipelines turned on months after do not work on old files.
func TestBatch_ClosedWithNobodyToTell(t *testing.T) {
	f := newFixture(t)
	f.s.SetSink(nil)
	f.write(t, "p/IN/a/x.pdf", "x")
	f.scan(t)
	f.now = f.now.Add(61 * time.Second)
	f.scan(t)
	f.s.SetSink(f.sink)
	f.scan(t)
	if got := f.told(); got != "" {
		t.Fatalf("told %s", got)
	}
}

// openOld is the fixture on an in.db that v2.197.0 wrote: a batch of a/
// closed and told, one of b/ open, each with a file.
func openOld(t *testing.T) *fixture {
	t.Helper()
	dump, err := os.ReadFile("testdata/in-v2.197.0.sql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "in.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(dump)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	v := vault.New(t.TempDir())
	v.SetINProjects(func(p string) bool { return p == "p" })
	f := &fixture{v: v, sink: &sinkRec{}, now: time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)}
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	for rel, content := range map[string]string{"p/IN/a/old.pdf": "old", "p/IN/b/open.pdf": "open"} {
		f.write(t, rel, content)
		if err := os.Chtimes(filepath.Join(v.Root, filepath.FromSlash(rel)), at, at); err != nil {
			t.Fatal(err)
		}
	}
	f.reopen(t, path)
	return f
}

// The batches an earlier version closed count as told; the ones it left
// open close and are told as any.
func TestOpen_ADatabaseOfV2197(t *testing.T) {
	f := openOld(t)
	f.scan(t)
	f.scan(t)
	if got := f.told(); got != "[b p/IN/b/open.pdf]" {
		t.Fatalf("told %s", got)
	}
}
