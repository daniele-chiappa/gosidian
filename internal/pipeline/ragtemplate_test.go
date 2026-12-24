package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

// The pipelines of the rag project template that cut the documents, run as
// a project gets them, on an archive of the tools the database plugin has.

// fakeArchive is one collection, "documents", as the database plugin keeps
// it, and the calls it got.
type fakeArchive struct {
	mu     sync.Mutex
	made   bool
	chunks map[string]map[string]any // by id
	calls  []string                  // "upsert 2", "delete {...}"
	fail   string                    // the operation that fails
}

func (a *fakeArchive) register(e *Engine) {
	for _, op := range []string{"collections", "list", "upsert", "update", "delete", "search"} {
		e.Types().Register("database."+op, TypeFunc(func(_ context.Context, _ *Env, with map[string]any) (any, error) {
			return a.call(op, with)
		}))
	}
}

func (a *fakeArchive) call(op string, with map[string]any) (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if op == a.fail {
		a.calls = append(a.calls, op+" failed")
		return nil, fmt.Errorf("the archive is down")
	}
	if op == "collections" {
		list := []any{}
		if a.made {
			list = append(list, map[string]any{"name": "documents"})
		}
		return map[string]any{"collections": list}, nil
	}
	if with["collection"] != "documents" || (!a.made && op != "upsert") {
		return nil, fmt.Errorf("no collection %v", with["collection"])
	}
	var ids map[string]bool
	if v, ok := with["ids"].([]any); ok {
		ids = map[string]bool{}
		for _, id := range v {
			ids[id.(string)] = true
		}
	}
	filter, _ := with["filter"].(map[string]any)
	var hit []string
	for id, c := range a.chunks {
		if (ids == nil || ids[id]) && holds(c, filter) {
			hit = append(hit, id)
		}
	}
	sort.Strings(hit)
	switch op {
	case "upsert":
		a.made = true
		for _, v := range with["chunks"].([]any) {
			c := v.(map[string]any)
			a.chunks[c["id"].(string)] = c
		}
		a.calls = append(a.calls, fmt.Sprintf("upsert %d", len(with["chunks"].([]any))))
	case "list", "search":
		out := []any{}
		for _, id := range hit {
			out = append(out, a.chunks[id])
		}
		return map[string]any{"chunks": out, "hits": out}, nil
	case "update":
		for _, id := range hit {
			for k, v := range with["meta"].(map[string]any) {
				a.chunks[id]["meta"].(map[string]any)[k] = v
			}
		}
		a.calls = append(a.calls, fmt.Sprintf("update %d", len(hit)))
	case "delete":
		for _, id := range hit {
			delete(a.chunks, id)
		}
		b, _ := json.Marshal(filter)
		a.calls = append(a.calls, "delete "+string(b))
	}
	return map[string]any{}, nil
}

// holds is the filter of the plugin, as far as these pipelines ask it.
func holds(c, filter map[string]any) bool {
	if doc, ok := filter["doc"]; ok && c["doc"] != doc {
		return false
	}
	conds, _ := filter["meta"].(map[string]any)
	for key, cond := range conds {
		v, has := c["meta"].(map[string]any)[key]
		ops, ok := cond.(map[string]any)
		if !ok {
			ops = map[string]any{"eq": cond}
		}
		n, num := v.(float64)
		for op, want := range ops {
			w, _ := want.(float64)
			if !map[string]bool{"eq": has && v == want, "ne": !has || v != want, "lt": num && n < w, "lte": num && n <= w,
				"gt": num && n > w, "gte": num && n >= w}[op] {
				return false
			}
		}
	}
	return true
}

// texts are the paragraphs a filter keeps, without their headings.
func (a *fakeArchive) texts(filter map[string]any) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, c := range a.chunks {
		if holds(c, filter) {
			t := c["text"].(string)
			out = append(out, strings.TrimSpace(t[strings.LastIndex(t, "\n")+1:]))
		}
	}
	sort.Strings(out)
	return strings.Join(out, " | ")
}

// taken gives the calls since the last time.
func (a *fakeArchive) taken() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := strings.Join(a.calls, ", ")
	a.calls = nil
	return out
}

// answerFilter is what the template's answer searches.
func answerFilter(t *testing.T) map[string]any {
	t.Helper()
	const filter = "filter: {meta: {status: {ne: superseded}}}"
	if !strings.Contains(ragTemplate(t, "answer"), filter) {
		t.Fatalf("answer searches something else than %s", filter)
	}
	return map[string]any{"meta": map[string]any{"status": map[string]any{"ne": "superseded"}}}
}

// stateAt keeps the paragraphs that held at d.
func stateAt(d time.Time) map[string]any {
	n := float64(d.Unix())
	return map[string]any{"meta": map[string]any{"since": map[string]any{"lte": n}, "until": map[string]any{"gt": n}}}
}

// ragTemplate is a pipeline of the rag template in the project p, with
// settings changed from their defaults, "keep_versions: false" to another.
func ragTemplate(t *testing.T, name string, settings ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "mcp", "assets_templates", "rag", "pipelines", name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "{{PROJECT}}", "p")
	for i := 0; i < len(settings); i += 2 {
		if strings.Count(src, "{"+settings[i]) != 1 {
			t.Fatalf("%s: the setting %q", name, settings[i])
		}
		src = strings.Replace(src, "{"+settings[i], "{"+settings[i+1], 1)
	}
	return src
}

// ragProject has the template's pipelines and an empty archive.
func ragProject(t *testing.T, settings ...string) (*Engine, *fakeHost, *fakeArchive) {
	t.Helper()
	e, host := newEngine(t, Config{})
	a := &fakeArchive{chunks: map[string]map[string]any{}}
	a.register(e)
	host.put("p/pipelines/cut.md", ragTemplate(t, "cut", settings...))
	host.put("p/pipelines/cut-note.md", ragTemplate(t, "cut-note"))
	host.put("p/pipelines/cut-versions.md", ragTemplate(t, "cut-versions"))
	return e, host, a
}

const (
	keepOn  = "keep_versions: true"
	keepOff = "keep_versions: false"
	guide   = "p/documents/guide.md"
)

func guideText(paragraphs ...string) string {
	return "---\ntitle: Guide\n---\n\n# Guide\n\n" + strings.Join(paragraphs, "\n\n") + "\n"
}

// cutCommit starts the cut of a commit, and waits for its runs: want is how
// they end.
func cutCommit(t *testing.T, e *Engine, sha string, date time.Time, want jobs.Status, files ...CommitFile) {
	t.Helper()
	e.Committed(Commit{SHA: sha + strings.Repeat("0", 40-len(sha)), Date: date, Files: files})
	settle(t, e, want)
}

// settle waits for every run to end: those of the notes as want, cut done.
func settle(t *testing.T, e *Engine, want jobs.Status) {
	t.Helper()
	var last []jobs.Run
	eventually(t, func() bool {
		last, _ = e.Runner().Store().Runs(jobs.RunFilter{})
		for _, r := range last {
			if r.Status != jobs.Done && r.Status != jobs.Failed {
				return false
			}
		}
		return len(last) > 0
	}, "every run ended")
	for _, r := range last {
		if r.Ref == "p/pipelines/cut.md" && r.Status != jobs.Done {
			t.Fatalf("cut is %s: %s", r.Status, r.Error)
		}
	}
	if newest := last[0]; newest.Ref != "p/pipelines/cut.md" && newest.Status != want {
		t.Fatalf("%s is %s (%s), want %s", newest.Ref, newest.Status, newest.Error, want)
	}
}

var (
	day1 = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	day2 = day1.AddDate(0, 1, 0)
	day3 = day1.AddDate(0, 2, 0)
	all  = map[string]any{}
)

// As the template comes, a note's paragraphs replace those of before, with
// no key of a version, and a deleted note's go.
func TestRagTemplate_KeepsNoVersions(t *testing.T) {
	e, host, a := ragProject(t)
	host.put(guide, guideText("One.", "Two."))
	cutCommit(t, e, "a1", day1, jobs.Done, CommitFile{Path: guide, Change: "added"})
	if got := a.taken(); got != "upsert 2" {
		t.Errorf("first cut: %s", got)
	}
	host.put(guide, guideText("One.", "Two again."))
	cutCommit(t, e, "a2", day2, jobs.Done, CommitFile{Path: guide, Change: "modified"})
	if got := a.taken(); got != `delete {"doc":"p/documents/guide.md"}, upsert 2` {
		t.Errorf("second cut: %s", got)
	}
	if got := a.texts(all); got != "One. | Two again." || a.texts(answerFilter(t)) != got {
		t.Errorf("stored %s, answered from %s", got, a.texts(answerFilter(t)))
	}
	for id, c := range a.chunks {
		m := c["meta"].(map[string]any)
		if m["status"] != nil || m["since"] != nil || m["until"] != nil || m["commit"] != nil || strings.Contains(id, "@") {
			t.Errorf("%s has a version: %v", id, m)
		}
	}
	cutCommit(t, e, "a3", day3, jobs.Done, CommitFile{Path: guide, Change: "deleted"})
	if got := a.taken(); got != `delete {"doc":"p/documents/guide.md"}` || len(a.chunks) != 0 {
		t.Errorf("deleted note: %s, left %v", got, a.chunks)
	}
}

func TestRagTemplate_KeepsVersions(t *testing.T) {
	e, host, a := ragProject(t, keepOff, keepOn)
	host.put(guide, guideText("One.", "Two.", "Three."))
	cutCommit(t, e, "a1", day1, jobs.Done, CommitFile{Path: guide, Change: "added"})
	if got := a.taken(); got != "upsert 3" {
		t.Errorf("first cut: %s", got)
	}
	// Only the paragraph that changed is stored; it and the one gone close.
	host.put(guide, guideText("One.", "Two again."))
	cutCommit(t, e, "a2", day2, jobs.Done, CommitFile{Path: guide, Change: "modified"})
	if got := a.taken(); got != "upsert 1, update 2" {
		t.Errorf("second cut: %s", got)
	}
	// The same text again changes nothing.
	cutCommit(t, e, "a4", day2.Add(time.Hour), jobs.Done, CommitFile{Path: guide, Change: "modified"})
	if got := a.taken(); got != "" {
		t.Errorf("the same text: %s", got)
	}
	// Moved: the paragraphs of the old path close, the new path's are its own.
	host.put("p/documents/manual.md", guideText("One.", "Two again."))
	cutCommit(t, e, "a3", day3, jobs.Done, CommitFile{Path: "p/documents/manual.md", From: guide, Change: "renamed"})
	if got := a.taken(); !strings.Contains(got, "upsert 2") || !strings.Contains(got, "update 2") || strings.Contains(got, "delete") {
		t.Errorf("moved note: %s", got)
	}
	for _, tc := range []struct {
		what   string
		filter map[string]any
		want   string
	}{
		{"the answer", answerFilter(t), "One. | Two again."},
		{"active", map[string]any{"meta": map[string]any{"status": "active"}}, "One. | Two again."},
		{"before", stateAt(day1.Add(-time.Second)), ""},
		{"day 1", stateAt(day1), "One. | Three. | Two."},
		{"the second before day 2", stateAt(day2.Add(-time.Second)), "One. | Three. | Two."},
		{"day 2", stateAt(day2), "One. | Two again."},
		{"day 3", stateAt(day3), "One. | Two again."},
		{"everything", all, "One. | One. | Three. | Two again. | Two again. | Two."},
	} {
		if got := a.texts(tc.filter); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.what, got, tc.want)
		}
	}
	// And deleted.
	cutCommit(t, e, "a5", day3.AddDate(0, 1, 0), jobs.Done, CommitFile{Path: "p/documents/manual.md", Change: "deleted"})
	if got := a.texts(answerFilter(t)); got != "" || a.texts(stateAt(day3)) != "One. | Two again." {
		t.Errorf("deleted: answered from %q, on day 3 %q", got, a.texts(stateAt(day3)))
	}
}

// Turned on over a collection cut without versions: the paragraphs there
// take the dates of the first cut after, without a new embedding.
func TestRagTemplate_VersionsTurnedOn(t *testing.T) {
	e, host, a := ragProject(t)
	host.put(guide, guideText("One.", "Two."))
	cutCommit(t, e, "a1", day1, jobs.Done, CommitFile{Path: guide, Change: "added"})
	host.put("p/pipelines/cut.md", ragTemplate(t, "cut", keepOff, keepOn))
	host.put(guide, guideText("One.", "Two again."))
	a.taken()
	cutCommit(t, e, "a2", day2, jobs.Done, CommitFile{Path: guide, Change: "modified"})
	if got := a.taken(); got != "upsert 1, update 1, update 1" {
		t.Errorf("%s", got)
	}
	if got := a.texts(answerFilter(t)); got != "One. | Two again." || a.texts(stateAt(day2)) != got {
		t.Errorf("answered from %q, on day 2 %q", got, a.texts(stateAt(day2)))
	}
}

// A run that stored the new paragraphs and did not close the old ones
// fails, and the next cut of the note closes them.
func TestRagTemplate_VersionsAfterAFailure(t *testing.T) {
	e, host, a := ragProject(t, keepOff, keepOn)
	host.put(guide, guideText("One.", "Two."))
	cutCommit(t, e, "a1", day1, jobs.Done, CommitFile{Path: guide, Change: "added"})
	host.put(guide, guideText("One.", "Two again."))
	a.fail = "update"
	cutCommit(t, e, "a2", day2, jobs.Failed, CommitFile{Path: guide, Change: "modified"})
	if got := a.texts(answerFilter(t)); got != "One. | Two again. | Two." {
		t.Fatalf("after the failure: %s", got)
	}
	a.fail = ""
	cutCommit(t, e, "a3", day3, jobs.Done, CommitFile{Path: guide, Change: "modified"})
	if got := a.texts(answerFilter(t)); got != "One. | Two again." {
		t.Errorf("after the next cut: %s", got)
	}
	// An archive that does not answer stores nothing twice.
	host.put(guide, guideText("One.", "Two, third."))
	a.fail, a.calls = "list", nil
	cutCommit(t, e, "a4", day3.Add(time.Hour), jobs.Failed, CommitFile{Path: guide, Change: "modified"})
	if got := a.taken(); got != "list failed" {
		t.Errorf("an archive that does not list: %s", got)
	}
}

// A setting that is no choice stops the cut: a guess would lose versions.
// The words of exclude stay out of the search, not out of what the model
// reads; a question left with few words is searched whole.
func TestRagTemplate_ExcludedWords(t *testing.T) {
	for _, c := range []struct{ exclude, question, searched string }{
		{"[]", "How do I  refund an order in Acme?", "How do I  refund an order in Acme?"},
		{"[acme]", "How do I refund an order in ACME?", "How do I refund an order in"},
		{"[Acme]", "Dove si annulla un ordine nell'Acme nuovo?", "Dove si annulla un ordine nuovo?"},
		{"[Acme]", "Where are Acme’s order lists kept?", "Where are order lists kept?"},
		{"[Acme]", "Where does Acmeist poetry come from?", "Where does Acmeist poetry come from?"},
		{"[Acme]", "What does Acme do?", "What does Acme do?"},
		{"[Acme, Cloud]", "How do I (Acme Cloud) refund an order?", "How do I refund an order?"},
	} {
		e, host := newEngine(t, Config{})
		var searched, asked any
		e.Types().Register("database.search", TypeFunc(func(_ context.Context, _ *Env, with map[string]any) (any, error) {
			searched = with["query"]
			return map[string]any{"hits": []any{map[string]any{"doc": guide, "title": "Guide", "text": "One.", "score": 0.5}}}, nil
		}))
		e.Types().Register("llm.chat", TypeFunc(func(_ context.Context, _ *Env, with map[string]any) (any, error) {
			asked = with["prompt"]
			return map[string]any{"text": "One [1]."}, nil
		}))
		host.put("p/pipelines/answer.md", ragTemplate(t, "answer", "exclude: []", "exclude: "+c.exclude))
		run, _, err := e.Start(StartRequest{Path: "p/pipelines/answer.md", Trigger: TriggerManual, Input: map[string]any{"question": c.question}})
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, e, run.ID, jobs.Done)
		if searched != c.searched {
			t.Errorf("%s of %q: searched %q, want %q", c.exclude, c.question, searched, c.searched)
		}
		if p, _ := asked.(string); !strings.HasSuffix(p, "Question: "+c.question) {
			t.Errorf("the model read %q", p)
		}
	}
}

func TestRagTemplate_BadSettings(t *testing.T) {
	for _, v := range []string{"yes please", "1", "\"true\"", "null"} {
		e, host, a := ragProject(t, keepOff, "keep_versions: "+v)
		host.put(guide, guideText("One."))
		e.Committed(Commit{SHA: strings.Repeat("a", 40), Date: day1, Files: []CommitFile{{Path: guide, Change: "added"}}})
		runs, _ := e.Runner().Store().Runs(jobs.RunFilter{})
		if len(runs) != 1 {
			t.Fatalf("%s: runs %+v", v, runs)
		}
		if run := waitStatus(t, e, runs[0].ID, jobs.Failed); !strings.Contains(run.Error, "keep_versions: true or false") || a.taken() != "" {
			t.Errorf("%s: %s", v, run.Error)
		}
	}
	// By hand, without the commit: nothing is stored without its dates.
	e, host, a := ragProject(t)
	host.put(guide, guideText("One."))
	run, _, err := e.Start(StartRequest{Path: "p/pipelines/cut-versions.md", Trigger: TriggerManual, Input: map[string]any{"note": guide}})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitStatus(t, e, run.ID, jobs.Failed); !strings.Contains(run.Error, "the version of the paragraphs") || a.taken() != "" {
		t.Errorf("without a commit: %s", run.Error)
	}
}

// The pruning of the template is the one of docs/pipelines.md, whose dates
// prune_test.go checks, and it is off.
func TestRagTemplate_Pruning(t *testing.T) {
	nodes := func(src string) string {
		_, rest, ok := strings.Cut(src, "\n  - id: cutoff\n")
		rest, _, end := strings.Cut(rest, "\n```")
		if !ok || !end {
			t.Fatalf("no cutoff in %s", src)
		}
		return rest
	}
	if tmpl, doc := nodes(ragTemplate(t, "cut")), nodes(pruneDoc(t, "0")+"\n```"); tmpl != doc {
		t.Errorf("the template's\n%s\nthe documentation's\n%s", tmpl, doc)
	}
	old := time.Now().UTC().AddDate(-2, 0, 0)
	for months, want := range map[string]string{"0": "Now. | Then.", "12": "Now."} {
		e, host, a := ragProject(t, keepOff, keepOn, "prune_after_months: 0", "prune_after_months: "+months)
		host.put(guide, guideText("Then."))
		cutCommit(t, e, "a1", old.AddDate(0, -1, 0), jobs.Done, CommitFile{Path: guide, Change: "added"})
		host.put(guide, guideText("Now."))
		cutCommit(t, e, "a2", old, jobs.Done, CommitFile{Path: guide, Change: "modified"})
		// The commit after finds it superseded.
		cutCommit(t, e, "a3", time.Now(), jobs.Done, CommitFile{Path: guide, Change: "modified"})
		if got := a.texts(all); got != want {
			t.Errorf("%s months: %s, want %s", months, got, want)
		}
	}
}
