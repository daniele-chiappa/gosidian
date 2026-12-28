package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/projects"
)

// queuedRun writes in the vault dir a pipeline whose one step calls url, and
// queues a run of it with callback for the server to come.
func queuedRun(t *testing.T, dir, url, callback string) jobs.Run {
	t.Helper()
	state := filepath.Join(dir, ".gosidian")
	if err := os.MkdirAll(filepath.Join(dir, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	note := "---\ntype: pipeline\n---\n\n```pipeline\nnodes: [{id: call, use: http.request, with: {url: " + url + "}}]\n```\n"
	writeFile(t, filepath.Join(dir, "p", "call.md"), note)
	ps, err := projects.Open(filepath.Join(state, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Set("p", projects.Flags{UsePipelines: true}); err != nil {
		t.Fatal(err)
	}
	p := pipeline.FromNote("p/call.md", "p", "call", []byte(note), pipeline.NewRegistry())
	if p.Err != nil {
		t.Fatal(p.Err)
	}
	spec, err := json.Marshal(p.Spec)
	if err != nil {
		t.Fatal(err)
	}
	store, err := jobs.Open(filepath.Join(state, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, _, err := store.CreateRun(jobs.Run{Kind: pipeline.Kind, Ref: "p/call.md", Project: "p", Trigger: "manual", Spec: spec, CallbackURL: callback},
		[]jobs.Step{{Name: "call", Status: jobs.Queued}})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// stepOf reads the one step of run, and the run, from the state of dir.
func stepOf(t *testing.T, dir string, run jobs.Run) (jobs.Run, jobs.Step) {
	t.Helper()
	store, err := jobs.Open(filepath.Join(dir, ".gosidian", "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err = store.Run(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := store.Steps(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return run, steps[0]
}

// The server updated again and again while a step works stops it cleanly
// each time, and the step runs on; the server that goes down with it does
// so three times at most.
func TestRestart_AStopIsNoCrash(t *testing.T) {
	calls := make(chan struct{}, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		calls <- struct{}{}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	run := queuedRun(t, dir, srv.URL, "")
	serve := func() *child {
		t.Helper()
		c := launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_PIPELINES_HTTP_ALLOWLIST="+srv.URL)
		select {
		case <-calls:
		case <-time.After(30 * time.Second):
			t.Fatal("the step never ran")
		}
		return c
	}
	for range 4 {
		c := serve()
		c.stop(t)
		if code := c.ended(t); code != 0 {
			t.Fatalf("exit code %d", code)
		}
	}
	if _, st := stepOf(t, dir, run); st.Crashes != 0 || st.Attempt != 1 || st.Status != jobs.Running {
		t.Fatalf("after 4 stops: %s, attempt %d, %d crashes", st.Status, st.Attempt, st.Crashes)
	}
	for range 3 {
		c := serve()
		if err := c.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		<-c.done
	}
	launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_PIPELINES_HTTP_ALLOWLIST="+srv.URL)
	eventually(t, "the run to fail", func() bool { run, _ := stepOf(t, dir, run); return run.Status.Terminal() })
	got, _ := stepOf(t, dir, run)
	if want := "call: the server went down 3 times while this step ran"; got.Status != jobs.Failed || got.Error != want {
		t.Errorf("%s, %q; want %q", got.Status, got.Error, want)
	}
	if n := len(calls); n != 0 {
		t.Errorf("the step ran %d times more", n)
	}
}

// The server killed as it calls the callback of a run, after it counted it,
// calls it again at the next start, and does not count the run twice.
func TestRestart_ACallbackCutShort(t *testing.T) {
	calls, first := make(chan string, 4), true
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/done" {
			return
		}
		var s pipeline.RunSummary
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			t.Error(err)
		}
		hold := first
		first = false
		calls <- s.Run
		if hold {
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	run := queuedRun(t, dir, srv.URL+"/work", srv.URL+"/done")
	serve := func() *child {
		t.Helper()
		c := launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_PIPELINES_HTTP_ALLOWLIST="+srv.URL)
		select {
		case id := <-calls:
			if id != run.ID {
				t.Errorf("the callback of the run %q, want %q", id, run.ID)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the callback never came")
		}
		return c
	}
	c := serve()
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-c.done
	c = serve()
	c.stop(t)
	c.ended(t)
	note, err := os.ReadFile(filepath.Join(dir, "p", "call-runs.md"))
	if err != nil || !strings.Contains(string(note), ": 1 run, 0 failed") {
		t.Errorf("the runs note, %v:\n%s", err, note)
	}
	c = launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_PIPELINES_HTTP_ALLOWLIST="+srv.URL)
	eventually(t, "the third start", func() bool { return strings.Contains(c.log(), "listening on") })
	time.Sleep(time.Second)
	if n := len(calls); n != 0 {
		t.Errorf("%d callbacks more at the start after", n)
	}
}
