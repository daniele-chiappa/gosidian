package index

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/diagram"
	"github.com/gosidian/gosidian/internal/parser"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// maxOpenConns bounds the index's SQLite connections, readers and the
// writer together; maxIdleConns of them stay open between queries.
const (
	maxOpenConns = 16
	maxIdleConns = 4
	// mmapSize is how much of the index file each connection reads through a
	// memory map instead of read calls into its own page cache: a page it
	// has not read yet costs no system call and no copy. Writes still go
	// through write calls, so the mapped pages stay clean and the kernel
	// can drop them. On the large vault of level B a search took 4% less,
	// and its first run after a start 10% less.
	mmapSize = 256 << 20
)

type Index struct {
	mu    sync.Mutex
	db    *sql.DB
	stems *stemmer   // query-side Porter stems, see stem.go
	stmts *stmtCache // the statements of the writes, prepared (stmts.go)
	// searchText gives the text a note is searched by, when it is not the
	// note's own (SetSearchText).
	searchText func(path, body string) string
	// gen counts the writes, memo keeps what Remember computed, plans the
	// choices of commonValue (memo.go).
	gen   atomic.Uint64
	memo  memoCache
	plans memoCache
	// texts is how much text each project has, for the ranking of who does
	// not read them all; nil until one searches (readers_rank.go).
	texts atomic.Pointer[map[string]textSize]
}

type NoteDoc struct {
	Path    string
	Title   string
	Body    string
	ModTime int64
	Size    int64
}

func Open(path string) (*Index, error) {
	// synchronous(NORMAL): in WAL mode a commit no longer fsyncs, only a
	// checkpoint does. A power loss can drop the last commits but never
	// corrupts the file, and the index is derived — the boot scan
	// (Vault.ScanInto) re-reads every note and drops the ones gone, so lost
	// commits heal at the next start. Under the default FULL every commit
	// fsynced, which made the boot scan (thousands of small commits) take
	// minutes on slow disks.
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"+
		"&_pragma=mmap_size("+strconv.Itoa(mmapSize)+")")
	if err != nil {
		return nil, err
	}
	// Without a bound database/sql opens a connection per concurrent query,
	// each with its own page cache: a burst of thousands of watcher queries
	// took 27 GB (BUG-123). No method holds a connection while it asks for
	// another (writes run in one transaction under mu, rows are closed
	// before the next query), so the bound cannot deadlock the index.
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	migrated, err := migrate(db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := checkContentVersion(db, migrated); err != nil {
		db.Close()
		return nil, fmt.Errorf("content version: %w", err)
	}
	stems, err := newStemmer()
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("stemmer: %w", err)
	}
	return &Index{db: db, stems: stems, stmts: newStmtCache(db), memo: memoCache{max: maxMemo}, plans: memoCache{max: maxPlans}}, nil
}

// schemaVersion is stored in PRAGMA user_version. v1 (IMP-095) splits the
// frontmatter out of the FTS body into its own weighted column and adds
// notes.importance; v2 (IMP-099) adds note_fields, which the boot scan fills
// like every other table; v3 (IMP-104) adds notes.hash and the meta table, so
// the boot scan can skip the notes whose content has not changed; v4
// (IMP-127 iteration 2) adds links.field, the frontmatter key of a link; v5
// (IMP-127 iteration 3) adds the authors table; v6 (BUG-121) adds notes.name
// and links.target_key, the keys link resolution looks notes and unresolved
// links up by (see noteKeys); v7 indexes the prefixes of one to three
// characters in notes_fts (schema.sql).
const schemaVersion = 7

// ContentVersion identifies what an upsert extracts from a note: links,
// tags, title, importance, note_fields and the FTS columns. Bump it whenever
// a parser or extraction change would store different rows for the same
// bytes: at the next start every hash is cleared and the boot scan
// re-indexes the whole vault, instead of skipping the unchanged notes and
// keeping rows extracted by the old code. TestContentVersion_Golden fails
// when the extraction output changes without a bump. Link resolution is not
// covered: the boot scan runs ResolveAll every time. 11: a note with a valid
// version is searched by that version's text (SetSearchText), the golden
// corpus's rows the same. 12: the notes of a calendar's events are links
// of the note (IMP-240). 13: a backtick run with a backtick in its info
// string (```js```) opens no code block, and a frontmatter whose closing
// --- ends the note is read. 14: a note's frontmatter after a UTF-8 byte
// order mark is read (IMP-258).
const ContentVersion = 14

// migrate brings an index file to schemaVersion and reports whether it had
// to. The index is a cache of the vault — the boot scan re-upserts every
// note — so a shape change drops and recreates a table instead of
// converting its rows.
func migrate(db *sql.DB) (bool, error) {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return false, err
	}
	// The FTS table takes its columns (v1) and its prefix index (v7) only
	// when created; the hashes a migration clears fill it again.
	if v < 7 {
		if _, err := db.Exec(`DROP TABLE IF EXISTS notes_fts`); err != nil {
			return false, err
		}
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		return false, err
	}
	migrated := v < schemaVersion
	if migrated {
		if err := addMissingColumns(db); err != nil {
			return false, err
		}
		if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
			return false, err
		}
	}
	// After the columns exist: the trigger reads notes.hash, the key
	// indexes and fillKeys the v6 columns.
	if _, err := db.Exec(hashGuardSQL); err != nil {
		return false, err
	}
	if _, err := db.Exec(keyIndexesSQL); err != nil {
		return false, err
	}
	if err := fillKeys(db); err != nil {
		return false, err
	}
	return migrated, nil
}

// keyIndexesSQL indexes the v6 keys. Not in schema.sql, which runs before
// addMissingColumns adds the columns to an older index. links_target, on
// links(target), served no query since target_key: it goes, at every open
// of an index that has it, without a new version and so without a
// re-index; every link written paid for it.
const keyIndexesSQL = `CREATE INDEX IF NOT EXISTS notes_name ON notes(name);
CREATE INDEX IF NOT EXISTS links_target_key ON links(target_key);
DROP INDEX IF EXISTS links_target;`

// fillKeys computes the v6 keys of the rows that have none: every row of an
// index just migrated, and those a release from before v6 wrote after a
// rollback, whose notes the boot scan skips because their hash still holds.
// On an index whose rows all have their keys both queries find nothing,
// through the key indexes.
func fillKeys(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fillKey(tx, `SELECT id, path FROM notes WHERE name IS NULL`,
		`UPDATE notes SET name = ? WHERE id = ?`, noteName); err != nil {
		return err
	}
	if err := fillKey(tx, `SELECT rowid, target FROM links WHERE target_key IS NULL`,
		`UPDATE links SET target_key = ? WHERE rowid = ?`, targetKey); err != nil {
		return err
	}
	return tx.Commit()
}

// fillKey sets, through update, key(text) on each row (id, text) the query
// selects.
func fillKey(tx *sql.Tx, query, update string, key func(string) string) error {
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	type row struct {
		id   int64
		text string
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.text); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range todo {
		if _, err := tx.Exec(update, key(r.text), r.id); err != nil {
			return err
		}
	}
	return nil
}

// hashGuardSQL covers a rollback. A release from before v3 rewrites a
// note's rows on upsert but never touches notes.hash, so after an upgrade
// the stale hash would vouch for rows this release did not extract, and
// the boot scan would skip the note for good. Every upsert sets importance
// and only a v3 upsert sets hash, so an update of importance that leaves the
// hash as it was clears it: the next boot scan re-indexes the note. The
// price is one extra re-index at the next start for a note re-upserted with
// the same content, which the watcher no longer does after a write through
// the server (Stamp.Holds).
const hashGuardSQL = `CREATE TRIGGER IF NOT EXISTS notes_hash_guard
AFTER UPDATE OF importance ON notes
WHEN NEW.hash IS OLD.hash AND NEW.hash IS NOT NULL
BEGIN
    UPDATE notes SET hash = NULL WHERE id = NEW.id;
END`

// addMissingColumns adds the columns that CREATE TABLE IF NOT EXISTS leaves
// out of a table created by an older schema.
func addMissingColumns(db *sql.DB) error {
	for _, col := range []struct{ table, name, def string }{
		{"notes", "importance", "INTEGER NOT NULL DEFAULT 3"},
		{"notes", "hash", "TEXT"},
		{"links", "field", "TEXT"},
		{"notes", "name", "TEXT"},
		{"links", "target_key", "TEXT"},
	} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, col.table, col.name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + col.table + ` ADD COLUMN ` + col.name + ` ` + col.def); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkContentVersion clears every note hash when the rows may have been
// extracted differently from what this build would store: after a schema
// migration (a new table is empty for the notes the scan would skip) or when
// ContentVersion changed. A cleared hash is the only "re-index me" signal the
// boot scan reads, so a crash halfway through the re-index leaves the rest
// cleared and the next start picks them up.
func checkContentVersion(db *sql.DB, migrated bool) error {
	want := strconv.Itoa(ContentVersion)
	var got string
	err := db.QueryRow(`SELECT value FROM meta WHERE key = 'content_version'`).Scan(&got)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if !migrated && got == want {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE notes SET hash = NULL`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES('content_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, want); err != nil {
		return err
	}
	return tx.Commit()
}

// ContentHash is the stamp stored with an indexed note: the boot scan
// re-indexes a note only when the hash of what it would upsert differs.
// The title is part of it because the vault derives it (from the path), so
// it can change while the bytes do not.
func ContentHash(n NoteDoc) string {
	h := sha256.New()
	h.Write([]byte(n.Title))
	h.Write([]byte{0})
	h.Write([]byte(n.Body))
	return hex.EncodeToString(h.Sum(nil))
}

func (i *Index) Close() error {
	i.stems.close()
	i.stmts.close()
	return i.db.Close()
}

// noteExts mirrors vault.noteExtensions. Duplicated rather than imported
// because internal/vault imports internal/index — the reverse would cycle.
var noteExts = []string{".md", ".html"}

// stripNoteExt drops a trailing note extension (.md/.html) from p, leaving any
// other suffix untouched.
func stripNoteExt(p string) string {
	low := strings.ToLower(p)
	for _, e := range noteExts {
		if strings.HasSuffix(low, e) {
			return p[:len(p)-len(e)]
		}
	}
	return p
}

// extractForPath dispatches link/tag/title/fts-body extraction by note kind,
// and gives the frontmatter it read. HTML notes use parser.ExtractHTMLNote and
// index its plain-text projection (not the raw markup) for FTS; markdown
// notes index the body after the frontmatter, which goes to its own FTS
// column (see Extract).
func extractForPath(path, body string) (links []parser.WikiLinkRef, tags []string, title, ftsBody string, fm parser.Frontmatter) {
	if strings.HasSuffix(strings.ToLower(path), ".html") {
		x := parser.ExtractHTMLNote([]byte(body))
		return x.Links, x.Tags, x.Title, parser.SearchText(x.Body), x.Frontmatter
	}
	x := parser.ExtractNote([]byte(body))
	links = x.Links
	// The [[links]] of a diagram's nodes are links of the note (ADR-036),
	// which the code fences hide from parser.ExtractNote.
	links = append(links, diagram.LinksIn([]byte(body))...)
	// And so are the notes of a calendar's events (IMP-240).
	links = append(links, calendar.LinksIn([]byte(body))...)
	// The FTS reads a link as its words, not its path (IMP-120).
	return links, x.Tags, x.Title, parser.SearchText(x.Body), x.Frontmatter
}

// Upsert stores the note, extracts links/tags from the body, and refreshes
// notes_fts. Existing rows for the same path are replaced. The note's links
// are stored resolved, and the links elsewhere that now match it are
// resolved, in the same transaction: a reader never sees the note with its
// links unresolved, which lint reported as broken right after a write
// (BUG-079).
func (i *Index) Upsert(n NoteDoc) error {
	return i.upsertLocked(i.Extract(n), true)
}

// UpsertUnresolved stores the note like Upsert but leaves link resolution to
// a ResolveAll once the batch is in. For bulk loads: resolving each link once
// at the end reaches the same result as resolving note by note, the links of
// each note and then the links elsewhere it answers, with fewer queries.
func (i *Index) UpsertUnresolved(n NoteDoc) error {
	return i.upsertLocked(i.Extract(n), false)
}

// SetSearchText gives what the full-text body of a note reads, when it is
// not the note's own text: for a note with a valid version (IMP-201), that
// version, so a word of the draft is found by no search. fn answers "" for
// the others. All the rest of the row is of the note as it is, its title,
// tags, links and frontmatter among them, and so is its hash: fn must depend
// on the note's text alone. Set it before the first scan; every upsert and
// the boot scan pass here. fn runs outside the lock, on every core of a scan.
func (i *Index) SetSearchText(fn func(path, body string) string) { i.searchText = fn }

// Extract is the package's Extract, with the text the note is searched by.
func (i *Index) Extract(n NoteDoc) Extracted {
	e := Extract(n)
	if i.searchText != nil {
		if text := i.searchText(n.Path, n.Body); text != "" {
			_, _, _, e.ftsBody, _ = extractForPath(n.Path, text)
		}
	}
	return e
}

// UpsertMany stores the extracted notes like UpsertUnresolved, in order, in
// one transaction. For bulk loads: the boot scan of 5,087 notes spent close
// to half its time committing them one at a time, each commit writing its
// pages to the WAL and flushing an FTS segment that later merges undid. A
// failed note rolls back the whole batch, and the error names it.
func (i *Index) UpsertMany(notes []Extracted) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()
	defer i.texts.Store(nil) // counted again by the next search that asks

	sqlTx, err := i.db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	tx := newPrepTx(sqlTx, i.stmts)
	for _, e := range notes {
		if err := upsertTx(tx, e, false); err != nil {
			return fmt.Errorf("%s: %w", e.Path, err)
		}
	}
	return sqlTx.Commit()
}

// Stamp is what the boot scan compares to decide whether a note needs
// re-indexing. An empty Hash means it does (see checkContentVersion).
type Stamp struct {
	Hash    string
	ModTime int64
	Size    int64
}

// Stamps returns the stamp of every indexed note, keyed by path, in one
// query: the boot scan reads it once instead of querying note by note.
func (i *Index) Stamps() (map[string]Stamp, error) {
	rows, err := i.db.Query(`SELECT path, COALESCE(hash, ''), mtime, size FROM notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]Stamp)
	for rows.Next() {
		var p string
		var s Stamp
		if err := rows.Scan(&p, &s.Hash, &s.ModTime, &s.Size); err != nil {
			return nil, err
		}
		out[p] = s
	}
	return out, rows.Err()
}

// StampOf returns the stamp of the note at path, and whether it is indexed.
func (i *Index) StampOf(path string) (Stamp, bool, error) {
	var s Stamp
	err := i.db.QueryRow(`SELECT COALESCE(hash, ''), mtime, size FROM notes WHERE path = ?`, path).Scan(&s.Hash, &s.ModTime, &s.Size)
	if err == sql.ErrNoRows {
		return Stamp{}, false, nil
	}
	if err != nil {
		return Stamp{}, false, err
	}
	return s, true, nil
}

// Holds reports whether the stamp vouches for doc's content as this build
// extracts it: then the note needs no upsert, at most a Touch.
func (s Stamp) Holds(doc NoteDoc) bool {
	return s.Hash != "" && s.Hash == ContentHash(doc)
}

// Touch updates the mtime and size of a note whose content is unchanged
// (a file rewritten with the same bytes, a git checkout): recency and
// memory_stale read mtime, so it must follow the file even when the scan
// skips the re-index.
func (i *Index) Touch(path string, modTime, size int64) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()
	_, err := i.db.Exec(`UPDATE notes SET mtime = ?, size = ? WHERE path = ?`, modTime, size, path)
	return err
}

// likeEscaper escapes the LIKE wildcards of a link target, which are literal
// characters there (used with ESCAPE '\').
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// linkTarget is the part of a link target resolveTarget matches to a note:
// the text before any #fragment, trimmed.
func linkTarget(target string) string {
	t := strings.TrimSpace(target)
	if idx := strings.IndexByte(t, '#'); idx >= 0 {
		t = strings.TrimSpace(t[:idx])
	}
	return t
}

// targetKey is the links.target_key of a target: its linkTarget in lower
// case. resolveTarget compares a target to a note case-insensitively but
// for the exact path, so a target can reach a note only if its key is one
// of the note's noteKeys.
func targetKey(target string) string { return strings.ToLower(linkTarget(target)) }

// noteName is the notes.name of a note: its file name in lower case.
func noteName(p string) string {
	return strings.ToLower(p[strings.LastIndexByte(p, '/')+1:])
}

// noteKeys are the targetKeys that can reach the note at p with the given
// titles, one per way resolveTarget matches a target: the path as written
// or without its extension (step 1), a title (step 2), the path without its
// extension from any of its folders down, "c", "b/c" and "a/b/c" for
// a/b/c.md (step 3).
//
// Go's strings.ToLower lowers every letter SQLite's lower() and LIKE fold
// (ASCII), and more: two texts SQLite finds equal have the same key.
func noteKeys(p string, titles ...string) []string {
	var keys []string
	seen := map[string]bool{}
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	low := strings.ToLower(p)
	add(low)
	base := stripNoteExt(low)
	add(base)
	for i := 0; i < len(base); i++ {
		if base[i] == '/' {
			add(base[i+1:])
		}
	}
	for _, t := range titles {
		add(strings.ToLower(strings.TrimSpace(t)))
	}
	return keys
}

// resolveInbound resolves the unresolved links elsewhere that the note now
// answers, inside the Upsert transaction, so [[plans/<base>]],
// [[<base>#heading]] and [[<frontmatter title>]] resolve as if the note had
// existed first (matching the exact target only left those unresolved until
// the next boot). Only the links whose target_key is one of the note's keys
// can, and links_target_key finds them. Selecting every unresolved link
// whose target contained the note's name, a scan whose matches grew with
// the vault (every 001.md retried every link with 001 in it), made writing
// thousands of notes with links that never resolve quadratic (BUG-121).
//
// The links that another project's note answered resolve again too: the note
// comes first for those of its own project (BUG-169), and may be another
// answer of the others (link_alts, BUG-183).
func resolveInbound(tx prepTx, notePath string, titles ...string) error {
	keys := noteKeys(notePath, titles...)
	// A note always has its path as a key, but an empty IN () would fail
	// the whole Upsert, as an empty OR list did for p/.md (IMP-162, S4-12).
	if len(keys) == 0 {
		return nil
	}
	args := make([]any, len(keys))
	for k, key := range keys {
		args[k] = key
	}
	_, _, err := reresolveLinks(tx, inboundQuery(len(keys)), args...)
	return err
}

// inboundQuery selects, for reresolveLinks, the links whose target_key is
// one of n keys and that are unresolved, or go to a note outside the project
// of theirs; of a note in no project, all of them. The test on target_path
// is written so that no index serves it: with a few keys the planner went
// for links_target_path instead, and read every unresolved link of the
// vault. CROSS JOIN keeps the links first.
func inboundQuery(n int) string {
	return `SELECT l.rowid, l.target, COALESCE(l.target_path, ''), n.path
		FROM links l CROSS JOIN notes n ON n.id = l.src_id
		WHERE l.target_key IN (` + placeholders(n) + `)
		AND (COALESCE(l.target_path, '') = ''
			OR instr(n.path, '/') = 0
			OR substr(l.target_path, 1, instr(n.path, '/')) <> substr(n.path, 1, instr(n.path, '/')))`
}

// reresolveLinks runs resolveTarget again, through tx, on the links the
// query selects (rowid, target, target_path, empty for none, and the path
// of the note that holds the link) and stores the result, NULL when the
// target reaches no note, where it differs from what the link had: an
// unresolved link that stays so costs no write. Each target is resolved
// once per project, its other answers (link_alts) with it: the notes do not
// change inside tx. It returns how many links the query gave, and the last
// one's rowid.
func reresolveLinks(tx prepTx, query string, args ...any) (int, int64, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return 0, 0, err
	}
	type link struct {
		rowid             int64
		target, was, from string
	}
	var links []link
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.rowid, &l.target, &l.was, &l.from); err != nil {
			rows.Close()
			return 0, 0, err
		}
		links = append(links, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	resolved := map[[2]string]string{}
	for _, l := range links {
		key := [2]string{ownFolder(l.from), l.target}
		now, ok := resolved[key]
		if !ok {
			if now, err = resolveStored(tx, l.from, l.target); err != nil {
				return 0, 0, err
			}
			resolved[key] = now
		}
		if now == l.was {
			continue
		}
		if _, err := tx.Exec(`UPDATE links SET target_path = ? WHERE rowid = ?`, nullable(now), l.rowid); err != nil {
			return 0, 0, err
		}
	}
	if len(links) == 0 {
		return 0, 0, nil
	}
	return len(links), links[len(links)-1].rowid, nil
}

// Compact merges the full-text index into one segment (FTS5 'optimize').
// A bulk load leaves it in many, and a search looks each of its terms up
// in every one: on the benchmark's large vault, after the boot scan, the
// median search took 42% less and the p95 17% less once merged, for 49 ms
// of merging. The rows, and so the hits, stay the same.
func (i *Index) Compact() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	_, err := i.db.Exec(`INSERT INTO notes_fts(notes_fts) VALUES('optimize')`)
	return err
}

// BulkLoad switches how FTS5 merges the segments of the full-text index:
// on, for a scan that writes most of the vault, it merges none of them as
// the batches go in, and a level only when it holds 64; off, its defaults,
// a little at every write and a level at 16. Merging as it went, a bulk
// load merged the same rows again and again: on a vault of 30,000 notes,
// in native SQLite, a fifth to nearly half of the load. Compact, at the end,
// merges them once.
func (i *Index) BulkLoad(on bool) error {
	automerge, crisismerge := 4, 16
	if on {
		automerge, crisismerge = 0, 64
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, err := i.db.Exec(`INSERT INTO notes_fts(notes_fts, rank) VALUES('automerge', ?)`, automerge); err != nil {
		return err
	}
	_, err := i.db.Exec(`INSERT INTO notes_fts(notes_fts, rank) VALUES('crisismerge', ?)`, crisismerge)
	return err
}

// upsertLocked writes the note in one transaction (upsertTx).
func (i *Index) upsertLocked(e Extracted, resolve bool) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()

	sqlTx, err := i.db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	tx := newPrepTx(sqlTx, i.stmts)
	counted, err := i.countText(tx, e.Path, func() error { return upsertTx(tx, e, resolve) })
	if err != nil {
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return err
	}
	counted()
	return nil
}

// Extracted is what an upsert stores of a note that its text alone decides:
// the title, links, tags, fields, importance, hash and FTS columns. Taking
// it needs no database and no lock, so a bulk load extracts notes on every
// core while one goroutine writes them (Vault.Scan).
type Extracted struct {
	NoteDoc
	title      string
	links      []parser.WikiLinkRef
	tags       []string
	fields     []fieldRow
	importance int
	hash       string
	ftsMeta    string
	ftsBody    string
}

// Extract reads from the note's text what an upsert of it stores.
func Extract(n NoteDoc) Extracted {
	e := Extracted{NoteDoc: n, title: n.Title, hash: ContentHash(n)}
	var frontTitle string
	var fm parser.Frontmatter
	e.links, e.tags, frontTitle, e.ftsBody, fm = extractForPath(n.Path, n.Body)
	if frontTitle != "" {
		e.title = frontTitle
	}
	// The links of the frontmatter's values count as links too, each with
	// its field (IMP-127 iteration 2): backlinks, graph and views see them.
	e.links = append(e.links, fm.Links()...)
	e.fields = extractFields(fm, e.tags)
	e.importance = fm.Importance()
	// The frontmatter's links as their words too (IMP-120); the fields and
	// the frontmatter links above read the text as written.
	e.ftsMeta = parser.SearchText(fm.Raw())
	return e
}

// upsertTx writes the note's rows in tx, replacing those of the same path.
// With resolve, its links are stored with their target_path and the inbound
// links are resolved; without, the links stay unresolved for a ResolveAll.
func upsertTx(tx prepTx, e Extracted, resolve bool) error {
	n, title := e.NoteDoc, e.title
	var id int64
	var was string // the title it had
	switch err := tx.QueryRow(`SELECT id, title FROM notes WHERE path = ?`, n.Path).Scan(&id, &was); err {
	case nil:
		if _, err := tx.Exec(`DELETE FROM notes_fts WHERE rowid = ?`, id); err != nil {
			return err
		}
	case sql.ErrNoRows:
	default:
		return err
	}

	res, err := tx.Exec(`
        INSERT INTO notes(path, name, title, mtime, size, importance, hash) VALUES(?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(path) DO UPDATE SET name=excluded.name, title=excluded.title, mtime=excluded.mtime,
            size=excluded.size, importance=excluded.importance, hash=excluded.hash
    `, n.Path, noteName(n.Path), title, n.ModTime, n.Size, e.importance, e.hash)
	if err != nil {
		return err
	}
	// The row keeps its id when it was there; a new one has the id the
	// insert gave it.
	if id == 0 {
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM links WHERE src_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tags WHERE note_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM note_fields WHERE note_id = ?`, id); err != nil {
		return err
	}

	for _, l := range e.links {
		var targetPath any
		if resolve {
			// Read through tx: it sees this note's new row, so a link to
			// the note itself (by path, title or basename) resolves too.
			first, err := resolveStored(tx, n.Path, l.Target)
			if err != nil {
				return err
			}
			targetPath = nullable(first)
		}
		if _, err := tx.Exec(`INSERT INTO links(src_id, target, target_key, target_path, alias, field) VALUES(?,?,?,?,?,?)`,
			id, l.Target, targetKey(l.Target), targetPath, l.Alias, nullable(l.Field)); err != nil {
			return err
		}
	}
	for _, t := range e.tags {
		if _, err := tx.Exec(`INSERT INTO tags(note_id, tag) VALUES(?,?)`, id, t); err != nil {
			return err
		}
	}

	for _, f := range e.fields {
		if _, err := tx.Exec(`INSERT INTO note_fields(note_id, key, value, num, date, source) VALUES(?,?,?,?,?,?)`,
			id, f.key, f.value, f.num, f.date, f.source); err != nil {
			return err
		}
	}
	// Who created and last modified it, from the audit log (authors.go).
	if err := addAuthorFields(tx, id, n.Path, e.fields); err != nil {
		return err
	}

	if _, err := tx.Exec(`INSERT INTO notes_fts(rowid, title, meta, body) VALUES(?,?,?,?)`,
		id, title, e.ftsMeta, e.ftsBody); err != nil {
		return err
	}

	if resolve {
		if err := resolveInbound(tx, n.Path, n.Title, title); err != nil {
			return err
		}
		if was != "" && was != title {
			return resolveOldTitle(tx, n.Path, was)
		}
	}
	return nil
}

// resolveOldTitle resolves again the links by title to the note, once it has
// another: they stayed on it until the next boot.
func resolveOldTitle(tx prepTx, path, was string) error {
	key := strings.ToLower(strings.TrimSpace(was))
	if _, _, err := reresolveLinks(tx, qLinksTo+` AND l.target_key = ?`, path, key); err != nil {
		return err
	}
	_, _, err := reresolveLinks(tx, qLinksByAlt+` AND a.target_key = ?`, path, key)
	return err
}

// qLinksTo selects, for reresolveLinks, the links whose target_path is a note
// (its path).
const qLinksTo = `SELECT l.rowid, l.target, l.target_path, n.path
	FROM links l CROSS JOIN notes n ON n.id = l.src_id WHERE l.target_path = ?`

func (i *Index) Delete(path string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	defer i.changed()

	sqlTx, err := i.db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	tx := newPrepTx(sqlTx, i.stmts)

	var id int64 // INTEGER PRIMARY KEY: never NULL
	if err := tx.QueryRow(`SELECT id FROM notes WHERE path = ?`, path).Scan(&id); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	counted, err := i.countText(tx, path, func() error {
		if _, err := tx.Exec(`DELETE FROM notes_fts WHERE rowid = ?`, id); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM notes WHERE path = ?`, path)
		return err
	})
	if err != nil {
		return err
	}
	// The links that reached this note resolve again without it: another
	// note may answer them, as the note's new path does in a rename, which
	// indexes the new path before deleting the old one. Clearing them left
	// them unresolved until the next boot (BUG-081).
	if _, _, err := reresolveLinks(tx, qLinksTo, path); err != nil {
		return err
	}
	// And those it was another answer of.
	if _, _, err := reresolveLinks(tx, qLinksByAlt, path); err != nil {
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return err
	}
	counted()
	return nil
}

// Resolve returns the note path the index links target to from the note at
// from, or "" when the target reaches no note: the resolution of the links
// table. Of from only the project counts: "p/_" resolves as a note of p
// would, "" as one of no project.
func (i *Index) Resolve(from, target string) string {
	return resolveTarget(prepDB{i.stmts}, from, target, nil)
}

// ResolveVisible is Resolve for a reader who sees the notes visible lets
// through (nil, every one): a note it does not see is passed over as one that
// is not there, and the target reaches the next that answers it (BUG-179).
func (i *Index) ResolveVisible(from, target string, visible func(path string) bool) string {
	return resolveTarget(prepDB{i.stmts}, from, target, visible)
}

// ownFolder is the folder of the project of the note at p, with its slash:
// "a/" for a/b/c.md, "" for a note at the root of the vault.
func ownFolder(p string) string { return p[:strings.IndexByte(p, '/')+1] }

// rowQuerier is what resolveTarget reads through: the database, or the
// transaction of an Upsert, which sees the note being written.
type rowQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// The queries of resolveTarget, one per step. Each one is served by an
// index (TestResolveQueriesUseIndexes): they run for the links of every
// write, and a scan of notes there made each write cost more as the vault
// grew (BUG-121). notes_title_lower serves the title, notes_name the file
// name, which the basename match needs before its LIKE. Of the notes that
// match, in the order of their paths, those in the folder given (twice)
// before the others: every note is in "". The last argument is how many, -1
// for all of them (eachNote).
const (
	qNoteByPath  = `SELECT path FROM notes WHERE path = ? LIMIT ?`
	qNoteByTitle = `SELECT path FROM notes WHERE lower(title) = lower(?)
		ORDER BY substr(path, 1, length(?)) = ? DESC, path LIMIT ?`
	qNoteByName = `SELECT path FROM notes WHERE name = ? AND (lower(path) LIKE ? ESCAPE '\' OR lower(path) = ?)
		ORDER BY substr(path, 1, length(?)) = ? DESC, path LIMIT ?`
)

// eachNote gives yield the notes that query, one of the above, finds, in
// order, at most limit (-1, all of them), until it says stop; it tells
// whether it did.
func eachNote(q rowQuerier, limit int, yield func(path string) bool, query string, args ...any) bool {
	rows, err := q.Query(query, append(args, limit)...)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return false
		}
		if yield(p) {
			return true
		}
	}
	return false
}

// resolveTarget maps the target of a [[wiki-link]] in the note at from to a
// note path: the first of its answers. A note visible does not let through is
// as one that is not there; nil lets every one through.
func resolveTarget(q rowQuerier, from, target string, visible func(path string) bool) string {
	limit := -1
	if visible == nil {
		limit = 1 // the first match of each step is enough
	}
	var got string
	answers(q, from, target, limit, func(p string) bool {
		if visible != nil && !visible(p) {
			return false
		}
		got = p
		return true
	})
	return got
}

// answers gives yield the notes that answer the target of a [[wiki-link]] in
// the note at from, best first, until it says stop: by exact path, title
// (case-insensitive), or basename (case-insensitive). A title or a basename
// reaches the notes of from's project first, by either, then the other
// projects' (BUG-169): names such as README or log are in every project, and
// the link went to the first of them all. Each query gives at most limit
// notes (-1, all); a note may come twice.
func answers(q rowQuerier, from, target string, limit int, yield func(path string) bool) {
	// [[note#heading]] links to a heading INSIDE the note (Obsidian
	// semantics): resolve the path part, the fragment is presentation-level.
	// Without this strip every fragment link stayed unresolved — invisible to
	// backlinks/graph and flagged broken by lint (BUG-025). The markdown
	// renderer already strips it independently (parser/markdown.go).
	t := linkTarget(target)
	if t == "" {
		// pure [[#heading]] self-link: no cross-note edge to record.
		return
	}
	// 1. exact path match (verbatim, then with each note extension; markdown
	// wins ties because .md precedes .html in noteExts).
	if eachNote(q, limit, yield, qNoteByPath, t) {
		return
	}
	for _, e := range noteExts {
		if eachNote(q, limit, yield, qNoteByPath, t+e) {
			return
		}
	}
	// 2. title match, the other projects' kept for the end
	own := ownFolder(from)
	var elsewhere []string
	ownFirst := func(p string) bool {
		if strings.HasPrefix(p, own) {
			return yield(p)
		}
		elsewhere = append(elsewhere, p)
		return false
	}
	if eachNote(q, limit, ownFirst, qNoteByTitle, t, own, own) {
		return
	}
	// 3. basename match across note extensions (.md before .html). "_" and
	// "%" are literal characters in a link target, so they are escaped for
	// LIKE; ORDER BY keeps a multi-match deterministic. A path the LIKE
	// matches ends with the target's last segment and the extension, so its
	// name is that, in lower case: the index on name finds the few notes
	// the LIKE has to read.
	lowerT := strings.ToLower(t)
	likeT := likeEscaper.Replace(lowerT)
	lastT := lowerT[strings.LastIndexByte(lowerT, '/')+1:]
	for _, e := range noteExts {
		if eachNote(q, limit, ownFirst, qNoteByName, lastT+e, "%/"+likeT+e, lowerT+e, own, own) {
			return
		}
	}
	for _, p := range elsewhere {
		if yield(p) {
			return
		}
	}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// resolveChunk is how many links ResolveAll resolves in one transaction,
// under the lock: a write waits for one chunk, not for the whole vault.
var resolveChunk = 5000

// ResolveAll resolves every link of the index again, as the boot scan needs
// once its notes are in: the links of the notes it wrote, unresolved, and
// the links a note it wrote or dropped now answers. A link whose note is the
// same is not written, so a restart with nothing changed writes nothing;
// it did one commit per note of the vault, every link written again.
func (i *Index) ResolveAll() error {
	defer i.changed()
	var after int64
	for {
		n, last, err := i.resolveLinksAfter(after)
		if err != nil {
			return err
		}
		if n < resolveChunk {
			return i.dropStaleAlts()
		}
		after = last
	}
}

// resolveLinksAfter resolves, in one transaction, the resolveChunk links
// that follow the rowid after.
func (i *Index) resolveLinksAfter(after int64) (int, int64, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	sqlTx, err := i.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer sqlTx.Rollback()
	n, last, err := reresolveLinks(newPrepTx(sqlTx, i.stmts),
		`SELECT l.rowid, l.target, COALESCE(l.target_path, ''), n.path
		FROM links l CROSS JOIN notes n ON n.id = l.src_id WHERE l.rowid > ? ORDER BY l.rowid LIMIT ?`, after, resolveChunk)
	if err != nil {
		return 0, 0, err
	}
	return n, last, sqlTx.Commit()
}
