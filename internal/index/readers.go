package index

import (
	"encoding/json"
	"slices"
	"strings"
)

// The links as a reader sees them (BUG-183). links.target_path is one for
// everybody: the first note that answers the target. A reader who may not
// learn of that note is told what the link would reach without it, or where
// a link does not go tells that a note is there. What it would reach is in
// link_alts, written with target_path; what a reader sees is worked out when
// it asks, and costs nothing to one who sees every note.

// View is what a reader sees of the vault; nil, all of it. Each answer
// depends on the project of the path alone. Reads says which notes it may
// read, Knows which it may learn of from a link that reaches them: those,
// and the ones that are no secret. Either is nil for every note.
type View struct {
	Reads func(path string) bool
	Knows func(path string) bool
}

func (v *View) reads(path string) bool { return v == nil || v.Reads == nil || v.Reads(path) }

// knows is Knows for the functions that take it apart, nil for every note.
func (v *View) knows() func(path string) bool {
	if v == nil {
		return nil
	}
	return v.Knows
}

// qLinksByAlt selects, for reresolveLinks, the links that a note (its path)
// is another answer of.
const qLinksByAlt = `SELECT DISTINCT l.rowid, l.target, COALESCE(l.target_path, ''), n.path
	FROM link_alts a CROSS JOIN links l ON l.target_key = a.target_key AND l.target = a.target
	CROSS JOIN notes n ON n.id = l.src_id
	WHERE a.target_path = ? AND substr(n.path, 1, instr(n.path, '/')) = a.folder`

// resolveStored is resolveTarget for a link that is written: its first
// answer, "" for none, once the others are in link_alts. A link that stays
// in its project has none that count: whoever reads it reads its target.
// What link_alts had for such a link is left there, and says nothing: a
// reader looks there only for a link to a note it does not know of.
func resolveStored(tx prepTx, from, target string) (string, error) {
	first := resolveTarget(tx, from, target, nil)
	own := ownFolder(from)
	if first == "" || own != "" && strings.HasPrefix(first, own) {
		return first, nil
	}
	var alts []string
	seen := []string{ownFolder(first)}
	answers(tx, from, target, -1, func(p string) bool {
		folder := ownFolder(p)
		if slices.Contains(seen, folder) {
			return false
		}
		seen = append(seen, folder)
		alts = append(alts, p)
		return own != "" && folder == own
	})
	return first, storeAlts(tx, own, target, alts)
}

// storeAlts writes the other answers of target in the notes of folder, when
// they are not the ones there.
func storeAlts(tx prepTx, folder, target string, alts []string) error {
	key := targetKey(target)
	rows, err := tx.Query(`SELECT target_path FROM link_alts WHERE target_key = ? AND target = ? AND folder = ? ORDER BY rank`,
		key, target, folder)
	if err != nil {
		return err
	}
	var was []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return err
		}
		was = append(was, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil || slices.Equal(was, alts) {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM link_alts WHERE target_key = ? AND target = ? AND folder = ?`, key, target, folder); err != nil {
		return err
	}
	for rank, p := range alts {
		if _, err := tx.Exec(`INSERT INTO link_alts(target_key, target, folder, rank, target_path) VALUES(?,?,?,?,?)`,
			key, target, folder, rank, p); err != nil {
			return err
		}
	}
	return nil
}

// dropStaleAlts removes the rows of link_alts that no link has any more.
func (i *Index) dropStaleAlts() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	_, err := i.db.Exec(`DELETE FROM link_alts WHERE NOT EXISTS (
		SELECT 1 FROM links l CROSS JOIN notes n ON n.id = l.src_id
		WHERE l.target_key = link_alts.target_key AND l.target = link_alts.target
		AND substr(n.path, 1, instr(n.path, '/')) = link_alts.folder)`)
	return err
}

// movedLink is a link that reaches, for a reader, the note at to and not the
// one of its target_path.
type movedLink struct {
	srcID      int64
	src, title string // the note that holds it
	field, to  string
}

// altGroup is what the rows of link_alts are for: a target, in the notes of
// a project.
type altGroup struct{ key, target, folder string }

// The groups with their rows, in order: all of them, or those that a note of
// a JSON list is in.
const (
	altsAll = `SELECT target_key, target, folder, target_path FROM link_alts ORDER BY target_key, target, folder, rank`
	altsTo  = `SELECT a.target_key, a.target, a.folder, a.target_path
		FROM (SELECT DISTINCT target_key, target, folder FROM link_alts
			WHERE target_path IN (SELECT value FROM json_each(?))) g
		CROSS JOIN link_alts a ON a.target_key = g.target_key AND a.target = g.target AND a.folder = g.folder
		ORDER BY a.target_key, a.target, a.folder, a.rank`
)

// movedLinks gives the links whose target_path known does not let through and
// that reach another note it does; of these, the ones that reach a note of
// to, unless it is nil. None for a nil known, a reader who sees every note.
// The notes that hold them may be any: the caller leaves out those its
// reader does not read.
func (i *Index) movedLinks(known func(path string) bool, to []string) ([]movedLink, error) {
	if known == nil {
		return nil, nil
	}
	reach, err := i.knownAlts(known, to)
	if err != nil || len(reach) == 0 {
		return nil, err
	}
	// The links of those groups, once each.
	groups := make([][3]string, 0, len(reach))
	for g := range reach {
		groups = append(groups, [3]string{g.key, g.target, g.folder})
	}
	list, err := json.Marshal(groups)
	if err != nil {
		return nil, err
	}
	rows, err := prepDB{i.stmts}.Query(`SELECT g.value ->> 0, g.value ->> 1, g.value ->> 2, s.id, s.path, s.title, COALESCE(l.field, ''), l.target_path
		FROM json_each(?) g CROSS JOIN links l ON l.target_key = g.value ->> 0 AND l.target = g.value ->> 1
		CROSS JOIN notes s ON s.id = l.src_id
		WHERE l.target_path <> '' AND substr(s.path, 1, instr(s.path, '/')) = g.value ->> 2
		AND (g.value ->> 2 = '' OR substr(l.target_path, 1, length(g.value ->> 2)) <> g.value ->> 2)`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []movedLink
	for rows.Next() {
		var g altGroup
		var m movedLink
		var first string
		if err := rows.Scan(&g.key, &g.target, &g.folder, &m.srcID, &m.src, &m.title, &m.field, &first); err != nil {
			return nil, err
		}
		if m.to = reach[g]; !known(first) {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// knownAlts gives, for each group of link_alts, the first of its notes that
// known lets through; with to, only where that is a note of it.
func (i *Index) knownAlts(known func(path string) bool, to []string) (map[altGroup]string, error) {
	query, args := altsAll, []any(nil)
	if to != nil {
		list, err := json.Marshal(to)
		if err != nil {
			return nil, err
		}
		query, args = altsTo, []any{string(list)}
	}
	rows, err := prepDB{i.stmts}.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	wanted := make(map[string]bool, len(to))
	for _, p := range to {
		wanted[p] = true
	}
	out := map[altGroup]string{}
	var done altGroup
	settled := false // done has its note
	for rows.Next() {
		var g altGroup
		var p string
		if err := rows.Scan(&g.key, &g.target, &g.folder, &p); err != nil {
			return nil, err
		}
		if settled && g == done {
			continue
		}
		if settled = known(p); settled {
			done = g
			if to == nil || wanted[p] {
				out[g] = p
			}
		}
	}
	return out, rows.Err()
}

// backlinkCounts counts, for each of paths (pathList, the same as JSON), the
// other notes v reads that link to it as v sees the links. For a reader who
// sees it all, one row a note; for another the counts come by the project of
// the linking notes, which says whether v reads them.
func (i *Index) backlinkCounts(paths []string, pathList string, v *View) (map[string]int, error) {
	db := prepDB{i.stmts}
	query := `
        SELECT l.target_path, '', COUNT(DISTINCT l.src_id)
        FROM links l JOIN notes s ON s.id = l.src_id
        WHERE l.target_path IN (SELECT value FROM json_each(?)) AND s.path <> l.target_path
        GROUP BY l.target_path`
	if v != nil {
		query = `
        SELECT l.target_path, MIN(s.path), COUNT(DISTINCT l.src_id)
        FROM links l JOIN notes s ON s.id = l.src_id
        WHERE l.target_path IN (SELECT value FROM json_each(?)) AND s.path <> l.target_path
        GROUP BY l.target_path, substr(s.path, 1, instr(s.path, '/'))`
	}
	out := map[string]int{}
	rows, err := db.Query(query, pathList)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p, src string
		var n int
		if err := rows.Scan(&p, &src, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if v.reads(src) {
			out[p] += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	moved, err := i.movedLinks(v.knows(), paths)
	if err != nil {
		return nil, err
	}
	type edge struct {
		src int64
		to  string
	}
	counted := map[edge]bool{}
	for _, m := range moved {
		e := edge{m.srcID, m.to}
		if counted[e] || m.src == m.to || !v.reads(m.src) {
			continue
		}
		counted[e] = true
		// Another link of the note may reach it already.
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM links WHERE src_id = ? AND target_path = ?`, m.srcID, m.to).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			out[m.to]++
		}
	}
	return out, nil
}

// movedSources gives the notes that, for v, link to one of paths from field
// (LinksField, from anywhere) with a link whose target_path is another note,
// as a JSON list of ids; "" for none.
func (i *Index) movedSources(field string, paths []string, v *View) (string, error) {
	moved, err := i.movedLinks(v.knows(), paths)
	if err != nil {
		return "", err
	}
	var ids []int64
	for _, m := range moved {
		if (field == LinksField || field == m.field) && !slices.Contains(ids, m.srcID) {
			ids = append(ids, m.srcID)
		}
	}
	if ids == nil {
		return "", nil
	}
	list, err := json.Marshal(ids)
	return string(list), err
}
