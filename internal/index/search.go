package index

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// SearchHit is one ranked search result.
type SearchHit struct {
	Path    string
	Title   string
	Snippet string // contains <mark>…</mark> tags; treat as trusted HTML in templates
	// Score is relative to the best hit of the same response (1 = best);
	// it is not comparable across searches.
	Score float64
	// Why names the signals behind Score: title match, backlinks,
	// importance, recency, pinned, archived, fused phrasings.
	Why []string
	// Missing lists the words of the query a partial hit's note lacks
	// (partial.go), as Why says them; nil for a note with every word.
	Missing []string
}

// Search runs a ranked FTS query over the whole vault. Plain user input is
// sanitized (every word quoted, prefix-matched, ANDed), and partial hits
// follow when the full ones fall short (partial.go). Callers that filter
// by project or access use SearchWith, which applies the filter before the
// limit.
func (i *Index) Search(q string, limit int) ([]SearchHit, error) {
	return i.SearchWith(q, SearchOptions{Limit: limit})
}

type NoteRow struct {
	ID    int64
	Path  string
	Title string
}

func (i *Index) Note(path string) (*NoteRow, error) {
	var n NoteRow
	err := i.db.QueryRow(`SELECT id, path, title FROM notes WHERE path = ?`, path).
		Scan(&n.ID, &n.Path, &n.Title)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// NotesByPrefix returns notes whose vault-relative path starts with prefix
// followed by "/". An empty prefix returns all notes.
func (i *Index) NotesByPrefix(prefix string) ([]NoteRow, error) {
	if prefix == "" {
		return i.AllNotes()
	}
	return i.noteRows(`SELECT id, path, title FROM notes WHERE path LIKE ? ESCAPE '\' ORDER BY path`, likeUnder(prefix))
}

// NotesAtOrUnder returns the note at p and the notes under p + "/", by
// path. LIKE ignores ASCII case: a caller wanting the exact folder filters
// the rows again.
func (i *Index) NotesAtOrUnder(p string) ([]NoteRow, error) {
	return i.noteRows(`SELECT id, path, title FROM notes WHERE path = ? OR path LIKE ? ESCAPE '\' ORDER BY path`, p, likeUnder(p))
}

// noteRows runs a query of id, path and title.
func (i *Index) noteRows(query string, args ...any) ([]NoteRow, error) {
	rows, err := i.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NoteRow
	for rows.Next() {
		var n NoteRow
		if err := rows.Scan(&n.ID, &n.Path, &n.Title); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// FolderStats counts what a folder holds: its notes (at any depth), their
// total size in bytes, and how many are larger than over.
type FolderStats struct {
	Notes int
	Bytes int64
	Over  int
}

// FolderStats returns the stats of the notes under prefix + "/".
func (i *Index) FolderStats(prefix string, over int64) (FolderStats, error) {
	like := likeUnder(prefix)
	var st FolderStats
	err := i.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(size), 0), COALESCE(SUM(size > ?), 0) FROM notes WHERE path LIKE ? ESCAPE '\'`,
		over, like,
	).Scan(&st.Notes, &st.Bytes, &st.Over)
	return st, err
}

// NoteCount is the number of indexed notes, for the health probe.
func (i *Index) NoteCount() (int, error) {
	var n int
	err := i.db.QueryRow(`SELECT COUNT(*) FROM notes`).Scan(&n)
	return n, err
}

func (i *Index) AllNotes() ([]NoteRow, error) {
	return i.noteRows(`SELECT id, path, title FROM notes ORDER BY path`)
}

type TagCount struct {
	Tag   string
	Count int
}

func (i *Index) Tags() ([]TagCount, error) {
	return i.tagCounts(`SELECT tag, COUNT(*) c FROM tags GROUP BY tag ORDER BY c DESC, tag`)
}

// tagCounts runs a query of tag and count.
func (i *Index) tagCounts(query string, args ...any) ([]TagCount, error) {
	rows, err := i.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TagCount
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TagsByProject returns tag counts limited to notes whose path starts with
// `<project>/`. Equivalent to Tags() filtered server-side; used by
// memory_bootstrap to compute per-project top tags without loading every note.
func (i *Index) TagsByProject(project string) ([]TagCount, error) {
	if project == "" {
		return i.Tags()
	}
	like := likeUnder(project)
	return i.tagCounts(`
        SELECT t.tag, COUNT(*) c
        FROM tags t JOIN notes n ON n.id = t.note_id
        WHERE n.path LIKE ? ESCAPE '\'
        GROUP BY t.tag
        ORDER BY c DESC, t.tag
    `, like)
}

// RecentNote carries the mtime so agents can tell "what changed since X".
type RecentNote struct {
	Path  string
	Title string
	Mtime int64
}

// RecentNotes returns notes ordered by descending mtime, optionally scoped to
// a project (top-level folder) and to mtime >= since, without the notes of
// the projects in exclude. An empty project matches all notes; a since of
// 0 means "no lower bound".
func (i *Index) RecentNotes(project string, since int64, limit int, exclude ...string) ([]RecentNote, error) {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	var projects []string
	if project != "" {
		projects = []string{project}
	}
	scope, args := scopeClause(projects, exclude)
	rows, err := i.db.Query(
		`SELECT n.path, n.title, n.mtime FROM notes n WHERE n.mtime >= ?`+scope+` ORDER BY n.mtime DESC, n.path LIMIT ?`,
		append(append([]any{since}, args...), limit)...,
	)
	if err != nil {
		return nil, err
	}
	return scanRecent(rows)
}

// RecentNotesIn is RecentNotes over a list of projects: nil means every
// note, an empty list none. The list goes in the query, so a caller who
// sees a few projects gets their latest notes and not the vault's latest
// with the others filtered out after the LIMIT (IMP-160, S2-13).
func (i *Index) RecentNotesIn(projects []string, limit int) ([]RecentNote, error) {
	if projects != nil && len(projects) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	scope, args := scopeClause(projects, nil)
	rows, err := i.db.Query(
		`SELECT n.path, n.title, n.mtime FROM notes n WHERE 1=1`+scope+` ORDER BY n.mtime DESC, n.path LIMIT ?`,
		append(args, limit)...,
	)
	if err != nil {
		return nil, err
	}
	return scanRecent(rows)
}

func scanRecent(rows *sql.Rows) ([]RecentNote, error) {
	defer rows.Close()
	var out []RecentNote
	for rows.Next() {
		var n RecentNote
		if err := rows.Scan(&n.Path, &n.Title, &n.Mtime); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// closedNoteExpr is the single SQL definition of a "closed" note — one tagged
// status:done or status:archived — shared by StaleNotes and MaintenanceCounts,
// so the memory_stale tool and the bootstrap maintenance digest cannot drift
// on what they exclude. It expects the notes table to be aliased as n.
const closedNoteExpr = `EXISTS (SELECT 1 FROM tags t WHERE t.note_id = n.id AND t.tag IN ('status:done', 'status:archived'))`

// StaleNote is a RecentNote annotated with whether the note is closed (see
// closedNoteExpr): closed notes age by design, and the flag lets callers tell
// archive candidates from plans that are simply finished.
type StaleNote struct {
	RecentNote
	Closed bool
}

// StaleNotes is the inverse of RecentNotes: it returns notes whose mtime is
// strictly less than `before`, in ascending mtime order (oldest first),
// optionally scoped to a project prefix. Used by the memory_stale MCP tool to
// surface archive candidates. With excludeClosed the result is exactly the set
// MaintenanceCounts counts as stale; without it every old note is returned,
// flagged Closed where applicable.
func (i *Index) StaleNotes(project string, before int64, limit int, excludeClosed bool) ([]StaleNote, error) {
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	q := `SELECT n.path, n.title, n.mtime, ` + closedNoteExpr + ` FROM notes n WHERE n.mtime < ?`
	args := []any{before}
	if project != "" {
		like := likeUnder(project)
		q += ` AND n.path LIKE ? ESCAPE '\'`
		args = append(args, like)
	}
	if excludeClosed {
		q += ` AND NOT ` + closedNoteExpr
	}
	q += ` ORDER BY n.mtime ASC, n.path LIMIT ?`
	args = append(args, limit)

	rows, err := i.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StaleNote
	for rows.Next() {
		var n StaleNote
		if err := rows.Scan(&n.Path, &n.Title, &n.Mtime, &n.Closed); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (i *Index) NotesByTag(tag string) ([]NoteRow, error) {
	return i.noteRows(`
        SELECT n.id, n.path, n.title
        FROM notes n JOIN tags t ON t.note_id = n.id
        WHERE t.tag = ?
        ORDER BY n.path
    `, tag)
}

// ImportanceRow is a note with its frontmatter importance (1..5, 3 when
// absent or unparseable).
type ImportanceRow struct {
	Path       string
	Title      string
	Importance int
}

// NotesByImportance returns a project's notes whose importance is at least
// minLevel, highest first, then by path.
func (i *Index) NotesByImportance(project string, minLevel int) ([]ImportanceRow, error) {
	rows, err := i.db.Query(`SELECT path, title, importance FROM notes
        WHERE path LIKE ? ESCAPE '\' AND importance >= ?
        ORDER BY importance DESC, path`, likeUnder(project), minLevel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImportanceRow
	for rows.Next() {
		var r ImportanceRow
		if err := rows.Scan(&r.Path, &r.Title, &r.Importance); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// NotesByTagInProject is NotesByTag constrained to notes under the given
// project prefix. Empty project falls back to NotesByTag.
func (i *Index) NotesByTagInProject(tag, project string) ([]NoteRow, error) {
	if project == "" {
		return i.NotesByTag(tag)
	}
	like := likeUnder(project)
	return i.noteRows(`
        SELECT n.id, n.path, n.title
        FROM notes n JOIN tags t ON t.note_id = n.id
        WHERE t.tag = ? AND n.path LIKE ? ESCAPE '\'
        ORDER BY n.path
    `, tag, like)
}

// NotesOfType returns the notes of type t under project, every project
// when it is empty, by path. The type is the one parser.HasType and
// memory_query read (IMP-247): the frontmatter's type, a scalar or a list's
// items, or without the key a tag type:<t>, whatever the case.
func (i *Index) NotesOfType(t, project string) ([]NoteRow, error) {
	q := `SELECT n.id, n.path, n.title FROM notes n
        WHERE EXISTS (SELECT 1 FROM note_fields f
            WHERE f.note_id = n.id AND f.key = 'type' AND f.value = ? COLLATE NOCASE)`
	args := []any{t}
	if project != "" {
		q += ` AND n.path LIKE ? ESCAPE '\'`
		args = append(args, likeUnder(project))
	}
	return i.noteRows(q+` ORDER BY n.path`, args...)
}

// MaintenanceCounts returns the cheap per-project grooming signals served by
// the bootstrap maintenance digest (ADR-019): the number of unresolved
// wikilinks leaving the project's notes, and the number of notes older than
// staleBefore that are not closed (closedNoteExpr: tagged status:done or
// status:archived — closed plans and archived notes age by design and would
// drown the signal; memory_stale with exclude_closed lists exactly them).
// Both are single indexed queries — the digest's cost budget forbids content
// scans.
//
// excludeSuffixes drops targets by extension: the index resolves note targets
// only, so attachment embeds (![[<hash>.webp]]) are always "unresolved" here
// even when the file exists and renders — counting them inflated a real
// vault's digest by ~138 phantom broken links. Genuinely missing embeds are
// the (fs-aware, on-demand) broken-wikilink lint rule's job. Same-note links
// ([[#heading]], see IsSelfLink) and scaffold placeholders in templates
// ([[{{PROJECT}}/...]], see IsPlaceholder) are unresolved by design too and
// never count. A suffix is literal text, not empty, matched in any case.
//
// For a reader who sees only the notes visible lets through (nil, every one),
// a link that reaches another note counts as one that reaches none
// (BUG-179): of the project's links, those into other projects are resolved
// again.
func (i *Index) MaintenanceCounts(project string, staleBefore int64, excludeSuffixes []string, visible func(path string) bool) (brokenLinks, staleCount int, err error) {
	like := likeUnder(project)

	// The project's notes first, then their links (CROSS JOIN keeps that
	// order): the vault's unresolved links far outnumber one project's
	// links. The suffixes are compared on the target's last characters,
	// one IN per length, instead of a LIKE each.
	brokenQ := `SELECT COUNT(*) FROM notes CROSS JOIN links ON links.src_id = notes.id
		 WHERE notes.path LIKE ? ESCAPE '\' AND links.target_path IS NULL
		 AND ltrim(links.target) NOT LIKE '#%'
		 AND links.target NOT LIKE '%{{%}}%'`
	args := []any{like}
	byLen := map[int][]any{}
	var lens []int
	for _, suf := range excludeSuffixes {
		n := utf8.RuneCountInString(suf)
		if byLen[n] == nil {
			lens = append(lens, n)
		}
		byLen[n] = append(byLen[n], strings.ToLower(suf))
	}
	for _, n := range lens {
		brokenQ += fmt.Sprintf(` AND lower(substr(links.target, -%d)) NOT IN (%s)`, n, placeholders(len(byLen[n])))
		args = append(args, byLen[n]...)
	}
	if err = i.db.QueryRow(brokenQ, args...).Scan(&brokenLinks); err != nil {
		return 0, 0, err
	}
	if visible != nil {
		unseen, err := i.unseenLinks(project, visible)
		if err != nil {
			return 0, 0, err
		}
		for _, target := range unseen {
			low := strings.ToLower(target)
			if !slices.ContainsFunc(excludeSuffixes, func(suf string) bool { return strings.HasSuffix(low, strings.ToLower(suf)) }) {
				brokenLinks++
			}
		}
	}

	if err = i.db.QueryRow(
		`SELECT COUNT(*) FROM notes n
		 WHERE n.path LIKE ? ESCAPE '\' AND n.mtime < ? AND NOT `+closedNoteExpr,
		like, staleBefore,
	).Scan(&staleCount); err != nil {
		return 0, 0, err
	}
	return brokenLinks, staleCount, nil
}

// unseenLinks returns the targets of the project's links that reach a note
// only for who sees the notes visible does not let through.
func (i *Index) unseenLinks(project string, visible func(path string) bool) ([]string, error) {
	like := likeUnder(project)
	rows, err := i.db.Query(`SELECT notes.path, links.target, links.target_path
		 FROM notes CROSS JOIN links ON links.src_id = notes.id
		 WHERE notes.path LIKE ? ESCAPE '\' AND links.target_path NOT LIKE ? ESCAPE '\'`, like, like)
	if err != nil {
		return nil, err
	}
	type link struct{ from, target string }
	var hidden []link
	for rows.Next() {
		var l link
		var path string
		if err := rows.Scan(&l.from, &l.target, &path); err != nil {
			rows.Close()
			return nil, err
		}
		if !visible(path) && !IsPlaceholder(l.target) {
			hidden = append(hidden, l)
		}
	}
	rows.Close() // before the resolutions, which take a connection each
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []string
	for _, l := range hidden {
		if i.ResolveVisible(l.from, l.target, visible) == "" {
			out = append(out, l.target)
		}
	}
	return out, nil
}
