package jobs

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// queryPlan is how SQLite runs q, an empty text for each parameter.
func queryPlan(t *testing.T, st *Store, q string) string {
	t.Helper()
	args := make([]any, strings.Count(q, "?"))
	for i := range args {
		args[i] = ""
	}
	rows, err := st.db.Query("EXPLAIN QUERY PLAN "+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, detail)
	}
	return strings.Join(out, "\n")
}

// A run is found by its key through the index on the keys: without it, each
// pipeline.run and each start with a key reads every run there is.
func TestIdemKeys_AreReadFromTheirIndex(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for cond, index := range map[string]string{idemExact: "runs_idem (", idemRange: "runs_idem_key ("} {
		if got := queryPlan(t, st, "SELECT id FROM runs WHERE "+cond); !strings.Contains(got, "SEARCH") || !strings.Contains(got, index) {
			t.Errorf("WHERE %s: %s, want a search of %s", cond, got, index)
		}
	}
}

// A list of runs starts from the index that finds its few runs, or from the
// one that has them all by time: SQLite, left to choose, reads every run of
// the server for a page, or the whole index by time for a pipeline's few.
func TestRunFilter_Index(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	two := []string{"p", "q"}
	for _, c := range []struct {
		f    RunFilter
		want string
	}{
		{RunFilter{}, "runs_listed"},
		{RunFilter{Kind: "pipeline"}, "runs_listed"},
		{RunFilter{Kind: "pipeline", Projects: two}, "runs_listed"},
		{RunFilter{Status: Done}, "runs_listed"},
		{RunFilter{Projects: two, Status: Done}, "runs_listed"},
		{RunFilter{Projects: two[:1]}, "runs_project"},
		{RunFilter{Projects: two[:1], Status: Failed}, "runs_project"},
		{RunFilter{Projects: two[:1], Status: Queued}, "runs_status"},
		{RunFilter{Projects: two, Status: Failed}, "runs_status"},
		{RunFilter{Status: Canceled}, "runs_status"},
		{RunFilter{Status: Waiting}, "runs_status"},
		{RunFilter{Status: Skipped}, "runs_status"}, // a step's: no run has it
		{RunFilter{Projects: two[:1], Status: "nonsense"}, "runs_status"},
		{RunFilter{Kind: "pipeline", Ref: "p/a.md", Projects: two, Status: Queued}, "runs_ref"},
		{RunFilter{IdemPrefix: "x:", Status: Queued}, "runs_idem_key"},
	} {
		if got := c.f.index(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.f, got, c.want)
		}
		// INDEXED BY fails when the index cannot serve the list.
		if _, err := st.Runs(c.f); err != nil {
			t.Errorf("%+v: %v", c.f, err)
		}
	}
	if got := queryPlan(t, st, "SELECT id FROM runs INDEXED BY runs_listed WHERE kind = ? ORDER BY created DESC, id DESC LIMIT ?"); strings.Contains(got, "TEMP B-TREE") {
		t.Errorf("runs_listed sorts: %s", got)
	}
}

// A brief list is the whole list without the input and the spec.
func TestRuns_Brief(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := st.CreateRun(Run{ID: "a", Kind: "pipeline", Ref: "p/a.md", Project: "p", Trigger: "manual", Actor: "ann", IdemKey: "k",
		CallbackURL: "https://example.test/", ResumeKey: "r", Priority: PriorityLow, Category: "c", Task: "p/t.md", Team: "p/s.md",
		Input: []byte(`{"n":1}`), Spec: []byte(`{"nodes":[]}`)}, []Step{{Name: "s"}}); err != nil {
		t.Fatal(err)
	}
	whole, err := st.Runs(RunFilter{})
	if err != nil || len(whole) != 1 || len(whole[0].Input) == 0 || len(whole[0].Spec) == 0 {
		t.Fatalf("whole: %+v %v", whole, err)
	}
	brief, err := st.Runs(RunFilter{Brief: true})
	whole[0].Input, whole[0].Spec = nil, nil
	if err != nil || !reflect.DeepEqual(brief, whole) {
		t.Errorf("brief: %+v %v, want %+v", brief, err, whole)
	}
}

// LastRuns gives each pipeline the run a list of its runs starts with.
func TestLastRuns(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i, ref := range []string{"p/a.md", "p/b.md", "p/a.md", "p/a.md", "p/un'altra, \"x\".md"} {
		if _, _, err := st.CreateRun(Run{ID: string(rune('a' + i)), Kind: "pipeline", Ref: ref, Project: "p", Input: []byte("1")}, []Step{{Name: "s"}}); err != nil {
			t.Fatal(err)
		}
	}
	// Two runs of the same millisecond: the id decides, as in a list.
	if _, err := st.db.Exec("UPDATE runs SET created = 5 WHERE ref = 'p/a.md'"); err != nil {
		t.Fatal(err)
	}
	refs := []string{"p/a.md", "p/b.md", "p/un'altra, \"x\".md", "p/none.md", "p/a.md"}
	last, err := st.LastRuns(refs)
	if err != nil || len(last) != 3 || last["p/a.md"].ID != "d" {
		t.Fatalf("%+v %v", last, err)
	}
	for ref, got := range last {
		if want, err := st.Runs(RunFilter{Ref: ref, Brief: true, Limit: 1}); err != nil || !reflect.DeepEqual(got, want[0]) {
			t.Errorf("%s: %+v, want %+v %v", ref, got, want, err)
		}
	}
	if last, err := st.LastRuns(nil); err != nil || len(last) != 0 {
		t.Errorf("no pipeline: %v %v", last, err)
	}
}
