package pipeline

import "github.com/gosidian/gosidian/internal/jobs"

// Recover does of a run's end what the jobs database does not know is
// missing: it resumes the runs that wait for a run they started which ended,
// left so by v2.197.0 or older, which did not save what it told, and
// gives back the files of the IN folders marked as at work once their run had
// ended. An end the database knows is not all told is the runner's to finish,
// as it starts (jobs.Ending). Call it once as the server starts; what the
// runs do in the meantime, it finds done.
func (e *Engine) Recover() {
	store := e.runner.Store()
	waits, err := store.WaitingSteps()
	if err != nil {
		e.log.Error("pipeline: reading the runs that wait", "err", err)
	}
	for _, w := range waits {
		run, err := store.Run(w.RunID)
		if err != nil || run.Kind != Kind {
			continue
		}
		spec, err := SpecOf(run)
		if err != nil {
			continue
		}
		if n, ok := spec.Node(w.Name); ok && n.Use == "pipeline.run" {
			e.recoverParent(run, w.Name)
		}
	}
	if e.in == nil {
		return
	}
	ids, err := e.in.Store().WorkingRuns()
	if err != nil {
		e.log.Error("pipeline: reading the files at work", "err", err)
	}
	for _, id := range ids {
		if run, err := store.Run(id); err == nil {
			e.filesOfEnded(run)
		}
	}
}

// recoverParent resumes run's step node when no run it waits for is at
// work any more, and the last one's end was told.
func (e *Engine) recoverParent(run jobs.Run, node string) {
	kids, err := e.runner.Store().RunsByIdem(keyWaited + run.ID + ":" + node)
	if err != nil {
		e.log.Error("pipeline: the runs a run waits for", "run", run.ID, "node", node, "err", err)
		return
	}
	var last jobs.Run
	for _, k := range kids {
		// The prefix of a node is that of another whose id begins like it.
		if _, n, _, ok := parentOf(k.IdemKey); !ok || n != node {
			continue
		}
		if !k.Status.Terminal() {
			return
		}
		last = k
	}
	if last.ID == "" {
		return
	}
	if _, untold, err := e.runner.Store().Told(last.ID); err != nil || untold > 0 {
		return
	}
	steps, err := e.runner.Store().Steps(last.ID)
	if err != nil {
		return
	}
	e.log.Info("pipeline: a run waited for one that had ended", "run", run.ID, "child", last.ID)
	go e.endedChild(last, steps)
}

// filesOfEnded sets done, or error, on the files of the IN folder run took
// and left working, once it ended.
func (e *Engine) filesOfEnded(run jobs.Run) {
	if e.in == nil || !run.Status.Terminal() {
		return
	}
	if err := e.in.RunEnded(run.ID, run.Status == jobs.Done); err != nil {
		e.log.Warn("pipeline: the IN files of a run", "run", run.ID, "err", err)
	}
}
