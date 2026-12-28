package index

import (
	"testing"
	"time"
)

// A rebuild writes nothing when the table and the author fields of the notes
// are already right, and puts right any row of either that is not: missing,
// one more, or with another value.
func TestAuthors_RebuildWritesWhatDiffers(t *testing.T) {
	idx := authorsIndex(t)
	ts := time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC)
	table := replayed(
		AuthorEvent{TS: ts, Action: AuthorCreate, Path: "p/a.md", By: "alice"},
		AuthorEvent{TS: ts, Action: AuthorUpdate, Path: "p/b.md", By: "bob"},
		AuthorEvent{TS: ts, Action: AuthorCreate, Path: "p/handoffs/h.md", By: "carol"},
		AuthorEvent{TS: ts, Action: AuthorCreate, Path: "p/no-note.md", By: "carol"},
	)
	hold := func() bool {
		t.Helper()
		tx, err := idx.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		ok, err := authorsHold(tx, table)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if hold() {
		t.Error("an empty table holds")
	}
	rebuild := func() {
		t.Helper()
		if err := idx.RebuildAuthors(table); err != nil {
			t.Fatal(err)
		}
		if !hold() {
			t.Error("the table just written does not hold")
		}
	}
	rebuild()
	const noteA = `(SELECT id FROM notes WHERE path = 'p/a.md')`
	for _, change := range []string{
		`DELETE FROM authors WHERE path = 'p/no-note.md'`,
		`INSERT INTO authors(path, modified_by) VALUES('q/docs/report.md', 'x')`,
		`UPDATE authors SET modified_by = 'x' WHERE path = 'p/a.md'`,
		`UPDATE authors SET created_at = '' WHERE path = 'p/a.md'`,
		`UPDATE note_fields SET value = 'x' WHERE source = 'audit' AND key = 'modified_by' AND note_id = ` + noteA,
		`UPDATE note_fields SET date = NULL WHERE source = 'audit' AND key = 'modified_at' AND note_id = ` + noteA,
		`UPDATE note_fields SET num = 1 WHERE source = 'audit' AND key = 'created_by' AND note_id = ` + noteA,
		`DELETE FROM note_fields WHERE source = 'audit' AND key = 'created_at' AND note_id = ` + noteA,
		`INSERT INTO note_fields(note_id, key, value, source) SELECT note_id, key, value, source FROM note_fields WHERE source = 'audit' AND key = 'created_by'`,
		`INSERT INTO note_fields(note_id, key, value, source) SELECT id, 'created_by', 'x', 'audit' FROM notes WHERE path = 'p/b.md'`,
		`INSERT INTO note_fields(note_id, key, value, source) SELECT id, 'created_by', 'x', 'audit' FROM notes WHERE path = 'q/docs/report.md'`,
		`INSERT INTO note_fields(note_id, key, value, source) SELECT id, 'created_by', 'x', 'audit' FROM notes WHERE path = 'p/handoffs/h.md'`,
		`DELETE FROM note_fields WHERE source <> 'audit' AND key = 'created_by'`,
		`INSERT INTO note_fields(note_id, key, value, source) SELECT id, 'modified_by', 'own', 'field' FROM notes WHERE path = 'p/a.md'`,
	} {
		res, err := idx.db.Exec(change)
		if err != nil {
			t.Fatalf("%s: %v", change, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			t.Errorf("%s: changed nothing", change)
		}
		if hold() {
			t.Errorf("it holds after %s", change)
		}
		rebuild()
	}
}

// The replay of the audit log kept in the index comes back as it was given,
// the last one, and an index made anew has none.
func TestAuthorsReplay_Kept(t *testing.T) {
	idx := authorsIndex(t)
	for _, want := range []string{"", "one", "two"} {
		if want != "" {
			if err := idx.KeepAuthorsReplay(want); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := idx.AuthorsReplay(); err != nil || got != want {
			t.Errorf("kept %q, %v, want %q", got, err, want)
		}
	}
}
