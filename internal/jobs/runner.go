package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Outcome is how a step ended, as its Executor reports it.
type Outcome struct {
	// Status is Done, Failed, Waiting (suspended until a call resumes it
	// or WaitUntil passes) or Queued (try again from RetryAt).
	Status    Status
	Output    json.RawMessage
	Error     string
	RetryAt   time.Time
	WaitUntil time.Time
	// Held, with Queued: the step waited for something outside it (a
	// plugin away, a provider's limit). It tries again from RetryAt in
	// the same attempt.
	Held bool
}

// Executor runs the steps of one kind of run.
type Executor interface {
	// Step runs one step. steps is the run as it stands, the step among
	// them. ctx ends with the step's lease or when the run is canceled.
	Step(ctx context.Context, run Run, step Step, steps []Step) Outcome
	// Next is called when a step changed: it says which pending steps
	// become queued, skipped or canceled, and, when the run ends, how. A
	// nil RunChange leaves the run's status to the runner: running while
	// steps are queued or running, waiting while only waits are left,
	// and, once every step ended, done, or failed if one failed.
	Next(run Run, steps []Step) ([]StepChange, *RunChange)
	// Crashed is how a try ends that the server went down with, too many
	// times for the step to run again as if nothing happened: Failed with
	// err, or Queued when the step has tries left.
	Crashed(run Run, step Step, err error) Outcome
	// Ended is told that the run reached an end state: end does the parts
	// of what that asks, those not done when a stop cut it short.
	Ended(run Run, steps []Step, end *Ending)
}

// Options tunes a Runner.
type Options struct {
	Workers int // steps run at once; default 2
	// InteractiveWorkers run only the steps of the interactive runs, which
	// the other workers also take before the rest: a chat's message does
	// not wait behind a long batch. 0: none of their own.
	InteractiveWorkers int
	Poll               time.Duration // how often the queue is read when nothing wakes it; default 2s
	Lease              time.Duration // how long a step may run; default 15m
	// Retention is how long the runs that ended are kept; 0 keeps them.
	Retention time.Duration
	Logger    *slog.Logger
	Now       func() time.Time
	// OnChange is told, after the change is saved, that a run changed: a
	// step started or ended, the run's status moved. For live updates.
	OnChange func(runID string)
	// Gate limits the steps under way of each resource (IMP-196); nil: no
	// limits.
	Gate *Gate
	// Fair takes the steps of a priority in turn among the projects, the
	// one with the fewest running first, instead of in the order of their
	// runs (IMP-196).
	Fair bool
}

// Runner runs the queued steps of the store on a pool of goroutines.
type Runner struct {
	store *Store
	opts  Options
	wake  chan struct{}

	mu       sync.Mutex
	execs    map[string]Executor
	running  map[string]map[string]context.CancelFunc // run → step → cancel
	runLocks map[string]*sync.Mutex
	telling  map[string]bool // the runs whose end is being told (ended)
}

// NewRunner is a runner on store.
func NewRunner(store *Store, opts Options) *Runner {
	if opts.Workers <= 0 {
		opts.Workers = 2
	}
	if opts.Poll <= 0 {
		opts.Poll = 2 * time.Second
	}
	if opts.Lease <= 0 {
		opts.Lease = 15 * time.Minute
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	r := &Runner{
		store:    store,
		opts:     opts,
		wake:     make(chan struct{}, 1),
		execs:    map[string]Executor{},
		running:  map[string]map[string]context.CancelFunc{},
		runLocks: map[string]*sync.Mutex{},
		telling:  map[string]bool{},
	}
	if g := opts.Gate; g != nil {
		// A place freed by a call outside the runner lets a queued step go.
		g.mu.Lock()
		g.onRelease = r.Wake
		g.mu.Unlock()
	}
	return r
}

// Gate is the runner's gate, nil when its resources have no limits.
func (r *Runner) Gate() *Gate { return r.opts.Gate }

// Workers are the runner's workers, and those of the interactive lane.
func (r *Runner) Workers() (int, int) { return r.opts.Workers, r.opts.InteractiveWorkers }

func (r *Runner) changed(runID string) {
	if r.opts.OnChange != nil {
		r.opts.OnChange(runID)
	}
}

// SetOnChange sets Options.OnChange after the runner is built (the
// executor that wants it comes later).
func (r *Runner) SetOnChange(fn func(runID string)) { r.opts.OnChange = fn }

// Store is the runner's store.
func (r *Runner) Store() *Store { return r.store }

// Register sets the executor of a kind of run.
func (r *Runner) Register(kind string, e Executor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.execs[kind] = e
}

// errNoExecutor: the runs of a kind that is off in this process.
var errNoExecutor = errors.New("jobs: no executor for kind")

func (r *Runner) executor(kind string) (Executor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.execs[kind]
	if !ok {
		return nil, fmt.Errorf("%w %q", errNoExecutor, kind)
	}
	return e, nil
}

// runLock serializes the changes to one run: two of its steps that end
// together must not both decide what comes next from a stale view.
func (r *Runner) runLock(id string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.runLocks[id]
	if !ok {
		m = &sync.Mutex{}
		r.runLocks[id] = m
	}
	return m
}

func (r *Runner) forgetRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.runLocks, id)
	delete(r.running, id)
}

// Wake reads the queue now instead of at the next poll.
func (r *Runner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Submit stores a run and queues the steps that can start. With an
// idempotency key already used for the same Ref, the stored run comes
// back and nothing starts: existing is true.
func (r *Runner) Submit(run Run, steps []Step) (Run, bool, error) {
	if _, err := r.executor(run.Kind); err != nil {
		return Run{}, false, err
	}
	stored, existing, err := r.store.CreateRun(run, steps)
	if err != nil || existing {
		return stored, existing, err
	}
	if err := r.advance(stored.ID); err != nil {
		return stored, false, err
	}
	r.Wake()
	now, err := r.store.Run(stored.ID)
	return now, false, err
}

// Resume ends a waiting step with output, and the run goes on. step ""
// resumes the only waiting step of the run.
func (r *Runner) Resume(runID, step string, output json.RawMessage) error {
	return r.EndWait(runID, step, Done, output, "")
}

// EndWait ends a waiting step as Done, with output, or as Failed, with
// errMsg, and the run goes on: a step that waited for another run fails
// when that run failed (pipeline.run, IMP-186). step "" ends the only
// waiting step of the run.
func (r *Runner) EndWait(runID, step string, status Status, output json.RawMessage, errMsg string) error {
	if status != Done && status != Failed {
		return fmt.Errorf("%w: a wait ends done or failed, not %s", ErrState, status)
	}
	l := r.runLock(runID)
	l.Lock()
	steps, err := r.store.Steps(runID)
	if err != nil {
		l.Unlock()
		return err
	}
	var target *Step
	for i := range steps {
		if steps[i].Status != Waiting || (step != "" && steps[i].Name != step) {
			continue
		}
		if target != nil {
			l.Unlock()
			return fmt.Errorf("%w: more than one step waits, name one", ErrState)
		}
		target = &steps[i]
	}
	if target == nil {
		l.Unlock()
		if len(steps) == 0 {
			return ErrNotFound
		}
		return fmt.Errorf("%w: no step waits", ErrState)
	}
	err = r.store.apply(runID, []StepChange{{Name: target.Name, Status: status, Output: output, Error: errMsg, Finished: r.opts.Now()}}, nil)
	l.Unlock()
	if err != nil {
		return err
	}
	if err := r.advance(runID); err != nil {
		return err
	}
	r.Wake()
	return nil
}

// RunAgain puts a waiting step back in the queue, in the same attempt: its
// node runs again from the start and finds done what it waited for (a
// pipeline.run in an each, IMP-201: the run of one element ended, the
// next element's starts). ErrState when the step does not wait.
func (r *Runner) RunAgain(runID, step string) error {
	l := r.runLock(runID)
	l.Lock()
	ok, err := r.store.requeueWaiting(runID, step, r.opts.Now())
	l.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: the step %s does not wait", ErrState, step)
	}
	if err := r.advance(runID); err != nil {
		return err
	}
	r.Wake()
	return nil
}

// Cancel stops a run: the steps not ended yet are canceled, the running
// ones see their context end.
func (r *Runner) Cancel(runID string) error { return r.CancelFor(runID, "canceled") }

// CancelFor is Cancel with the reason the run's error says.
func (r *Runner) CancelFor(runID, reason string) error {
	l := r.runLock(runID)
	l.Lock()
	run, err := r.store.Run(runID)
	if err != nil {
		l.Unlock()
		return err
	}
	if run.Status.Terminal() {
		l.Unlock()
		return fmt.Errorf("%w: the run already ended (%s)", ErrState, run.Status)
	}
	steps, err := r.store.Steps(runID)
	if err != nil {
		l.Unlock()
		return err
	}
	now := r.opts.Now()
	var changes []StepChange
	for _, st := range steps {
		if !st.Status.Terminal() {
			changes = append(changes, StepChange{Name: st.Name, Status: Canceled, Error: reason, Finished: now})
		}
	}
	err = r.store.apply(runID, changes, &RunChange{Status: Canceled, Error: reason, Finished: now})
	r.mu.Lock()
	for _, cancel := range r.running[runID] {
		cancel()
	}
	r.mu.Unlock()
	l.Unlock()
	if err != nil {
		return err
	}
	r.changed(runID)
	r.ended(runID)
	return nil
}

// advance asks the run's executor what comes after the run's current
// state, and applies it; when the run ended, it tells the executor.
func (r *Runner) advance(runID string) error {
	ended, err := r.next(runID)
	if ended {
		r.ended(runID)
	}
	return err
}

// next is advance without telling the executor that the run ended, which
// the caller does when ended is true: the end of a run may take long (its
// callback).
func (r *Runner) next(runID string) (ended bool, err error) {
	l := r.runLock(runID)
	l.Lock()
	run, err := r.store.Run(runID)
	if err != nil {
		l.Unlock()
		return false, err
	}
	if run.Status.Terminal() {
		l.Unlock()
		return false, nil
	}
	e, err := r.executor(run.Kind)
	if err != nil {
		l.Unlock()
		return false, err
	}
	steps, err := r.store.Steps(runID)
	if err != nil {
		l.Unlock()
		return false, err
	}
	changes, rc := e.Next(run, steps)
	now := r.opts.Now()
	for i := range changes {
		if changes[i].Status == Queued && changes[i].Queued.IsZero() {
			changes[i].Queued = now
		}
	}
	steps = applied(steps, changes)
	if rc == nil {
		rc = derive(run, steps, now)
	}
	if rc != nil && rc.Status.Terminal() {
		// The steps left behind by the end of the run.
		for _, st := range steps {
			if !st.Status.Terminal() {
				changes = append(changes, StepChange{Name: st.Name, Status: Canceled, Error: "the run ended", Finished: rc.Finished})
			}
		}
	}
	err = r.store.apply(runID, changes, rc)
	l.Unlock()
	if err != nil {
		return false, err
	}
	r.changed(runID)
	return rc != nil && rc.Status.Terminal(), nil
}

// applied is steps with changes applied, as the store will have them.
func applied(steps []Step, changes []StepChange) []Step {
	out := append([]Step(nil), steps...)
	for _, c := range changes {
		for i := range out {
			if out[i].Name == c.Name && !out[i].Status.Terminal() {
				out[i].Status = c.Status
				if c.Error != "" {
					out[i].Error = c.Error
				}
			}
		}
	}
	return out
}

// derive is the run's status from its steps, when the executor leaves it
// to the runner: nil when it does not change. A pending step waits for
// others: it keeps the run going only while some step can still move.
func derive(run Run, steps []Step, now time.Time) *RunChange {
	active, waiting, pending, failed := false, false, "", ""
	for _, st := range steps {
		switch st.Status {
		case Queued, Running:
			active = true
		case Waiting:
			waiting = true
		case Pending:
			if pending == "" {
				pending = st.Name
			}
		case Failed:
			if failed == "" {
				failed = st.Name + ": " + st.Error
			}
		}
	}
	switch {
	case active:
		if run.Status == Waiting {
			return &RunChange{Status: Running}
		}
		return nil
	case waiting:
		if run.Status != Waiting {
			return &RunChange{Status: Waiting}
		}
		return nil
	case failed != "":
		return &RunChange{Status: Failed, Error: failed, Finished: now}
	case pending != "":
		// Nothing can move any more, yet a step never started: the
		// executor left it pending.
		return &RunChange{Status: Failed, Error: pending + ": it could not start", Finished: now}
	default:
		return &RunChange{Status: Done, Finished: now}
	}
}

// Start runs the queue until ctx ends. It first puts back the steps a
// previous process left running, goes on with the runs it left between two
// writes, and tells the ends it did not finish telling.
func (r *Runner) Start(ctx context.Context) {
	n, crashed, err := r.store.takeOver(r.opts.Now())
	if err != nil {
		r.opts.Logger.Error("jobs: recovering the steps left running", "err", err)
	} else if n > 0 {
		r.opts.Logger.Info("jobs: steps left running by the last process queued again", "steps", n)
	}
	for _, st := range crashed {
		if err := r.crashed(st); err != nil {
			r.opts.Logger.Error("jobs: ending a step the server went down with", "run", st.RunID, "step", st.Name, "err", err)
		}
	}
	slots := make(chan struct{}, r.opts.Workers)
	islots := make(chan struct{}, max(r.opts.InteractiveWorkers, 0))
	var wg sync.WaitGroup
	defer wg.Wait()
	// Said at once, not when the steps ended: whoever stops the server may
	// kill it before they do.
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-ctx.Done()
		if err := r.store.stopping(); err != nil {
			r.opts.Logger.Error("jobs: saving that the server stops", "err", err)
		}
	}()
	// The ends of the runs this goroutine ended go on beside it: what the
	// executor does then (a callback to a service that does not answer)
	// must not hold the queue.
	endAll := func(ids []string) {
		if len(ids) == 0 {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, id := range ids {
				r.ended(id)
			}
		}()
	}
	untold, err := r.store.Untold()
	if err != nil {
		r.opts.Logger.Error("jobs: reading the runs whose end is not told", "err", err)
	} else if len(untold) > 0 {
		r.opts.Logger.Info("jobs: telling the end of runs the last process did not", "runs", len(untold))
	}
	ids := make([]string, 0, len(untold))
	for _, run := range untold {
		ids = append(ids, run.ID)
	}
	endAll(append(ids, r.goOn()...))
	launch := func(steps []Step, slots chan struct{}) {
		for _, st := range steps {
			slots <- struct{}{}
			wg.Add(1)
			go func(st Step) {
				defer wg.Done()
				defer func() { <-slots; r.Wake() }()
				defer r.opts.Gate.Release(st.Resources)
				r.runStep(ctx, st)
			}(st)
		}
	}
	ticker := time.NewTicker(r.opts.Poll)
	defer ticker.Stop()
	lastPrune := time.Time{}
	for {
		now := r.opts.Now()
		endAll(r.expireWaits(now))
		if r.opts.Retention > 0 && now.Sub(lastPrune) > time.Hour {
			lastPrune = now
			if n, err := r.store.Prune(now.Add(-r.opts.Retention)); err != nil {
				r.opts.Logger.Error("jobs: pruning old runs", "err", err)
			} else if n > 0 {
				r.opts.Logger.Info("jobs: old runs pruned", "runs", n)
			}
		}
		// The interactive lane first, so its workers take the interactive
		// steps and leave the others' workers to the rest.
		if free := cap(islots) - len(islots); free > 0 {
			steps, err := r.store.claim(now, free, r.opts.Lease, true, r.opts.Gate, r.opts.Fair)
			if err != nil {
				r.opts.Logger.Error("jobs: reading the queue", "err", err)
			}
			launch(steps, islots)
		}
		if free := r.opts.Workers - len(slots); free > 0 {
			steps, err := r.store.claim(now, free, r.opts.Lease, false, r.opts.Gate, r.opts.Fair)
			if err != nil {
				r.opts.Logger.Error("jobs: reading the queue", "err", err)
			}
			launch(steps, slots)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-r.wake:
		}
	}
}

// goOn asks what comes next for the runs a previous process left between
// two writes: a step ended, or a run stored, and what follows not queued
// yet. Without it nothing would ever move them. It returns the runs that
// ended so.
func (r *Runner) goOn() (ended []string) {
	ids, err := r.store.unsettled()
	if err != nil {
		r.opts.Logger.Error("jobs: reading the runs to go on with", "err", err)
		return nil
	}
	for _, id := range ids {
		end, err := r.next(id)
		if err != nil && !errors.Is(err, errNoExecutor) {
			r.opts.Logger.Error("jobs: going on with a run", "run", id, "err", err)
		}
		if end {
			ended = append(ended, id)
		}
	}
	return ended
}

// crashed ends the try of a step the server went down with crashLimit times
// or more; goOn then moves its run.
func (r *Runner) crashed(st Step) error {
	run, err := r.store.Run(st.RunID)
	if err != nil {
		return err
	}
	why := fmt.Errorf("the server went down %d times while this step ran", st.Crashes)
	r.opts.Logger.Error("jobs: a step's try failed", "run", st.RunID, "step", st.Name, "err", why)
	out := Outcome{Status: Failed, Error: why.Error()}
	if e, err := r.executor(run.Kind); err == nil {
		out = e.Crashed(run, st, why)
	}
	return r.save(st, out)
}

// expireWaits fails the waiting steps whose time is up, and returns the
// runs that ended so.
func (r *Runner) expireWaits(now time.Time) (ended []string) {
	steps, err := r.store.expiredWaits(now)
	if err != nil {
		r.opts.Logger.Error("jobs: reading the waits", "err", err)
		return nil
	}
	for _, st := range steps {
		l := r.runLock(st.RunID)
		l.Lock()
		err := r.store.apply(st.RunID, []StepChange{{Name: st.Name, Status: Failed, Error: "no call resumed it before " + st.WaitUntil.Format(time.RFC3339), Finished: now}}, nil)
		l.Unlock()
		end := false
		if err == nil {
			end, err = r.next(st.RunID)
		}
		if err != nil {
			r.opts.Logger.Error("jobs: ending an expired wait", "run", st.RunID, "step", st.Name, "err", err)
		}
		if end {
			ended = append(ended, st.RunID)
		}
	}
	return ended
}

func (r *Runner) register(st Step, cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running[st.RunID] == nil {
		r.running[st.RunID] = map[string]context.CancelFunc{}
	}
	r.running[st.RunID][st.Name] = cancel
}

func (r *Runner) unregister(st Step) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.running[st.RunID]; m != nil {
		delete(m, st.Name)
		if len(m) == 0 {
			delete(r.running, st.RunID)
		}
	}
}

func (r *Runner) runStep(ctx context.Context, st Step) {
	log := r.opts.Logger.With("run", st.RunID, "step", st.Name, "attempt", st.Attempt)
	// Registered before the run is read: a cancel either ends this context
	// or is what the run says below.
	sctx, cancel := context.WithDeadline(ctx, st.LeaseUntil)
	r.register(st, cancel)
	unregister := sync.OnceFunc(func() { cancel(); r.unregister(st) })
	defer unregister()
	run, err := r.store.Run(st.RunID)
	if err != nil {
		log.Error("jobs: loading the run", "err", err)
		return
	}
	if run.Status.Terminal() {
		// Canceled since the claim took the step.
		return
	}
	e, err := r.executor(run.Kind)
	if err != nil {
		_ = r.store.apply(st.RunID, []StepChange{{Name: st.Name, Status: Failed, Error: err.Error(), Finished: r.opts.Now()}}, nil)
		_ = r.advance(st.RunID)
		return
	}
	steps, err := r.store.Steps(st.RunID)
	if err != nil {
		log.Error("jobs: loading the steps", "err", err)
		return
	}
	r.changed(st.RunID)
	out := r.safeStep(sctx, e, run, st, steps)
	unregister()
	if ctx.Err() != nil && out.Status != Done {
		// The server is stopping: leave the step running, the next
		// process takes it back at its start.
		return
	}
	err = r.save(st, out)
	if err == nil {
		err = r.advance(st.RunID)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		log.Error("jobs: saving the step", "err", err)
	}
}

// save writes how a try of a step ended.
func (r *Runner) save(st Step, out Outcome) error {
	now := r.opts.Now()
	c := StepChange{Name: st.Name, Status: out.Status, Output: out.Output, Error: out.Error}
	switch out.Status {
	case Done, Failed:
		c.Finished = now
	case Queued:
		c.NotBefore, c.Queued, c.Held = out.RetryAt, now, out.Held
	case Waiting:
		c.WaitUntil = out.WaitUntil
	default:
		c.Status, c.Error, c.Finished = Failed, fmt.Sprintf("the executor answered status %q", out.Status), now
	}
	l := r.runLock(st.RunID)
	l.Lock()
	defer l.Unlock()
	return r.store.apply(st.RunID, []StepChange{c}, nil)
}

// safeStep runs a step, turning a panic into a failure.
func (r *Runner) safeStep(ctx context.Context, e Executor, run Run, st Step, steps []Step) (out Outcome) {
	defer func() {
		if p := recover(); p != nil {
			r.opts.Logger.Error("jobs: step panicked", "run", run.ID, "step", st.Name, "panic", p)
			out = Outcome{Status: Failed, Error: fmt.Sprintf("panic: %v", p)}
		}
	}()
	return e.Step(ctx, run, st, steps)
}
