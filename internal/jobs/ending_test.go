package jobs

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// teller is an executor whose Ended tells the end in parts, and may die in
// one: the goroutine ends there, as with the process.
type teller struct {
	*fakeExec
	tell func(say func(part string), end *Ending)
	mu   sync.Mutex
	said []string
}

func (x *teller) Ended(run Run, steps []Step, end *Ending) {
	x.tell(func(part string) {
		x.mu.Lock()
		x.said = append(x.said, part)
		x.mu.Unlock()
	}, end)
	x.fakeExec.Ended(run, steps, end)
}

func (x *teller) heard() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return strings.Join(x.said, " ")
}

// tellEnds starts a server on the database at path that tells the ends of
// its runs with tell, and returns the teller and what stops it.
func tellEnds(t *testing.T, path string, tell func(say func(string), end *Ending)) (*Runner, *teller, func()) {
	t.Helper()
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	x := &teller{fakeExec: &fakeExec{}, tell: tell}
	r := NewRunner(st, Options{Poll: 10 * time.Millisecond})
	r.Register("test", x)
	return r, x, serving(t, r)
}

// untoldLeft waits until n runs have an end not all told.
func untoldLeft(t *testing.T, r *Runner, n int) {
	t.Helper()
	var runs []Run
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var err error
		if runs, err = r.store.Untold(); err != nil {
			t.Fatal(err)
		}
		if len(runs) == n {
			return
		}
	}
	t.Fatalf("%d runs with an end to tell, want %d", len(runs), n)
}

// heardAll waits until x said what.
func heardAll(t *testing.T, x *teller, what string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); x.heard() != what; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("told %q, want %q", x.heard(), what)
		}
	}
}

// What a stop cut short of a run's end is told at the next start, what was
// told and saved is not, and the start after has nothing to tell.
func TestEnding_AStopHalfway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	r, x, stop := tellEnds(t, path, func(say func(string), end *Ending) {
		end.Do("free", func() { say("free") })
		end.Once("once", func() { say("once") })
		end.Once("cut", func() { say("cut"); runtime.Goexit() })
		end.Do("last", func() { say("last") })
	})
	run, _, err := r.Submit(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, chain("a"))
	if err != nil {
		t.Fatal(err)
	}
	waitRun(t, r, run.ID, Done)
	heardAll(t, x, "free once cut")
	untoldLeft(t, r, 1)
	if n, err := r.store.Prune(time.Now().Add(time.Hour)); err != nil || n != 0 {
		t.Errorf("pruned %d runs whose end is not told, %v", n, err)
	}
	stop()
	whole := func(say func(string), end *Ending) {
		end.Do("free", func() { say("free") })
		end.Once("once", func() { say("once") })
		end.Once("cut", func() { say("cut") })
		end.Do("last", func() { say("last") })
	}
	r, x, stop = tellEnds(t, path, whole)
	heardAll(t, x, "free cut last")
	untoldLeft(t, r, 0)
	stop()
	_, x, _ = tellEnds(t, path, whole)
	time.Sleep(50 * time.Millisecond)
	if got := x.heard(); got != "" {
		t.Errorf("the start after told %q again", got)
	}
}

// A part told later keeps the end open until it is done.
func TestEnding_APartThatWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	hold := make(chan struct{})
	r, x, stop := tellEnds(t, path, func(say func(string), end *Ending) {
		end.Later("later", func() { <-hold; say("later") })
		end.Do("now", func() { say("now") })
	})
	if _, _, err := r.Submit(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, chain("a")); err != nil {
		t.Fatal(err)
	}
	heardAll(t, x, "now")
	untoldLeft(t, r, 1)
	close(hold)
	heardAll(t, x, "now later")
	untoldLeft(t, r, 0)
	stop()
}

// A part that panics is given up, and the ones after it are told.
func TestEnding_APanicIsNotRepeated(t *testing.T) {
	r, x, _ := tellEnds(t, filepath.Join(t.TempDir(), "jobs.db"), func(say func(string), end *Ending) {
		end.Once("bad", func() { panic("oops") })
		end.Do("next", func() { say("next") })
	})
	if _, _, err := r.Submit(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, chain("a")); err != nil {
		t.Fatal(err)
	}
	heardAll(t, x, "next")
	untoldLeft(t, r, 0)
}

// The end of a run that brings the server down is given up as a step is.
func TestEnding_GivenUpAfterThreeCrashes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := st.CreateRun(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, chain("a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.takeOver(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.apply(run.ID, nil, &RunChange{Status: Done, Finished: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for range crashLimit - 1 {
		if _, _, err := st.takeOver(time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, n, err := st.Told(run.ID); err != nil || n != crashLimit {
		t.Fatalf("untold %d, %v; want %d", n, err, crashLimit)
	}
	st.Close()
	r, x, _ := tellEnds(t, path, func(say func(string), _ *Ending) { say("told") })
	untoldLeft(t, r, 0)
	if got := x.heard(); got != "" {
		t.Errorf("told %q after three crashes", got)
	}
}

// Two that tell the end of a run at once tell it once.
func TestEnded_OnceAtATime(t *testing.T) {
	r, x, _ := tellEnds(t, filepath.Join(t.TempDir(), "jobs.db"), func(say func(string), end *Ending) {
		end.Once("a", func() { time.Sleep(20 * time.Millisecond); say("a") })
	})
	run, _, err := r.store.CreateRun(Run{Kind: "test", Ref: "p/x.md", Project: "p"}, []Step{{Name: "w", Status: Waiting}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.store.apply(run.ID, nil, &RunChange{Status: Done, Finished: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { r.ended(run.ID) })
	}
	wg.Wait()
	untoldLeft(t, r, 0)
	if got := x.heard(); got != "a" {
		t.Errorf("told %q", got)
	}
}

// oldDatabase is a jobs.db made by version, from its dump in testdata:
// pipeline runs that ended done (d1), failed (f1) and canceled (c1), each
// with a callback, one that waits (a1) and one with a step at work (b1).
func oldDatabase(t *testing.T, version string) string {
	t.Helper()
	dump, err := os.ReadFile(filepath.Join("testdata", version+".sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "jobs.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(dump)); err != nil {
		t.Fatal(err)
	}
	return path
}

// The runs that ended before the columns count as told, and one that ends
// after does not; the step a stop left at work counts no crash.
func TestOpen_ADatabaseOfV2_197_0(t *testing.T) {
	path := oldDatabase(t, "v2.197.0")
	for range 2 { // The second open finds the columns.
		st, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if runs, err := st.Untold(); err != nil || len(runs) != 0 {
			t.Fatalf("%d runs to tell, %v", len(runs), err)
		}
		st.Close()
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n, crashed, err := st.takeOver(time.Now()); err != nil || n != 1 || len(crashed) != 0 {
		t.Fatalf("%d queued, %d crashed, %v", n, len(crashed), err)
	}
	if err := st.apply("00000000000000a1", nil, &RunChange{Status: Done, Finished: time.Now()}); err != nil {
		t.Fatal(err)
	}
	runs, err := st.Untold()
	if err != nil || !slices.EqualFunc(runs, []string{"00000000000000a1"}, func(r Run, id string) bool { return r.ID == id }) {
		t.Errorf("runs to tell %+v, %v", runs, err)
	}
}
