package index

import (
	"errors"
	"testing"
	"time"
)

// Every write of the index changes its generation, so what Remember keeps
// is computed again after it.
func TestGeneration_EveryWriterChangesIt(t *testing.T) {
	idx := openTest(t)
	doc := func(path, body string) NoteDoc {
		return NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}
	}
	if err := idx.Upsert(doc("p/a.md", "# A\n\n[[p/b]]\n")); err != nil {
		t.Fatal(err)
	}
	a, err := idx.Note("p/a.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		name string
		fn   func() error
	}{
		{"Upsert", func() error { return idx.Upsert(doc("p/a.md", "# A2\n\n[[p/b]]\n")) }},
		{"UpsertUnresolved", func() error { return idx.UpsertUnresolved(doc("p/b.md", "# B\n")) }},
		{"UpsertMany", func() error { return idx.UpsertMany([]Extracted{Extract(doc("p/c.md", "# C\n"))}) }},
		{"Touch", func() error { return idx.Touch("p/a.md", 2, 20) }},
		{"ResolveLinksFor", func() error { return idx.ResolveLinksFor(a.ID) }},
		{"ResolveAll", idx.ResolveAll},
		{"RecordAuthor", func() error {
			return idx.RecordAuthor(AuthorEvent{TS: time.Unix(10, 0), Action: "create", Path: "p/c.md", By: "someone"})
		}},
		{"RebuildAuthors", func() error { return idx.RebuildAuthors(nil) }},
		{"Delete", func() error { return idx.Delete("p/c.md") }},
	} {
		before := idx.Generation()
		if err := w.fn(); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		if idx.Generation() == before {
			t.Errorf("%s left the generation at %d", w.name, before)
		}
	}
}

// Remember computes a key once while the index stays the same, again after
// a write, and keeps no error.
func TestRemember_ComputesAgainAfterAWrite(t *testing.T) {
	idx := openTest(t)
	n := 0
	get := func() int {
		t.Helper()
		v, err := idx.Remember("k", func() (any, error) { n++; return n, nil })
		if err != nil {
			t.Fatal(err)
		}
		return v.(int)
	}
	if a, b := get(), get(); a != 1 || b != 1 {
		t.Errorf("before a write: %d %d, want 1 1", a, b)
	}
	if err := idx.Upsert(NoteDoc{Path: "p/a.md", Title: "a", Body: "# A\n", ModTime: 1, Size: 4}); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != 2 {
		t.Errorf("after a write: %d, want 2", got)
	}
	if _, err := idx.Remember("e", func() (any, error) { return nil, errors.New("no") }); err == nil {
		t.Error("the error is lost")
	}
	if v, err := idx.Remember("e", func() (any, error) { return "yes", nil }); err != nil || v != "yes" {
		t.Errorf("after an error: %v %v", v, err)
	}
}
