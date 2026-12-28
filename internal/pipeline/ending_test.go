package pipeline

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/jobs"
)

// mortalHost is a vault whose server dies at a point of the end of a run,
// once: the goroutine at work ends there, as with the process.
type mortalHost struct {
	*fakeHost
	at   string
	dead atomic.Bool
}

func (h *mortalHost) die(at string) {
	if h.at == at && h.dead.CompareAndSwap(false, true) {
		runtime.Goexit()
	}
}

func (h *mortalHost) WriteNote(project, path string, content []byte, mode WriteMode, actor string) (WriteResult, error) {
	runs := strings.HasSuffix(path, "/work-runs.md")
	if runs {
		h.die("before the count")
	}
	res, err := h.fakeHost.WriteNote(project, path, content, mode, actor)
	if runs {
		h.die("after the count")
	}
	return res, err
}

// Pipelines lists the pipelines of the project for the triggers on run.
func (h *mortalHost) Pipelines(project string) ([]Pipeline, error) {
	h.die("before the triggers")
	return h.fakeHost.Pipelines(project)
}

// RoundTrip carries the callback.
func (h *mortalHost) RoundTrip(r *http.Request) (*http.Response, error) {
	h.die("before the callback")
	resp, err := http.DefaultTransport.RoundTrip(r)
	h.die("after the callback")
	return resp, err
}

// receiver is a service that gets callbacks: the summaries, as they come.
type receiver struct {
	*httptest.Server
	mu  sync.Mutex
	got []RunSummary
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		var s RunSummary
		if err := json.NewDecoder(req.Body).Decode(&s); err != nil {
			t.Error(err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got = append(r.got, s)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) summaries() []RunSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

func allTold(t *testing.T, e *Engine) {
	t.Helper()
	eventually(t, func() bool { runs, err := e.Runner().Store().Untold(); return err == nil && len(runs) == 0 }, "every end told")
}

// Wherever a server stops while it tells the end of a run, the next one
// tells what is left, and the one after has nothing to say: the run counts
// once, starts its pipelines on run once, and its callback comes, twice only
// when the stop came before it was saved, with the run's id to tell.
func TestEnded_AStopAnywhere(t *testing.T) {
	for at, callbacks := range map[string]int{
		"":                    1,
		"before the count":    1,
		"after the count":     1,
		"before the callback": 1,
		"after the callback":  2,
		"before the triggers": 1,
	} {
		t.Run(at, func(t *testing.T) {
			recv, path := newReceiver(t), filepath.Join(t.TempDir(), "jobs.db")
			host := &mortalHost{fakeHost: newFakeHost(), at: at}
			host.notes["p/work.md"] = pipelineNote("nodes: [{id: a, use: starlark, with: {code: 'output = 1'}}]")
			host.notes["p/tell.md"] = pipelineNote("trigger: {on: run, status: [done], pipelines: work}\nnodes: [{id: a, use: starlark, with: {code: 'output = 1'}}]")
			cfg := Config{HTTPAllowlist: []string{recv.URL}}
			// One run counted before, whole.
			e, stop := startEngine(t, path, host.fakeHost, cfg)
			if _, _, err := e.Start(StartRequest{Path: "p/work.md", Trigger: TriggerManual}); err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return strings.Contains(host.note("p/work-runs.md"), ": 1 run,") }, "the first run counted")
			allTold(t, e)
			stop()

			e, stop = startEngine(t, path, host, cfg)
			e.client.Transport = host
			run, _, err := e.Start(StartRequest{Path: "p/work.md", Trigger: TriggerManual, CallbackURL: recv.URL + "/done"})
			if err != nil {
				t.Fatal(err)
			}
			waitStatus(t, e, run.ID, jobs.Done)
			if at == "" {
				allTold(t, e)
			} else {
				eventually(t, host.dead.Load, "the server's death")
			}
			stop()
			for range 2 {
				e, stop = startEngine(t, path, host, cfg)
				// A run of this process counts beside the one left.
				if _, _, err := e.Start(StartRequest{Path: "p/work.md", Trigger: TriggerManual, IdemKey: "beside"}); err != nil {
					t.Fatal(err)
				}
				allTold(t, e)
				eventually(t, func() bool { return len(startedBy(t, e, "p/tell.md")) == 3 }, "the pipeline on run, once per run")
				allTold(t, e)
				stop()
			}
			if note := host.note("p/work-runs.md"); !strings.Contains(note, ": 3 runs, 0 failed") {
				t.Errorf("the runs note:\n%s", note)
			}
			got := recv.summaries()
			if len(got) != callbacks {
				t.Errorf("%d callbacks, want %d", len(got), callbacks)
			}
			for _, s := range got {
				if s.Run != run.ID || s.Status != jobs.Done {
					t.Errorf("the callback says %+v", s)
				}
			}
		})
	}
}

func startedBy(t *testing.T, e *Engine, ref string) []jobs.Run {
	t.Helper()
	runs, err := e.Runner().Store().Runs(jobs.RunFilter{Ref: ref})
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// dyingExecutor dies as it is told that a run ended.
type dyingExecutor struct {
	*Engine
	ended chan string
}

func (d dyingExecutor) Ended(run jobs.Run, _ []jobs.Step, _ *jobs.Ending) {
	d.ended <- run.ID
	runtime.Goexit()
}

// The parent of a child whose end was not told goes on, and the task of a
// run is given back, by the start alone.
func TestEnded_TheParentAndTheTaskAfterAStop(t *testing.T) {
	path, host := filepath.Join(t.TempDir(), "jobs.db"), newFakeHost()
	host.notes["p/squadra.md"] = testTeam
	host.notes["p/hold.md"] = pipelineNote("nodes: [{id: hold, use: wait.call}]")
	host.notes["p/work.md"] = pipelineNote("trigger: {on: task, events: [ready]}\nnodes: [{id: call, use: pipeline.run, with: {pipeline: hold}}]")
	host.notes["p/tasks/t1.md"] = taskNote("t1", "dev", "submitted", "")
	e, stop := startEngine(t, path, host, Config{})
	host.mu.Lock()
	host.types = e.Types()
	host.mu.Unlock()
	task := waitTask(t, e, host, "p/tasks/t1.md", func(t fleet.Task) bool { return t.Status == fleet.Working }, "the task taken")
	run := strings.TrimPrefix(task.ClaimedBy, "run-")
	waitStatus(t, e, run, jobs.Waiting)
	kid := childrenOf(t, e, keyWaited+run+":")[0]
	waitStatus(t, e, kid.ID, jobs.Waiting)
	dying := dyingExecutor{e, make(chan string, 1)}
	e.Runner().Register(Kind, dying)
	go func() { _ = e.Runner().Resume(kid.ID, "", json.RawMessage("1")) }()
	<-dying.ended
	stop()

	e, _ = startEngine(t, path, host, Config{})
	waitStatus(t, e, run, jobs.Done)
	eventually(t, func() bool { return host.task(t, "p/tasks/t1.md").ClaimedBy == "" }, "the task given back")
	if got := host.task(t, "p/tasks/t1.md").Status; got != fleet.InputRequired {
		t.Errorf("the task is %s", got)
	}
}

// The first start on a jobs.db of v2.197.0 calls no callback of the runs that
// ended there, and counts none.
func TestEnded_NoneOfTheRunsOfAnOlderVersion(t *testing.T) {
	recv, path := newReceiver(t), filepath.Join(t.TempDir(), "jobs.db")
	dump, err := os.ReadFile("../jobs/testdata/v2.197.0.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(strings.ReplaceAll(string(dump), "http://127.0.0.1:1", recv.URL)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	host := newFakeHost()
	e, _ := startEngine(t, path, host, Config{HTTPAllowlist: []string{recv.URL}})
	e.Recover()
	// The run whose step was at work when v2.197.0 stopped goes on, and ends.
	eventually(t, func() bool { return host.note("p/long-runs.md") != "" }, "the end of the run left at work")
	allTold(t, e)
	time.Sleep(50 * time.Millisecond)
	if got := recv.summaries(); len(got) != 0 {
		t.Errorf("%d callbacks of old runs", len(got))
	}
	for _, p := range []string{"p/ok-runs.md", "p/fail-runs.md", "p/hold-runs.md"} {
		if host.note(p) != "" {
			t.Errorf("%s written", p)
		}
	}
}
