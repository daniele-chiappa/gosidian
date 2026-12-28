package jobs

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Ending is the end of a run as its executor tells it (Executor.Ended), in
// parts whose names the executor gives. The database knows from the write
// that ends the run that its end is not told yet, and which parts were:
// after a stop halfway the next start calls Ended again, and only what is
// left is done.
type Ending struct {
	r     *Runner
	runID string
	later sync.WaitGroup
	async bool
}

// Do does a part, unless it was told. It is not saved: a stop before all of
// the end is told does it again, so do must be safe to repeat.
func (e *Ending) Do(part string, do func()) {
	if !e.Told(part) {
		e.guard(part, do)
	}
}

// Once does a part, unless it was told, and saves it. A stop between the
// two does it again.
func (e *Ending) Once(part string, do func()) {
	if !e.Told(part) {
		e.guard(part, do)
		e.Save(part)
	}
}

// Later is Do for a part that waits for something: it goes on after Ended
// returned, and the run's end is told once it is done.
func (e *Ending) Later(part string, do func()) {
	e.async = true
	e.later.Add(1)
	go func() {
		defer e.later.Done()
		e.Do(part, do)
	}()
}

// guard does a part. One that panics is given up: the next start would do
// it again, and end the server at every start.
func (e *Ending) guard(part string, do func()) {
	defer func() {
		if p := recover(); p != nil {
			e.r.opts.Logger.Error("jobs: telling the end of a run panicked", "run", e.runID, "part", part, "panic", p)
		}
	}()
	do()
}

// Told says whether part is saved as told.
func (e *Ending) Told(part string) bool {
	told, _, err := e.r.store.Told(e.runID)
	if err != nil {
		e.r.opts.Logger.Error("jobs: reading what is told of a run's end", "run", e.runID, "err", err)
	}
	return slices.Contains(told, part)
}

// Save saves part as told, or a mark of the executor's own (no comma).
func (e *Ending) Save(part string) {
	if err := e.r.store.Tell(e.runID, part); err != nil {
		e.r.opts.Logger.Error("jobs: saving what is told of a run's end", "run", e.runID, "part", part, "err", err)
	}
}

// ended tells the executor that a run ended, unless it was told, or is being
// told by another goroutine.
func (r *Runner) ended(runID string) {
	r.mu.Lock()
	busy := r.telling[runID]
	r.telling[runID] = true
	r.mu.Unlock()
	if busy {
		return
	}
	free := func() {
		r.mu.Lock()
		delete(r.telling, runID)
		r.mu.Unlock()
		r.forgetRun(runID)
	}
	e, run, steps, err := r.untold(runID)
	if e == nil {
		if err != nil && !errors.Is(err, errNoExecutor) {
			r.opts.Logger.Error("jobs: telling the end of a run", "run", runID, "err", err)
		}
		free()
		return
	}
	end := &Ending{r: r, runID: runID}
	e.Ended(run, steps, end)
	finish := func() {
		defer free()
		end.later.Wait()
		if err := r.store.allTold(runID); err != nil {
			r.opts.Logger.Error("jobs: saving that the end of a run is told", "run", runID, "err", err)
		}
	}
	if end.async {
		go finish()
	} else {
		finish()
	}
}

// untold loads a run whose end is still to tell, with its executor: nil when
// it is told, cannot be, or is given up. One the server went down with
// crashLimit times would bring it down at every start.
func (r *Runner) untold(runID string) (Executor, Run, []Step, error) {
	told, n, err := r.store.Told(runID)
	if err != nil || n == 0 {
		return nil, Run{}, nil, err
	}
	if n > crashLimit {
		err := fmt.Errorf("given up: the server went down %d times before it was all told (told: %s)", n-1, strings.Join(told, ", "))
		return nil, Run{}, nil, errors.Join(err, r.store.allTold(runID))
	}
	run, err := r.store.Run(runID)
	if err != nil {
		return nil, Run{}, nil, err
	}
	steps, err := r.store.Steps(runID)
	if err != nil {
		return nil, Run{}, nil, err
	}
	e, err := r.executor(run.Kind)
	return e, run, steps, err
}

// Untold are the runs whose end is not all told, by when they ended.
func (s *Store) Untold() ([]Run, error) {
	rows, err := s.db.Query(`SELECT ` + runCols + ` FROM runs WHERE untold > 0 ORDER BY finished, id`)
	if err != nil {
		return nil, err
	}
	return scanRuns(rows)
}

// Told is what is saved of the end of a run (Ending.Save), in its order.
// untold is 0 when all of it is told, else 1 and one more for each time the
// server went down before it was.
func (s *Store) Told(runID string) (told []string, untold int, err error) {
	var list string
	err = s.db.QueryRow(`SELECT told, untold FROM runs WHERE id = ?`, runID).Scan(&list, &untold)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return splitList(list), untold, err
}

// Tell saves part as told of a run whose end is not all told.
func (s *Store) Tell(runID, part string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE runs SET told = CASE WHEN told = '' THEN ? ELSE told || ',' || ? END WHERE id = ? AND untold > 0`, part, part, runID)
	return err
}

// allTold saves that nothing is left of the end of a run. It is the one write
// that does not wait for the disk: a power loss that takes it back leaves what
// is safe to do again, and a wait more for each run would slow down a long
// batch of short ones. The writes hold mu, so none other goes without it.
func (s *Store) allTold(runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`PRAGMA synchronous = NORMAL`); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE runs SET untold = 0, told = '' WHERE id = ?`, runID)
	_, ferr := s.db.Exec(`PRAGMA synchronous = FULL`)
	return errors.Join(err, ferr)
}
