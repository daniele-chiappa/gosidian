package pipeline

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/jobs"
)

// wentDown leaves in the jobs database at path what a server that went down
// with step at work, for the nth time, leaves there. The server that wrote
// it must be stopped.
func wentDown(t *testing.T, path, run, step string, n int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE process SET stopped = 0`, nil},
		{`UPDATE runs SET status = 'running' WHERE id = ?`, []any{run}},
		{`UPDATE steps SET status = 'running', attempt = ?, crashes = ? WHERE run_id = ? AND name = ?`, []any{n, n - 1, run, step}},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// parked starts the pipeline of note, whose node a waits for a call, and
// stops the server.
func parked(t *testing.T, note string) (path string, host *fakeHost, run jobs.Run) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "jobs.db")
	host = newFakeHost()
	host.notes["p/a.md"] = pipelineNote(note)
	e, stop := startEngine(t, path, host, Config{})
	run, _, err := e.Start(StartRequest{Path: "p/a.md", Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, jobs.Waiting)
	stop()
	return path, host, run
}

const wentDown3 = "the server went down 3 times while this step ran"

// The third time the server goes down with a step, its run goes on as after
// any step that failed: stopped, or on to the next one with on_error.
func TestCrashed_TheRunGoesOnAsAfterAFailedStep(t *testing.T) {
	for name, c := range map[string]struct {
		onError string
		status  jobs.Status
		after   jobs.Status
	}{
		"stop":     {"stop", jobs.Failed, jobs.Canceled},
		"continue": {"continue", jobs.Done, jobs.Done},
	} {
		t.Run(name, func(t *testing.T) {
			path, host, run := parked(t, `
nodes:
  - {id: a, use: wait.call, on_error: `+c.onError+`}
  - {id: b, use: starlark, with: {code: "output = 1"}}
`)
			wentDown(t, path, run.ID, "a", 3)
			e, _ := startEngine(t, path, host, Config{})
			got := waitStatus(t, e, run.ID, c.status)
			if c.status == jobs.Failed && got.Error != "a: "+wentDown3 {
				t.Errorf("the run's error %q", got.Error)
			}
			if a := stepOf(t, e, run.ID, "a"); a.Status != jobs.Failed || a.Error != wentDown3 {
				t.Errorf("the step: %s, %q", a.Status, a.Error)
			}
			if b := stepOf(t, e, run.ID, "b"); b.Status != c.after {
				t.Errorf("the step after it: %s, want %s", b.Status, c.after)
			}
		})
	}
}

// A step with more tries than that in its retry has them, with their wait.
func TestCrashed_TheStepKeepsItsRetry(t *testing.T) {
	path, host, run := parked(t, `nodes: [{id: a, use: wait.call, retry: {attempts: 4, backoff: 1h}}]`)
	wentDown(t, path, run.ID, "a", 3)
	e, stop := startEngine(t, path, host, Config{})
	eventually(t, func() bool { return stepOf(t, e, run.ID, "a").Status == jobs.Queued }, "the step queued again")
	if a := stepOf(t, e, run.ID, "a"); a.Error != wentDown3 || time.Until(a.NotBefore) < time.Hour {
		t.Errorf("the step waits until %s: %q", a.NotBefore, a.Error)
	}
	stop()
	wentDown(t, path, run.ID, "a", 4)
	e, _ = startEngine(t, path, host, Config{})
	if got := waitStatus(t, e, run.ID, jobs.Failed); !strings.Contains(got.Error, "went down 4 times") {
		t.Errorf("the run's error %q", got.Error)
	}
}

// The task whose run the server went down with counts a failed attempt, and
// goes back to be done again.
func TestCrashed_ATasksRunGivesItsTaskBack(t *testing.T) {
	path, host := filepath.Join(t.TempDir(), "jobs.db"), newFakeHost()
	host.notes["p/squadra.md"] = testTeam
	host.notes["p/work.md"] = pipelineNote("trigger: {on: task, events: [ready]}\nnodes: [{id: a, use: wait.call}]")
	host.notes["p/tasks/t1.md"] = taskNote("t1", "dev", "submitted", "")
	cfg := Config{Tasks: TaskConfig{MaxAttempts: 2}}
	e, stop := startEngine(t, path, host, cfg)
	host.mu.Lock()
	host.types = e.Types()
	host.mu.Unlock()
	task := waitTask(t, e, host, "p/tasks/t1.md", func(t fleet.Task) bool { return t.Status == fleet.Working }, "the task taken")
	run := strings.TrimPrefix(task.ClaimedBy, "run-")
	waitStatus(t, e, run, jobs.Waiting)
	stop()
	wentDown(t, path, run, "a", 3)
	host.put("p/work.md", "") // No other run takes the task.
	startEngine(t, path, host, cfg)
	eventually(t, func() bool { return host.task(t, "p/tasks/t1.md").Status == fleet.Submitted }, "the task given back")
	if got := host.note("p/tasks/t1.md"); !strings.Contains(got, "Attempt 1 of 2: run "+run+" failed: a: "+wentDown3) {
		t.Errorf("the task:\n%s", got)
	}
}
