package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/webauth"
)

// authorsWorld is a server's state as far as the authors go: an audit log,
// an index and its notes, tokens and accounts, started and stopped.
type authorsWorld struct {
	t        *testing.T
	rnd      *rand.Rand
	dir      string
	clock    time.Time
	notes    map[string]string // the notes of the vault, by path
	accounts []webauth.User
	tokens   *auth.Store
	names    *authorNames
	idx      *index.Index
	log      *audit.Log

	// A backup of the log, and one of the index with the notes it had.
	oldLog, oldIndex []byte
	oldNotes         map[string]string

	resumed, full int // starts that went on from the kept replay, and not
}

func (w *authorsWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *authorsWorld) path(name string) string { return filepath.Join(w.dir, name) }

func (w *authorsWorld) pick(of ...string) string { return of[w.rnd.Intn(len(of))] }

func (w *authorsWorld) project() string { return w.pick("p", "q", "p2") }

func (w *authorsWorld) folder() string { return w.project() + "/" + w.pick("f", "f/sub", "v1.2") }

func (w *authorsWorld) note() string {
	return w.pick(w.project(), w.folder()) + "/" + w.pick("a", "b", "a, b", "è") + ".md"
}

// upsert writes a note into the index, some with an author field of their
// own, which wins over the audit's.
func (w *authorsWorld) upsert(p, body string) {
	w.must(w.idx.Upsert(index.NoteDoc{Path: p, Title: p, Body: body, ModTime: 1, Size: int64(len(body))}))
}

func (w *authorsWorld) save(p string) {
	w.notes[p] = w.pick("text", "---\ncreated_by: someone\n---\n", "---\nmodified_at: 2026-01-01\ncreated_by: [x, y]\n---\n", "---\nstatus: open\n---\n") + fmt.Sprint(w.rnd.Int())
	w.upsert(p, w.notes[p])
}

// move takes the notes under from (a note, or a folder with its slash) to
// to; "" deletes them.
func (w *authorsWorld) move(from, to string) {
	for _, p := range slices.Sorted(maps.Keys(w.notes)) {
		if p != from && (!strings.HasSuffix(from, "/") || !strings.HasPrefix(p, from)) {
			continue
		}
		body := w.notes[p]
		delete(w.notes, p)
		if to != "" {
			q := to + strings.TrimPrefix(p, from)
			w.notes[q] = body
			w.upsert(q, body)
		}
		if _, still := w.notes[p]; !still {
			w.must(w.idx.Delete(p))
		}
	}
}

// entry is an audit entry by a writer of any kind: a token with or without
// its actor, one long gone, an account, the server itself.
func (w *authorsWorld) entry(a audit.Action, path, to string) audit.Entry {
	w.clock = w.clock.Add(time.Duration(w.rnd.Intn(5000)) * time.Millisecond)
	e := audit.Entry{TS: w.clock, Action: a, Path: path, To: to, Source: audit.SourceMCP}
	toks := w.tokens.List()
	switch k := w.rnd.Intn(8); {
	case k < 3 && len(toks) > 0:
		tok := toks[w.rnd.Intn(len(toks))]
		e.Token, e.Actor = tok.ID, w.pick(tok.Name, tok.Name+"@"+fmt.Sprintf("%08x", w.rnd.Uint32()), "")
	case k == 3:
		e.Token, e.Actor = "0badc0de", w.pick("old-agent@99", "")
	case k == 4:
		e.Source, e.Actor = audit.SourceAutomation, "automation"
	case k == 5:
		e.Source, e.Actor = audit.SourcePipeline, "pipeline:p/flow.md"
	case k == 6:
		e.Source, e.Actor = audit.SourceHTTP, w.pick("alice", "bob@example.org")
	default:
		e.Source, e.UserID = audit.SourceHTTP, w.pick("u1", "u2", "u3", "gone")
	}
	return e
}

// write is an operation on the vault and its audit entry. hooked is false
// for a crash between the entry and its row of the index.
func (w *authorsWorld) write(hooked bool) {
	al := w.log
	if !hooked {
		var err error
		al, err = audit.Open(w.path("audit.jsonl"))
		w.must(err)
	}
	var e audit.Entry
	switch k := w.rnd.Intn(20); {
	case k < 4:
		p := w.note()
		w.save(p)
		e = w.entry(audit.ActionCreate, p, "")
	case k < 9:
		p := w.note()
		w.save(p)
		e = w.entry(audit.Action(w.pick("update", "append", "restore")), p, "")
	case k < 11:
		p := w.note()
		w.move(p, "")
		e = w.entry(audit.ActionDelete, p, "")
	case k == 11:
		p := w.folder()
		w.move(p+"/", "")
		e = w.entry(audit.ActionDelete, p, "")
	case k < 14:
		p, q := w.note(), w.note()
		w.move(p, q)
		e = w.entry(audit.ActionRename, p, q)
	case k == 14:
		p, q := w.folder(), w.project()+"/moved"
		w.move(p+"/", q+"/")
		e = w.entry(audit.ActionRename, p, q)
	case k == 15:
		p, q := w.project(), w.project()
		if p != q {
			w.move(p+"/", q+"/")
		}
		e = w.entry(audit.ActionRenameProject, p, q)
	case k == 16:
		p := w.project()
		w.move(p+"/", "")
		e = w.entry(audit.ActionDeleteProject, p, "")
	case k == 17: // a folder back from the trash
		f := w.folder()
		notes := []string{f + "/a.md", f + "/a, b.md"}
		for _, p := range notes {
			w.save(p)
		}
		e = w.entry(audit.ActionCreate, "1793650000000000000__"+strings.ReplaceAll(f, "/", "%2F"), strings.Join(notes, ","))
	default:
		e = w.entry(audit.Action(w.pick("plugin_call", "upload_attachment", "token_create", "note_valid")), w.note(), "x")
	}
	w.must(al.Write(e))
}

// rename changes the tokens and the accounts, as they may between two
// starts: one made, revoked, renamed, gone, or with another owner.
func (w *authorsWorld) rename() {
	switch w.rnd.Intn(5) {
	case 0:
		_, _, err := w.tokens.Create(w.pick("cli", "agent"), nil, []string{auth.ScopeRead}, 0, w.pick("", "u1", "u2"))
		w.must(err)
	case 1:
		if toks := w.tokens.List(); len(toks) > 0 {
			w.must(w.tokens.Revoke(toks[w.rnd.Intn(len(toks))].ID))
		}
	case 2:
		w.tokens.AssignOwnerToOrphans("u1")
	case 3:
		w.accounts[w.rnd.Intn(len(w.accounts))].Username = fmt.Sprintf("name%d", w.rnd.Intn(1000))
	case 4:
		if len(w.accounts) > 1 {
			w.accounts = w.accounts[1:]
		} else {
			w.accounts = append(w.accounts, webauth.User{ID: "u2", Username: "back", Role: webauth.RoleMember})
		}
	}
}

// tamper does to the log, stopped, what a person, a rotation or a crash may.
func (w *authorsWorld) tamper() {
	p := w.path("audit.jsonl")
	data, err := os.ReadFile(p)
	w.must(err)
	lines := strings.SplitAfter(string(data), "\n")
	at := w.rnd.Intn(len(lines))
	switch w.rnd.Intn(9) {
	case 0: // rotated
		data = nil
	case 1: // gone
		w.must(os.Remove(p))
		return
	case 2: // cut anywhere
		data = data[:w.rnd.Intn(len(data)+1)]
	case 3: // one line less, before the end
		data = []byte(strings.Join(slices.Delete(lines, at, at+1), ""))
	case 4: // edited in place, the same size
		lines[at] = strings.NewReplacer("a.md", "b.md", "alice", "carol", "create", "append").Replace(lines[at])
		data = []byte(strings.Join(lines, ""))
	case 5: // a backup put back
		data = w.oldLog
	case 6: // garbage
		data = append(data, "not json\n\n{\"action\":3}\n"...)
	case 7: // a line without its newline, valid
		b, err := json.Marshal(w.entry(audit.ActionUpdate, w.note(), ""))
		w.must(err)
		data = append(data, b...)
	case 8: // half a line, as a crash leaves it
		b, err := json.Marshal(w.entry(audit.ActionUpdate, w.note(), ""))
		w.must(err)
		data = append(data, b[:w.rnd.Intn(len(b))]...)
	}
	w.must(os.WriteFile(p, data, 0o640))
}

// restart stops the server and starts it again; tampered says to change
// what it left on disk in between.
func (w *authorsWorld) restart(tampered bool) {
	w.must(w.idx.Close())
	db, before := w.path("index.db"), maps.Clone(w.notes)
	if tampered {
		switch w.rnd.Intn(8) {
		case 0: // the index removed: made anew
			w.must(os.Remove(db))
			before = nil
		case 1: // a backup of it put back
			if w.oldIndex != nil {
				w.must(os.WriteFile(db, w.oldIndex, 0o644))
				before = w.oldNotes
			}
		default:
			w.tamper()
		}
	}
	if w.rnd.Intn(4) == 0 {
		data, err := os.ReadFile(db)
		if err == nil {
			w.oldIndex, w.oldNotes = data, before
		}
	}
	if data, err := os.ReadFile(w.path("audit.jsonl")); err == nil && w.rnd.Intn(4) == 0 {
		w.oldLog = data
	}
	if w.rnd.Intn(2) == 0 {
		w.rename()
	}
	w.start(before)
}

// start is a start of the server on an index that holds the notes indexed:
// the authors, then the scan of the vault.
func (w *authorsWorld) start(indexed map[string]string) {
	data, err := json.Marshal(webauth.AccountsFile{Version: 2, Users: w.accounts})
	w.must(err)
	w.must(os.WriteFile(w.path("auth.json"), data, 0o600))
	accounts, err := webauth.Open(w.path("auth.json"))
	w.must(err)
	w.tokens, err = auth.Open(w.path("tokens.json"))
	w.must(err)
	w.names = &authorNames{tokens: w.tokens, accounts: accounts}
	w.log, err = audit.Open(w.path("audit.jsonl"))
	w.must(err)
	w.idx, err = index.Open(w.path("index.db"))
	w.must(err)

	kept, err := keptReplay(w.idx)
	w.must(err)
	if _, ok, _ := w.log.EachAfter(kept.Read, func(audit.Entry) {}); ok && kept.Read.Size > 0 {
		w.resumed++
	} else {
		w.full++
	}
	wireAuthors(w.idx, w.log, w.names)
	for p := range indexed {
		if _, ok := w.notes[p]; !ok {
			w.must(w.idx.Delete(p))
		}
	}
	for p, body := range w.notes {
		if indexed[p] != body {
			w.upsert(p, body)
		}
	}
}

// check compares the index with one filled by the replay of the whole log.
func (w *authorsWorld) check(when string) {
	w.t.Helper()
	want := index.AuthorTable{}
	_ = w.log.Each(func(e audit.Entry) {
		for _, ev := range authorEvents(e, w.names) {
			want.Apply(ev)
		}
	})
	ref := filepath.Join(w.t.TempDir(), "ref.db")
	idx, err := index.Open(ref)
	w.must(err)
	for p, body := range w.notes {
		w.must(idx.Upsert(index.NoteDoc{Path: p, Title: p, Body: body, ModTime: 1, Size: int64(len(body))}))
	}
	w.must(idx.RebuildAuthors(want))
	w.must(idx.Close())
	if got, want := dumpAuthors(w.t, w.path("index.db")), dumpAuthors(w.t, ref); got != want {
		w.t.Fatalf("%s: the authors are not those of a replay of the whole log\ngot:\n%s\nwant:\n%s", when, got, want)
	}
}

// dumpAuthors is the authors table of the index at path and the author
// fields of its notes, as rows of text.
func dumpAuthors(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out strings.Builder
	for _, q := range []string{
		`SELECT path || '|' || created_by || '|' || created_at || '|' || modified_by || '|' || modified_at FROM authors ORDER BY 1`,
		`SELECT n.path || '|' || f.key || '|' || f.value || '|' || COALESCE(f.date, '-') || '|' || COALESCE(f.num, '-') || '|' || f.source
			FROM note_fields f JOIN notes n ON n.id = f.note_id WHERE f.key IN ('created_by', 'modified_by', 'created_at', 'modified_at') ORDER BY 1`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out.WriteString(s + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return out.String()
}

// The authors at each start, most often read from where the start before
// left the audit log, are those of a replay of the whole log, whatever
// happened in between: writes of every kind, a crash between a write's line
// and its row, names changed, the log cut, edited, rotated or put back, the
// index removed or put back.
func TestWireAuthors_AsAReplayOfTheWholeLog(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	resumed, full := 0, 0
	for seed := int64(1); seed <= 6; seed++ {
		w := &authorsWorld{
			t: t, rnd: rand.New(rand.NewSource(seed)), dir: t.TempDir(), notes: map[string]string{},
			clock: time.Date(2026, 10, 4, 9, 0, 0, 0, time.UTC),
			accounts: []webauth.User{
				{ID: "u1", Username: "alice", Role: webauth.RoleOwner},
				{ID: "u2", Username: "bob", Role: webauth.RoleMember},
				{ID: "u3", Username: "carol", Role: webauth.RoleGuest},
			},
		}
		w.must(os.WriteFile(w.path("audit.jsonl"), nil, 0o640))
		w.start(nil)
		for k := 0; k < 20; k++ {
			for range w.rnd.Intn(15) {
				w.write(true)
			}
			if w.rnd.Intn(4) == 0 {
				w.write(false)
			}
			w.restart(w.rnd.Intn(3) == 0)
			w.check(fmt.Sprintf("seed %d, start %d", seed, k))
		}
		w.must(w.idx.Close())
		resumed, full = resumed+w.resumed, full+w.full
	}
	if resumed < 50 || full < 10 {
		t.Errorf("%d starts went on from the replay kept and %d read the whole log: the test covers too few of one kind", resumed, full)
	}
}

// What a replay makes of a log is kept with the version of its rules: when
// this table changes, bump authorsRules, or the servers go on from the
// tables the old rules made.
func TestAuthorsReplay_Golden(t *testing.T) {
	const golden = `{"p/a.md":{"cb":"[\"mcp\",\"00000001\",\"\",\"cli\"]","ca":"2026-10-04T07:01:00Z","mb":"[\"http\",\"\",\"u1\",\"\"]","ma":"2026-10-04T07:02:00Z"},` +
		`"p/b.md":{"mb":"[\"mcp\",\"00000001\",\"\",\"\"]","ma":"2026-10-04T07:10:00Z"},` +
		`"p/f/e, f.md":{"cb":"[\"pipeline\",\"\",\"\",\"pipeline:p/x.md\"]","ca":"2026-10-04T07:08:00Z","mb":"[\"pipeline\",\"\",\"\",\"pipeline:p/x.md\"]","ma":"2026-10-04T07:08:00Z"},` +
		`"p/g.md":{"cb":"[\"pipeline\",\"\",\"\",\"pipeline:p/x.md\"]","ca":"2026-10-04T07:08:00Z","mb":"[\"mcp\",\"00000001\",\"\",\"cli\"]","ma":"2026-10-04T07:09:00Z"},` +
		`"r/h.md":{"cb":"[\"http\",\"\",\"\",\"alice\"]","ca":"2026-10-04T07:11:00Z","mb":"[\"http\",\"\",\"\",\"alice\"]","ma":"2026-10-04T07:11:00Z"}}`
	al, err := audit.Open(filepath.Join(t.TempDir(), "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	min := 0
	add := func(src audit.Source, token, actor, user string, a audit.Action, path, to string) {
		min++
		if err := al.Write(audit.Entry{TS: time.Date(2026, 10, 4, 9, min, 0, 0, time.FixedZone("", 7200)), Source: src, Token: token, Actor: actor, UserID: user, Action: a, Path: path, To: to}); err != nil {
			t.Fatal(err)
		}
	}
	add(audit.SourceMCP, "00000001", "cli@0a0b", "", audit.ActionCreate, "p/a.md", "")
	add(audit.SourceHTTP, "", "", "u1", audit.ActionUpdate, "p/a.md", "")
	add(audit.SourceHTTP, "", "bob@example.org", "u2", audit.ActionAppend, "p/b.md", "")
	add(audit.SourceAutomation, "", "automation", "", audit.ActionCreate, "p/c.md", "")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionDelete, "p/c.md", "")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionCreate, "p/f/d.md", "")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionDelete, "p/f", "")
	add(audit.SourcePipeline, "", "pipeline:p/x.md", "", audit.ActionCreate, "1793650000000000000__p%2Ff", "p/f/d.md,p/f/e, f.md")
	add(audit.SourceMCP, "00000001", "cli@0c0d", "", audit.ActionRename, "p/f/d.md", "p/g.md")
	add(audit.SourceMCP, "00000001", "", "", audit.ActionRestore, "p/b.md", "0123")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionCreate, "q/h.md", "")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionRenameProject, "q", "r")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionCreate, "s/i.md", "")
	add(audit.SourceHTTP, "", "alice", "", audit.ActionDeleteProject, "s", "")
	add(audit.SourceMCP, "00000001", "cli", "", audit.ActionPluginCall, "p/a.md", "x")
	r := newAuthorsReplay()
	if _, ok, err := r.read(al); !ok || err != nil {
		t.Fatal(ok, err)
	}
	got, err := json.Marshal(r.Notes)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != golden {
		t.Errorf("the replay changed: bump authorsRules, then the golden\ngot  %s\nwant %s", got, golden)
	}
}
