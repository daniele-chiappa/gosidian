package dbschema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/vault"
)

// ForProject follows the index for which notes are databases, and the file
// for what each one declares: a database added, one whose schema does not
// parse, one changed on disk before the index sees it, one whose type
// changed, one deleted.
func TestForProject_FollowsTheIndexAndTheFile(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db := func(source string) string {
		return "---\ntype: database\nsource: " + source + "\nfields:\n  status: {type: select, options: [open, done]}\n---\n# DB\n"
	}
	idx, err := index.Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	v := vault.New(dir)
	scan := func() {
		t.Helper()
		if err := v.ScanInto(idx); err != nil {
			t.Fatal(err)
		}
	}
	got := func() string {
		t.Helper()
		schemas, bad, err := ForProject(idx, v, "p")
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, s := range schemas {
			b.WriteString(s.Path + "<" + s.Source + "> ")
		}
		for p := range bad {
			b.WriteString("bad:" + p + " ")
		}
		return strings.TrimSpace(b.String())
	}

	write("p/a.md", db("p/a"))
	write("p/broken.md", "---\ntype: database\nsource: p/broken\nfields:\n  status: {type: nope}\n---\n# Broken\n")
	write("p/note.md", "---\ntype: note\n---\n# Note\n")
	write("q/other.md", db("q/other"))
	scan()
	if g := got(); g != "p/a.md<p/a> bad:p/broken.md" {
		t.Fatalf("first: %q", g)
	}
	for i := 0; i < 2; i++ { // the same answer when nothing changed
		if g := got(); g != "p/a.md<p/a> bad:p/broken.md" {
			t.Fatalf("again: %q", g)
		}
	}

	write("p/c.md", db("p/c"))
	scan()
	if g := got(); g != "p/a.md<p/a> p/c.md<p/c> bad:p/broken.md" {
		t.Errorf("a database added: %q", g)
	}

	// The file changes before the index sees it: its schema is the file's.
	write("p/a.md", db("p/a2")+"\nMore.\n")
	if g := got(); g != "p/a.md<p/a2> p/c.md<p/c> bad:p/broken.md" {
		t.Errorf("a schema changed on disk: %q", g)
	}

	// The index changes while the files stay: which notes are databases is
	// the index's answer, read again after each change.
	body := "---\ntype: note\nsource: p/c\n---\n# C\n"
	if err := idx.Upsert(index.NoteDoc{Path: "p/c.md", Title: "C", Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if g := got(); g != "p/a.md<p/a2> bad:p/broken.md" {
		t.Errorf("a type changed in the index: %q", g)
	}
	if err := idx.Delete("p/a.md"); err != nil {
		t.Fatal(err)
	}
	if g := got(); g != "bad:p/broken.md" {
		t.Errorf("a database deleted from the index: %q", g)
	}
}
