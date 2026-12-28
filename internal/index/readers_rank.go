package index

import (
	"cmp"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"modernc.org/sqlite"
)

// The text ranking as a reader sees it (BUG-184). FTS5's bm25 weighs a word
// by how many notes of the whole index have it, and a note's length by the
// mean of them all: for a reader who does not read every note, both told of
// the others, enough to swap two hits. Here bm25 is worked out from the
// notes the reader reads. FTS5 gives no auxiliary function that leaves the
// index's numbers out, and modernc's SQLite no way to add one, so how often
// a phrase is in a note is read back from bm25 itself (occurrences).

// FTS5's constants of bm25 (fts5_aux.c).
const (
	bm25K1     = 1.2
	bm25B      = 0.75
	bm25MinIDF = 1e-6
)

// ftsTokensFunc is the SQL function that gives a note's length in tokens
// from its row of notes_fts_docsize.
const ftsTokensFunc = "gosidian_fts_tokens"

func init() {
	sqlite.MustRegisterDeterministicScalarFunction(ftsTokensFunc, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		sz, _ := args[0].([]byte)
		return sum(varints(sz)), nil
	})
}

// varints reads the SQLite varints of b: seven bits a byte, the high bit set
// on all but the last, big end first. A ninth byte, for a value past 2^56,
// does not come up in counts of tokens.
func varints(b []byte) []int64 {
	var out []int64
	var v int64
	for _, c := range b {
		v = v<<7 | int64(c&0x7f)
		if c < 0x80 {
			out = append(out, v)
			v = 0
		}
	}
	return out
}

func sum(ns []int64) int64 {
	var n int64
	for _, v := range ns {
		n += v
	}
	return n
}

// textSize is how much text a set of notes is: what bm25 takes of it, beside
// the notes a phrase is in.
type textSize struct{ notes, tokens int64 }

func (s textSize) plus(o textSize) textSize {
	return textSize{s.notes + o.notes, s.tokens + o.tokens}
}

// idf is bm25's weight of a phrase in docs of the notes.
func (s textSize) idf(docs int64) float64 {
	// NaN when a write between the two counts left more docs than notes.
	if idf := math.Log((float64(s.notes-docs) + 0.5) / (float64(docs) + 0.5)); idf > 0 {
		return idf
	}
	return bm25MinIDF
}

// norm is what bm25 adds to the occurrences in a note of that many tokens.
func (s textSize) norm(tokens int64) float64 {
	mean := float64(s.tokens) / float64(s.notes)
	return bm25K1 * (1 - bm25B + bm25B*float64(tokens)/mean)
}

// occurrences gives back the weighted occurrences of a phrase in a note from
// two bm25 of the note for that phrase alone: by the column weights, and by
// weights so large (bm25FullExpr) that only the phrase's IDF is left. The weights
// are whole numbers, so rounding takes the divisions' error away, and nothing
// of the index's numbers is left.
func occurrences(bm25, full, norm float64) float64 {
	q := bm25 / full
	return math.Round(q * norm / (1 - q))
}

// bm25FullExpr is bm25Expr with its weights times 1e15.
var bm25FullExpr = fmt.Sprintf("bm25(notes_fts, %.1f, %.1f, %.1f)", weightTitle*1e15, weightMeta*1e15, weightBody*1e15)

// readerText is the text of the notes a reader reads, for one search; nil
// for a reader of the whole vault, whose ranking is FTS5's.
type readerText struct {
	i    *Index
	size textSize
	// where keeps, on alias n, the notes the reader reads.
	where string
	args  []any
}

// readerText is nil when v reads every note.
func (i *Index) readerText(v *View) (*readerText, error) {
	if v == nil || v.Reads == nil {
		return nil, nil
	}
	sizes, err := i.textSizes()
	if err != nil {
		return nil, err
	}
	t := &readerText{i: i}
	var read, unread []string
	for _, p := range slices.Sorted(maps.Keys(sizes)) {
		if v.reads(strings.TrimPrefix(p+"/_", "/")) {
			read = append(read, p)
			t.size = t.size.plus(sizes[p])
		} else {
			unread = append(unread, p)
		}
	}
	// The shorter list, for the test each match goes through.
	if len(read) <= len(unread) {
		in, args := inProjects(read)
		t.where, t.args = " AND "+in, args
	} else if len(unread) > 0 {
		in, args := inProjects(unread)
		t.where, t.args = " AND NOT "+in, args
	}
	return t, nil
}

// inProjects is the test, on alias n, of a note of one of the projects ("",
// of none). Unlike scopeClause's it tells apart two names that differ only
// in case, one of which the reader may not read.
func inProjects(projects []string) (string, []any) {
	tests := []string{"0"}
	var args []any
	for _, p := range projects {
		if p == "" {
			tests = append(tests, "instr(n.path, '/') = 0")
			continue
		}
		// '0' comes right after '/'.
		tests = append(tests, "(n.path >= ? AND n.path < ?)")
		args = append(args, p+"/", p+"0")
	}
	return "(" + strings.Join(tests, " OR ") + ")", args
}

// textSizes gives the text of each project ("", of the notes in none):
// counted at the first search of a reader who does not read every note, under
// the lock of the writes, which keep it from then on (countText). An index
// nobody searches so pays nothing.
func (i *Index) textSizes() (map[string]textSize, error) {
	if m := i.texts.Load(); m != nil {
		return *m, nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if m := i.texts.Load(); m != nil {
		return *m, nil
	}
	rows, err := i.db.Query(`SELECT rtrim(substr(n.path, 1, instr(n.path, '/')), '/'), COUNT(*), SUM(` + ftsTokensFunc + `(d.sz))
		FROM notes n JOIN notes_fts_docsize d ON d.id = n.id GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]textSize{}
	for rows.Next() {
		var p string
		var s textSize
		if err := rows.Scan(&p, &s.notes, &s.tokens); err != nil {
			return nil, err
		}
		m[p] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	i.texts.Store(&m)
	return m, nil
}

// countText runs write, which writes the note at path in tx, and returns
// what keeps textSizes right, to call once the transaction is committed.
// Called with i.mu held.
func (i *Index) countText(tx prepTx, path string, write func() error) (func(), error) {
	sizes := i.texts.Load()
	if sizes == nil {
		return func() {}, write()
	}
	size := func() (textSize, error) {
		var sz []byte
		err := tx.QueryRow(`SELECT d.sz FROM notes n JOIN notes_fts_docsize d ON d.id = n.id WHERE n.path = ?`, path).Scan(&sz)
		if err == sql.ErrNoRows {
			return textSize{}, nil
		}
		return textSize{notes: 1, tokens: sum(varints(sz))}, err
	}
	was, err := size()
	if err != nil {
		return nil, err
	}
	if err := write(); err != nil {
		return nil, err
	}
	is, err := size()
	if err != nil {
		return nil, err
	}
	return func() {
		// A new map: the searches read the old one without a lock.
		m := maps.Clone(*sizes)
		p := topLevel(path)
		m[p] = m[p].plus(textSize{is.notes - was.notes, is.tokens - was.tokens})
		if m[p].notes == 0 {
			delete(m, p)
		}
		i.texts.Store(&m)
	}, nil
}

// docs counts the notes the reader reads that expr matches, kept until the
// index changes: the words of a search come back in its phrasings, in its
// partial hits and in the next searches.
func (t *readerText) docs(expr string) (int64, error) {
	n, err := t.i.plans.remember(t.i.gen.Load(), argsKey("docs\x00"+expr+"\x00"+t.where, t.args), func() (any, error) {
		var n int64
		err := prepDB{t.i.stmts}.QueryRow(`SELECT COUNT(*) FROM notes_fts CROSS JOIN notes n ON n.id = notes_fts.rowid
			WHERE notes_fts MATCH ?`+t.where, append([]any{expr}, t.args...)...).Scan(&n)
		return n, err
	})
	if err != nil {
		return 0, err
	}
	return n.(int64), nil
}

// The queries of candidates, beside the one of the notes found.
var (
	// The averages record of FTS5: the rows, then the tokens of each column.
	qFTSTotals = `SELECT block FROM notes_fts_data WHERE id = 1`
	// The unary + keeps the list of rows from FTS5, as in missingWords.
	qPhrase = `SELECT rowid, ` + bm25Expr + `, ` + bm25FullExpr + ` FROM notes_fts
		WHERE notes_fts MATCH ? AND +rowid IN (SELECT value FROM json_each(?))`
	qNotesByID = `SELECT id, path, title, mtime, importance FROM notes WHERE id IN (SELECT value FROM json_each(?))`
)

// candidates are the notes match finds in the scope, the best of them by the
// reader's bm25, at most pool. One transaction reads them, for the index's
// numbers to be those FTS5 ranked with.
func (t *readerText) candidates(match string, parts []queryPart, scope string, scopeArgs []any, pool int) ([]*candidate, error) {
	// Before the transaction, which holds a connection: a search that waits
	// for a second one could wait for others that do the same.
	type weighed struct {
		phrase string
		idf    float64
	}
	var phrases []weighed
	for _, p := range parts {
		for _, phrase := range p.phrases() {
			docs, err := t.docs(phrase)
			if err != nil {
				return nil, err
			}
			if docs > 0 {
				phrases = append(phrases, weighed{phrase, t.size.idf(docs)})
			}
		}
	}
	if len(phrases) == 0 {
		return nil, nil
	}

	qFound := `SELECT n.id, d.sz FROM notes_fts JOIN notes n ON n.id = notes_fts.rowid
		JOIN notes_fts_docsize d ON d.id = n.id WHERE notes_fts MATCH ?` + scope
	// Prepared before the transaction too, for the same reason: inside it not
	// even the cache is asked, which may be waiting for a connection to
	// prepare another search's statement.
	var stmts [4]*sql.Stmt
	for k, q := range []string{qFTSTotals, qFound, qPhrase, qNotesByID} {
		var err error
		if stmts[k], err = t.i.stmts.get(q); err != nil {
			return nil, err
		}
	}
	tx, err := t.i.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for k, s := range stmts {
		stmts[k] = tx.Stmt(s)
	}
	totals, found, byPhrase, byID := stmts[0], stmts[1], stmts[2], stmts[3]

	var block []byte
	if err := totals.QueryRow().Scan(&block); err != nil {
		return nil, err
	}
	var index textSize
	for k, n := range varints(block) {
		if k == 0 {
			index.notes = n
		} else {
			index.tokens += n
		}
	}

	type scored struct {
		id, tokens int64
		score      float64
	}
	var notes []scored
	at := map[int64]int{}
	rows, err := found.Query(append([]any{match}, scopeArgs...)...)
	if err != nil {
		return nil, err
	}
	var sz sql.RawBytes
	for rows.Next() {
		var f scored
		if err := rows.Scan(&f.id, &sz); err != nil {
			rows.Close()
			return nil, err
		}
		f.tokens = sum(varints(sz))
		at[f.id] = len(notes)
		notes = append(notes, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(notes) == 0 {
		return nil, err
	}
	ids := make([]int64, len(notes))
	for k, f := range notes {
		ids[k] = f.id
	}
	idList, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}

	for _, p := range phrases {
		rows, err := byPhrase.Query(p.phrase, string(idList))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var bm25, full float64
			if err := rows.Scan(&id, &bm25, &full); err != nil {
				rows.Close()
				return nil, err
			}
			f := &notes[at[id]]
			n := occurrences(bm25, full, index.norm(f.tokens))
			f.score += p.idf * n * (bm25K1 + 1) / (n + t.size.norm(f.tokens))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	slices.SortStableFunc(notes, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	notes = notes[:min(len(notes), pool)]
	ids = ids[:0]
	clear(at)
	for k, f := range notes {
		ids = append(ids, f.id)
		at[f.id] = k
	}
	if idList, err = json.Marshal(ids); err != nil {
		return nil, err
	}
	rows, err = byID.Query(string(idList))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cands := make([]*candidate, len(notes))
	for rows.Next() {
		c := &candidate{}
		if err := rows.Scan(&c.hit.id, &c.hit.Path, &c.hit.Title, &c.mtime, &c.importance); err != nil {
			return nil, err
		}
		c.score = notes[at[c.hit.id]].score
		cands[at[c.hit.id]] = c
	}
	return cands, rows.Err()
}

// phrases are the FTS5 phrases of the part's expression.
func (p queryPart) phrases() []string {
	out := []string{`"` + p.word + `"*`}
	for _, f := range p.forms {
		out = append(out, `"`+f+`"`)
	}
	return out
}
