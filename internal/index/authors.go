package index

import (
	"database/sql"
	"slices"
	"strings"
	"time"
)

// Authors (IMP-127 iteration 3, phase 2): who created and who last modified
// each note through gosidian, read off the audit log. The authors table
// holds them per path; queries see them as the fields created_by and
// modified_by (note_fields rows of source audit) of the notes whose
// frontmatter has no field of that name, so fields, where, sort, views and
// counts take them like any field. Only the writes gosidian audits count: a
// git pull or an editor outside it changes no author.

// Author fields as queries name them: who, and when (an ISO date-time,
// which compares and sorts as a date).
const (
	CreatedByField  = "created_by"
	ModifiedByField = "modified_by"
	CreatedAtField  = "created_at"
	ModifiedAtField = "modified_at"
)

// authorColumns maps each author field to its column of the authors table,
// and says whether it is a date.
var authorColumns = []struct {
	key, col string
	date     bool
}{
	{CreatedByField, "created_by", false},
	{ModifiedByField, "modified_by", false},
	{CreatedAtField, "created_at", true},
	{ModifiedAtField, "modified_at", true},
}

// Author actions, named as the audit log names them.
const (
	AuthorCreate        = "create"
	AuthorUpdate        = "update"
	AuthorAppend        = "append"
	AuthorDelete        = "delete"
	AuthorRename        = "rename"
	AuthorRestore       = "restore" // a version written back: a write (IMP-222)
	AuthorDeleteProject = "delete_project"
	AuthorRenameProject = "rename_project"
)

// AuthorEvent is a write of the audit log as the authors table reads it: By
// is who wrote, as shown (a token's name and account, or a username); Path
// is a note, or a project for the project actions; To is the new path or
// name of a rename.
type AuthorEvent struct {
	TS     time.Time
	Action string
	Path   string
	To     string
	By     string
}

// Author is the authors row of one note.
type Author struct {
	CreatedBy  string `json:"cb,omitempty"`
	CreatedAt  string `json:"ca,omitempty"`
	ModifiedBy string `json:"mb,omitempty"`
	ModifiedAt string `json:"ma,omitempty"`
}

// values are the author fields of a, in authorColumns' order.
func (a *Author) values() [4]string {
	return [4]string{a.CreatedBy, a.ModifiedBy, a.CreatedAt, a.ModifiedAt}
}

// AuthorTable is the authors table in memory, by path: a replay of events.
type AuthorTable map[string]*Author

// Apply folds one event into t: a create sets the creator, every write the
// last modifier, a rename moves the row (the renamer modifies), a delete
// drops it, and the project actions do the same for every row of the
// project. Other actions are ignored. Only a create names the creator: a
// note whose creation the log does not hold (written before the audit, or
// outside gosidian) has none, rather than its first writer passed off as
// one.
func (t AuthorTable) Apply(e AuthorEvent) {
	at := e.TS.UTC().Format(time.RFC3339)
	switch e.Action {
	case AuthorCreate, AuthorUpdate, AuthorAppend, AuthorRestore:
		a := t[e.Path]
		if a == nil {
			a = &Author{}
			t[e.Path] = a
		}
		if e.Action == AuthorCreate {
			a.CreatedBy, a.CreatedAt = e.By, at
		}
		a.ModifiedBy, a.ModifiedAt = e.By, at
	case AuthorRename:
		if a := t[e.Path]; a != nil && e.To != "" {
			delete(t, e.Path)
			a.ModifiedBy, a.ModifiedAt = e.By, at
			t[e.To] = a
		}
	case AuthorDelete:
		// A folder deleted takes its notes' rows along (BUG-148); no note
		// sits under a note, so a note's delete takes its own alone.
		delete(t, e.Path)
		for p := range t {
			if strings.HasPrefix(p, e.Path+"/") {
				delete(t, p)
			}
		}
	case AuthorDeleteProject:
		prefix := e.Path + "/"
		for p := range t {
			if strings.HasPrefix(p, prefix) {
				delete(t, p)
			}
		}
	case AuthorRenameProject:
		if e.To == "" {
			return
		}
		prefix := e.Path + "/"
		for p, a := range t {
			if strings.HasPrefix(p, prefix) {
				delete(t, p)
				t[e.To+"/"+strings.TrimPrefix(p, prefix)] = a
			}
		}
	}
}

// RebuildAuthors makes t, the replay of the whole log, the authors table,
// and refreshes the author fields of every note. Called at start, before
// the first query: most often both are as t gives them already, kept by
// RecordAuthor, and it reads them and writes nothing.
func (i *Index) RebuildAuthors(t AuthorTable) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()
	tx, err := i.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	// An error there is no answer: writing them all again is.
	if ok, err := authorsHold(tx, t); ok && err == nil {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM authors`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO authors(path, created_by, created_at, modified_by, modified_at) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for p, a := range t {
		if _, err := stmt.Exec(p, a.CreatedBy, a.CreatedAt, a.ModifiedBy, a.ModifiedAt); err != nil {
			return err
		}
	}
	if err := syncAuthorFields(newPrepTx(tx, i.stmts), ""); err != nil {
		return err
	}
	return tx.Commit()
}

// authorsHold tells whether the authors table is t, row by row, and the
// author fields of every note are what syncAuthorFields would write from it.
func authorsHold(tx *sql.Tx, t AuthorTable) (bool, error) {
	rows, err := tx.Query(`SELECT path, created_by, created_at, modified_by, modified_at FROM authors`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var p string
		var a Author
		if err := rows.Scan(&p, &a.CreatedBy, &a.CreatedAt, &a.ModifiedBy, &a.ModifiedAt); err != nil {
			return false, err
		}
		if w := t[p]; w == nil || *w != a {
			return false, nil
		}
		n++
	}
	if err := rows.Err(); err != nil || n != len(t) {
		return false, err
	}

	// The fields there are: the values of source audit, and which names the
	// frontmatter has.
	type field struct {
		note int64
		col  int // of authorColumns
	}
	audited, own := map[field]string{}, map[field]bool{}
	rows, err = tx.Query(`SELECT note_id, key, value, num, date, source FROM note_fields WHERE key IN (?,?,?,?)`,
		authorColumns[0].key, authorColumns[1].key, authorColumns[2].key, authorColumns[3].key)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var f field
		var key, value, source string
		var num sql.NullFloat64
		var date sql.NullString
		if err := rows.Scan(&f.note, &key, &value, &num, &date, &source); err != nil {
			return false, err
		}
		for k, ac := range authorColumns {
			if ac.key == key {
				f.col = k
			}
		}
		if source != "audit" {
			own[f] = true
			continue
		}
		want := sql.NullString{}
		if authorColumns[f.col].date {
			want = sql.NullString{String: value, Valid: true}
		}
		if _, twice := audited[f]; twice || num.Valid || date != want {
			return false, nil
		}
		audited[f] = value
	}
	if err := rows.Err(); err != nil {
		return false, err
	}

	// Each one that should be there is, and there is no other.
	rows, err = tx.Query(`SELECT id, path FROM notes`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n = 0
	for rows.Next() {
		var f field
		var p string
		if err := rows.Scan(&f.note, &p); err != nil {
			return false, err
		}
		a := t[p]
		if a == nil {
			continue
		}
		for k, v := range a.values() {
			f.col = k
			if v == "" || own[f] {
				continue
			}
			if got, ok := audited[f]; !ok || got != v {
				return false, nil
			}
			n++
		}
	}
	return n == len(audited), rows.Err()
}

// authorsReplayKey is the row of meta where the replay of the audit log is
// kept from one start to the next.
const authorsReplayKey = "authors_replay"

// AuthorsReplay returns what KeepAuthorsReplay stored last, "" for nothing:
// an index made anew has none.
func (i *Index) AuthorsReplay() (string, error) {
	var s string
	err := i.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, authorsReplayKey).Scan(&s)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return s, err
}

// KeepAuthorsReplay stores the replay of the audit log for the next start,
// as its caller writes it.
func (i *Index) KeepAuthorsReplay(s string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	_, err := i.db.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, authorsReplayKey, s)
	return err
}

// RecordAuthor applies one event of the audit log as it is written, and
// refreshes the author fields of the notes it touches.
func (i *Index) RecordAuthor(e AuthorEvent) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()
	sqlTx, err := i.db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback() //nolint:errcheck // no-op after Commit
	tx := newPrepTx(sqlTx, i.stmts)

	// The rows the event can touch, loaded into a small table, applied,
	// and written back.
	var like string
	paths := []string{e.Path}
	switch e.Action {
	case AuthorCreate, AuthorUpdate, AuthorAppend, AuthorRestore:
	case AuthorDelete: // a folder's notes go with it
		like = likeUnder(e.Path)
	case AuthorRename:
		paths = append(paths, e.To)
	case AuthorDeleteProject, AuthorRenameProject:
		like = likeUnder(e.Path)
	default:
		return nil
	}
	t := AuthorTable{}
	q := `SELECT path, created_by, created_at, modified_by, modified_at FROM authors WHERE path IN (` + placeholders(len(paths)) + `)`
	args := make([]any, 0, len(paths)+1)
	for _, p := range paths {
		args = append(args, p)
	}
	if like != "" {
		q += ` OR path LIKE ? ESCAPE '\'`
		args = append(args, like)
	}
	rows, err := tx.Query(q, args...)
	if err != nil {
		return err
	}
	before := []string{}
	for rows.Next() {
		var p string
		a := &Author{}
		if err := rows.Scan(&p, &a.CreatedBy, &a.CreatedAt, &a.ModifiedBy, &a.ModifiedAt); err != nil {
			rows.Close()
			return err
		}
		t[p] = a
		before = append(before, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	t.Apply(e)
	touched := append(before, paths...)
	if e.Action == AuthorRenameProject {
		for p := range t {
			touched = append(touched, p)
		}
	}
	for _, p := range touched {
		if _, err := tx.Exec(`DELETE FROM authors WHERE path = ?`, p); err != nil {
			return err
		}
	}
	for p, a := range t {
		if _, err := tx.Exec(`INSERT INTO authors(path, created_by, created_at, modified_by, modified_at) VALUES(?,?,?,?,?)`,
			p, a.CreatedBy, a.CreatedAt, a.ModifiedBy, a.ModifiedAt); err != nil {
			return err
		}
	}
	for _, p := range touched {
		if err := syncAuthorFields(tx, p); err != nil {
			return err
		}
	}
	return sqlTx.Commit()
}

// AuthorOf returns the authors row of a note, and whether it has one.
func (i *Index) AuthorOf(path string) (Author, bool, error) {
	var a Author
	err := i.db.QueryRow(`SELECT created_by, created_at, modified_by, modified_at FROM authors WHERE path = ?`, path).
		Scan(&a.CreatedBy, &a.CreatedAt, &a.ModifiedBy, &a.ModifiedAt)
	if err == sql.ErrNoRows {
		return Author{}, false, nil
	}
	return a, err == nil, err
}

// addAuthorFields adds the author fields of the note id at path, written
// just now with the fields fs and none of source audit, as syncAuthorFields
// would: the authors row's non-empty values, in authorColumns' order, each
// unless fs has a field of its name. One read for the note, where
// syncAuthorFields runs a delete and four inserts, most often for no row.
func addAuthorFields(tx prepTx, id int64, path string, fs []fieldRow) error {
	var vals [4]string
	err := tx.QueryRow(`SELECT created_by, modified_by, created_at, modified_at FROM authors WHERE path = ?`, path).
		Scan(&vals[0], &vals[1], &vals[2], &vals[3])
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	for k, ac := range authorColumns {
		if vals[k] == "" || slices.ContainsFunc(fs, func(f fieldRow) bool { return f.key == ac.key }) {
			continue
		}
		var date any
		if ac.date {
			date = vals[k]
		}
		if _, err := tx.Exec(`INSERT INTO note_fields(note_id, key, value, num, date, source) VALUES(?,?,?,NULL,?,'audit')`,
			id, ac.key, vals[k], date); err != nil {
			return err
		}
	}
	return nil
}

// syncAuthorFields rewrites the author fields (note_fields rows of source
// audit) of the note at path, or of every note when path is "": created_by,
// modified_by, created_at and modified_at from the authors table, unless the
// frontmatter has a field of that name, which wins.
func syncAuthorFields(tx prepTx, path string) error {
	where, args := "", []any{}
	if path != "" {
		where, args = ` AND n.path = ?`, []any{path}
	}
	del := `DELETE FROM note_fields WHERE source = 'audit'`
	if path != "" {
		del += ` AND note_id IN (SELECT id FROM notes n WHERE 1=1` + where + `)`
	}
	if _, err := tx.Exec(del, args...); err != nil {
		return err
	}
	for _, ac := range authorColumns {
		date := "NULL"
		if ac.date {
			date = "a." + ac.col
		}
		q := `INSERT INTO note_fields(note_id, key, value, num, date, source)
SELECT n.id, ?, a.` + ac.col + `, NULL, ` + date + `, 'audit' FROM notes n JOIN authors a ON a.path = n.path
WHERE a.` + ac.col + ` <> '' AND NOT EXISTS (SELECT 1 FROM note_fields f WHERE f.note_id = n.id AND f.key = ? AND f.source <> 'audit')` + where
		if _, err := tx.Exec(q, append([]any{ac.key, ac.key}, args...)...); err != nil {
			return err
		}
	}
	return nil
}
