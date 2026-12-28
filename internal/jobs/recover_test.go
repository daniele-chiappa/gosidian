package jobs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The end of a step and what comes after it are two writes: a server that
// stopped between them, or before the first steps of a run were queued,
// leaves a run with nothing queued nor running. The next start goes on
// with it.
func TestStart_GoesOnWithARunLeftBetweenTwoWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, name := range []string{"stored", "step ended", "all ended", "wait ended"} {
		run, _, err := st.CreateRun(Run{Kind: "test", Ref: "p/" + name, Project: "p"}, chain("a", "b"))
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = run.ID
	}
	now := time.Now().UTC()
	done := func(step string) StepChange {
		return StepChange{Name: step, Status: Done, Output: json.RawMessage(`1`), Finished: now}
	}
	for name, c := range map[string]struct {
		steps []StepChange
		run   *RunChange
	}{
		"step ended": {[]StepChange{done("a")}, &RunChange{Status: Running}},
		"all ended":  {[]StepChange{done("a"), done("b")}, &RunChange{Status: Running}},
		"wait ended": {[]StepChange{done("a")}, &RunChange{Status: Waiting}},
	} {
		if err := st.apply(ids[name], c.steps, c.run); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	exec := &fakeExec{}
	r, _, _ := newRunner(t, path, exec)
	for name, id := range ids {
		t.Run(name, func(t *testing.T) { waitRun(t, r, id, Done) })
	}
	if n := exec.endedCount(len(ids)); n != len(ids) {
		t.Fatalf("Ended saw %d runs, want %d", n, len(ids))
	}
}

// A run canceled after a worker took its step and before the step began
// does not run it.
func TestRunStep_NotAfterTheRunWasCanceled(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var ran atomic.Bool
	exec := &fakeExec{fns: map[string]func(context.Context, Step) Outcome{
		"a": func(context.Context, Step) Outcome { ran.Store(true); return Outcome{Status: Done} },
	}}
	r := NewRunner(st, Options{})
	r.Register("test", exec)
	run, _, err := r.Submit(Run{Kind: "test", Ref: "p/a", Project: "p"}, chain("a"))
	if err != nil {
		t.Fatal(err)
	}
	steps, err := st.claim(time.Now().UTC(), 1, time.Minute, false, nil, false)
	if err != nil || len(steps) != 1 {
		t.Fatalf("claimed %d steps, %v", len(steps), err)
	}
	if err := r.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	r.runStep(context.Background(), steps[0])
	if ran.Load() {
		t.Fatal("the step of a canceled run ran")
	}
	if n := len(r.running); n != 0 {
		t.Errorf("%d runs still registered as running", n)
	}
}

// slowEnd is an executor whose Ended takes long for the runs of a ref (a
// callback to a service that does not answer).
type slowEnd struct {
	*fakeExec
	ref  string
	hold chan struct{}
}

func (s *slowEnd) Ended(run Run, steps []Step, end *Ending) {
	if run.Ref == s.ref {
		<-s.hold
	}
	s.fakeExec.Ended(run, steps, end)
}

// What the end of a run does after an expired wait does not stop the
// queue.
func TestExpiredWait_ItsRunsEndDoesNotHoldTheQueue(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	exec := &slowEnd{fakeExec: &fakeExec{fns: map[string]func(context.Context, Step) Outcome{
		"w": func(context.Context, Step) Outcome {
			return Outcome{Status: Waiting, WaitUntil: time.Now().Add(20 * time.Millisecond)}
		},
	}}, ref: "p/slow", hold: make(chan struct{})}
	r := NewRunner(st, Options{Workers: 2, Poll: 10 * time.Millisecond})
	r.Register("test", exec)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { r.Start(ctx); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped; st.Close() })
	defer close(exec.hold)

	slow, _, err := r.Submit(Run{Kind: "test", Ref: "p/slow", Project: "p"}, chain("w"))
	if err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, slow.ID, Failed)
	other, _, err := r.Submit(Run{Kind: "test", Ref: "p/other", Project: "p"}, chain("a"))
	if err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, other.ID, Done)
}

// serve is a server that takes the database at path over, runs the steps
// that are ready until they are at work, and ends: asked to stop, or not.
func serve(t *testing.T, path string, stop bool) {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := st.takeOver(time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := st.claim(time.Now().Add(time.Hour), 9, time.Hour, false, nil, false); err != nil || len(got) == 0 {
		t.Fatalf("claimed %d steps, %v", len(got), err)
	}
	if stop {
		if err := st.stopping(); err != nil {
			t.Fatal(err)
		}
	}
}

func queued(t *testing.T, path string) Run {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run, _, err := st.CreateRun(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, []Step{{Name: "a", Status: Queued}, {Name: "b", Deps: []string{"a"}}})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// A step that brings the server down is not run at every start for ever:
// the third start that finds it running fails it, and its run goes on as
// after any failed step.
func TestStart_FailsAStepTheServerWentDownWithThreeTimes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	run := queued(t, path)
	for range crashLimit {
		serve(t, path, false)
	}
	var ran atomic.Bool
	exec := &fakeExec{fns: map[string]func(context.Context, Step) Outcome{
		"a": func(context.Context, Step) Outcome { ran.Store(true); return Outcome{Status: Done} },
	}}
	r, _, _ := newRunner(t, path, exec)
	got := waitRun(t, r, run.ID, Failed)
	if want := "a: the server went down 3 times while this step ran"; got.Error != want {
		t.Errorf("the run's error %q, want %q", got.Error, want)
	}
	if st := stepByName(t, r, run.ID, "a"); st.Status != Failed || st.Attempt != 3 || st.Finished.IsZero() {
		t.Errorf("the step %+v", st)
	}
	if st := stepByName(t, r, run.ID, "b"); st.Status != Canceled {
		t.Errorf("the step after it is %s", st.Status)
	}
	if ran.Load() {
		t.Error("the step ran a fourth time")
	}
	if n := exec.endedCount(1); n != 1 {
		t.Errorf("Ended saw %d runs", n)
	}
}

// The executor may give the step another try, and the server going down
// with that one too ends it as well.
func TestStart_ACrashedStepWithTriesLeft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	run := queued(t, path)
	for range crashLimit {
		serve(t, path, false)
	}
	again := func(st Step, err error) Outcome {
		if st.Attempt < 4 {
			return Outcome{Status: Queued, Error: err.Error(), RetryAt: time.Now().Add(time.Minute)}
		}
		return Outcome{Status: Failed, Error: err.Error()}
	}
	r, cancel, stopped := newRunner(t, path, &fakeExec{crashed: again})
	st := stepByName(t, r, run.ID, "a")
	for deadline := time.Now().Add(5 * time.Second); st.Status != Queued && time.Now().Before(deadline); st = stepByName(t, r, run.ID, "a") {
		time.Sleep(5 * time.Millisecond)
	}
	if st.Status != Queued || !strings.Contains(st.Error, "went down 3 times") || time.Until(st.NotBefore) < 30*time.Second {
		t.Fatalf("the step %+v", st)
	}
	cancel()
	<-stopped
	serve(t, path, false)
	r, _, _ = newRunner(t, path, &fakeExec{crashed: again})
	if got := waitRun(t, r, run.ID, Failed); !strings.Contains(got.Error, "went down 4 times") {
		t.Errorf("the run's error %q", got.Error)
	}
}

// An update of the server stops it, however often, and whether or not its
// steps end in time: none of it counts against them.
func TestStart_ACleanStopNeverCountsAgainstAStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	run := queued(t, path)
	serve(t, path, false)
	for range 3 * crashLimit {
		serve(t, path, true)
	}
	serve(t, path, false)
	r, _, _ := newRunner(t, path, &fakeExec{})
	waitRun(t, r, run.ID, Done)
	// The first start, two crashes, and the try that ended well.
	if st := stepByName(t, r, run.ID, "a"); st.Crashes != 2 || st.Attempt != 3 {
		t.Errorf("%d crashes in %d attempts, want 2 in 3", st.Crashes, st.Attempt)
	}
}

// The stop is saved as it is asked for: a step that does not hear it is
// killed with the process, before the runner's end.
func TestStart_SaysItStopsBeforeItsStepsEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	hold, began := make(chan struct{}), make(chan struct{})
	exec := &fakeExec{fns: map[string]func(context.Context, Step) Outcome{
		"a": func(context.Context, Step) Outcome { close(began); <-hold; return Outcome{Status: Failed} },
	}}
	run := queued(t, path)
	r, cancel, _ := newRunner(t, path, exec)
	defer close(hold)
	<-began
	cancel()
	stopped := false
	for deadline := time.Now().Add(5 * time.Second); !stopped && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if err := r.store.db.QueryRow(`SELECT stopped FROM process`).Scan(&stopped); err != nil {
			t.Fatal(err)
		}
	}
	if !stopped {
		t.Fatal("a stop with a step at work is not saved")
	}
	if st := stepByName(t, r, run.ID, "a"); st.Status != Running {
		t.Errorf("the step is %s", st.Status)
	}
}

// The steps an older version left running count no crash: it did not say
// how it ended.
func TestTakeOver_AfterAnOlderVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	run := queued(t, path)
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.claim(time.Now(), 1, time.Hour, false, nil, false); err != nil {
		t.Fatal(err)
	}
	n, crashed, err := st.takeOver(time.Now())
	if err != nil || n != 1 || len(crashed) != 0 {
		t.Fatalf("%d queued, %d crashed, %v", n, len(crashed), err)
	}
	steps, err := st.Steps(run.ID)
	if err != nil || steps[0].Crashes != 0 || steps[0].Status != Queued {
		t.Errorf("the step %+v, %v", steps[0], err)
	}
}
