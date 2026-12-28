package pipeline

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/jobs"
)

// spendingNode fails with what it spent, then succeeds.
type spendingNode struct{ fails, calls atomic.Int32 }

func (n *spendingNode) Run(context.Context, *Env, map[string]any) (any, error) {
	spent := map[string]any{"cost": 0.25, "usage": map[string]any{"total_tokens": 100}}
	if n.calls.Add(1) <= n.fails.Load() {
		return nil, FailedWith{Output: spent, Err: errors.New("stopped at its limits")}
	}
	return spent, nil
}

// What a try that failed spent counts, when another try follows it too: for
// its step, its task, its team's day and the run's cap.
func TestRetry_WhatEachTrySpentCounts(t *testing.T) {
	for _, c := range []struct {
		name  string
		fails int32
		want  jobs.Status
	}{{"ends well", 2, jobs.Done}, {"ends failed", 3, jobs.Failed}} {
		t.Run(c.name, func(t *testing.T) {
			e, host := taskEngine(t)
			node := &spendingNode{}
			node.fails.Store(c.fails)
			e.Types().Register("spend", node)
			host.notes["p/pipelines/work.md"] = pipelineNote("trigger: {on: task}\nnodes:\n  - id: work\n    use: spend\n    retry: {attempts: 3, backoff: 1ms}\n")
			host.notes["p/tasks/a.md"] = taskNote("pagina", "dev", "submitted", "")
			e.TickTasks()
			runs, err := e.Runner().Store().Runs(jobs.RunFilter{Ref: "p/pipelines/work.md"})
			if err != nil || len(runs) != 1 {
				t.Fatalf("%d runs, %v", len(runs), err)
			}
			waitStatus(t, e, runs[0].ID, c.want)
			if st := stepOf(t, e, runs[0].ID, "work"); st.CostUSD != 0.75 || st.Tokens != 300 {
				t.Errorf("the step spent %v USD, %d tokens", st.CostUSD, st.Tokens)
			}
			steps, _ := e.Runner().Store().Steps(runs[0].ID)
			if n := tokensUsed(steps); n != 300 {
				t.Errorf("the run used %d tokens, want 300", n)
			}
			sp, err := e.TeamSpend("p", "p/squadra.md")
			if err != nil || sp.CostUSD != 0.75 {
				t.Errorf("the team spent %+v, %v", sp, err)
			}
			waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.CostUSD >= 0.75 && x.Tokens >= 300 }, "the task's cost")
		})
	}
}
