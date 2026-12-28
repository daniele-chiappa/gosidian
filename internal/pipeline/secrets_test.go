package pipeline

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/secrets"
)

// secretEngine is an engine with a real store of secrets, where projects p
// and q run pipelines and api_key is p's, and a server of the allowlist
// that keeps the keys it gets.
func secretEngine(t *testing.T) (e *Engine, host *fakeHost, store *secrets.Store, url string, keys func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r.Header.Get("X-Api-Key"))
	}))
	t.Cleanup(srv.Close)
	store, err := secrets.Open(filepath.Join(t.TempDir(), secrets.FileName), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api_key", "nobodys", "chat.run.x"} {
		if err := store.Set(name, "value-of-"+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Assign("api_key", "test", "p"); err != nil {
		t.Fatal(err)
	}
	e, host = newEngine(t, Config{HTTPAllowlist: []string{srv.URL}, Location: time.UTC})
	e.secrets = store
	host.enabled["q"] = true
	return e, host, store, srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func callNote(trigger, url, secret string) string {
	return pipelineNote("trigger: {on: " + trigger + "}\nnodes: [{id: get, use: http.request, with: {url: '" + url + "', secret_header: 'X-Api-Key=" + secret + "'}}]")
}

// A node gets a secret of its own project, however its run started, and no
// other: the request is not made.
func TestSecrets_OnlyTheProjectsOwn(t *testing.T) {
	e, host, _, url, keys := secretEngine(t)
	for _, p := range []string{"p", "q"} {
		host.put(p+"/pipelines/manual.md", callNote("manual", url, "api_key"))
		host.put(p+"/pipelines/external.md", callNote("external", url, "api_key"))
		host.put(p+"/pipelines/named.md", callNote("external", url, "{{ trigger.secret }}"))
		host.put(p+"/pipelines/night.md", callNote("schedule, every: day 09:00", url, "api_key"))
		host.put(p+"/pipelines/parent.md", pipelineNote("nodes: [{id: child, use: pipeline.run, with: {pipeline: pipelines/manual}}]"))
	}
	move := moveClock(e, time.Now())
	start := func(req StartRequest) string {
		t.Helper()
		run, _, err := e.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	for _, tc := range []struct {
		name  string
		start func(project string) string
	}{
		{"by hand", func(p string) string {
			return start(StartRequest{Path: p + "/pipelines/manual.md", Trigger: TriggerManual})
		}},
		{"by a token", func(p string) string {
			return start(StartRequest{Path: p + "/pipelines/external.md", Trigger: TriggerExternal, Actor: "service"})
		}},
		{"a name from the input", func(p string) string {
			return start(StartRequest{Path: p + "/pipelines/named.md", Trigger: TriggerExternal, Input: map[string]any{"secret": "api_key"}})
		}},
		{"by another pipeline", func(p string) string {
			return start(StartRequest{Path: p + "/pipelines/parent.md", Trigger: TriggerManual})
		}},
		{"at its hour", func(p string) string {
			move(time.Date(2026, 10, 10, 9, 3, 0, 0, time.UTC))
			e.TickSchedules(10 * time.Minute)
			runs, _ := e.Runner().Store().Runs(jobs.RunFilter{Ref: p + "/pipelines/night.md"})
			if len(runs) != 1 {
				t.Fatalf("%d runs at the hour", len(runs))
			}
			return runs[0].ID
		}},
	} {
		n := len(keys())
		waitStatus(t, e, tc.start("p"), jobs.Done)
		if got := keys(); len(got) <= n || got[n] != "value-of-api_key" {
			t.Errorf("%s, in its project: the server got %q", tc.name, got[n:])
		}
		run := waitStatus(t, e, tc.start("q"), jobs.Failed)
		if tc.name != "by another pipeline" && !strings.Contains(run.Error, "gosidian secret assign api_key q") {
			t.Errorf("%s, in another project: %s", tc.name, run.Error)
		}
	}
	for _, k := range keys() {
		if k != "value-of-api_key" {
			t.Errorf("a request without the key: %q", k)
		}
	}
	if n := len(keys()); n != 5 {
		t.Errorf("%d requests, want the 5 of p", n)
	}
}

func TestSecrets_NobodysAndReserved(t *testing.T) {
	e, host, _, url, keys := secretEngine(t)
	for secret, want := range map[string]string{
		"nobodys":    "gosidian secret assign nobodys p",
		"not_there":  "gosidian secret set not_there",
		"chat.run.x": "gosidian's own",
		"Not a name": "is not the name of a secret",
	} {
		host.put("p/get.md", callNote("manual", url, secret))
		run, _, err := e.Start(StartRequest{Path: "p/get.md", Trigger: TriggerManual})
		if err != nil {
			t.Fatal(err)
		}
		run = waitStatus(t, e, run.ID, jobs.Failed)
		if !strings.Contains(run.Error, want) || strings.Contains(run.Error, "value-of") {
			t.Errorf("%s: %s", secret, run.Error)
		}
	}
	if got := keys(); len(got) != 0 {
		t.Errorf("requests made: %q", got)
	}
}

// A run that waited while its project went and another took the name gets
// none of the other's secrets.
func TestSecrets_ARunOfAnEarlierProject(t *testing.T) {
	e, host, store, url, keys := secretEngine(t)
	var since time.Time
	store.SetSince(func(string) time.Time { return since })
	host.put("p/wait.md", pipelineNote("nodes:\n  - {id: ask, use: wait.call}\n  - {id: get, use: http.request, with: {url: '"+url+"', secret_header: X-Api-Key=api_key}}"))
	run, _, err := e.Start(StartRequest{Path: "p/wait.md", Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, jobs.Waiting)
	since = time.Now()
	if added, err := store.Assign("api_key", "test", "p"); err != nil || len(added) != 1 {
		t.Fatalf("given to the new project: %v, %v", added, err)
	}
	if err := e.Runner().Resume(run.ID, "", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if run := waitStatus(t, e, run.ID, jobs.Failed); !strings.Contains(run.Error, "secret assign") {
		t.Errorf("the run: %s", run.Error)
	}
	if got := keys(); len(got) != 0 {
		t.Errorf("the server got %q", got)
	}
}

// The list of the pipelines says which would fail for a secret, before they
// run, and still starts them.
func TestInfos_SecretProblem(t *testing.T) {
	e, host, _, url, _ := secretEngine(t)
	host.put("p/own.md", callNote("manual", url, "api_key"))
	host.put("p/named.md", callNote("external", url, "{{ trigger.secret }}"))
	host.put("q/others.md", callNote("manual", url, "api_key"))
	ps, err := e.host.Pipelines("")
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range e.Infos(ps) {
		if i.Problem != "" {
			t.Errorf("%s: %s", i.Path, i.Problem)
		}
		if want := i.Path == "q/others.md"; want != strings.Contains(i.SecretProblem, "node get: the project \"q\" has no secret \"api_key\"") {
			t.Errorf("%s: %q", i.Path, i.SecretProblem)
		}
	}
	e.secrets = nil
	if err := e.CheckSecret("p", "api_key"); err != errNoSecrets {
		t.Errorf("no key on the server: %v", err)
	}
}
