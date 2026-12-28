package pipeline

import (
	"strconv"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/jobs"
)

// The runs of a pipeline that end together all count in its runs note.
func TestCount_RunsThatEndTogether(t *testing.T) {
	e, host := newEngine(t, Config{})
	host.notes["p/a.md"] = pipelineNote("nodes: [{id: a, use: starlark, with: {input: '{{ trigger.n }}', code: 'output = 1 // input'}}]")
	const n = 40
	for i := range n {
		if _, _, err := e.Start(StartRequest{Path: "p/a.md", Trigger: TriggerManual, Input: map[string]any{"n": i % 2}}); err != nil {
			t.Fatal(err)
		}
	}
	// Both days, should midnight come in between.
	eventually(t, func() bool {
		runs, failed := 0, 0
		for _, l := range strings.Split(host.note("p/a-runs.md"), "\n") {
			if m := dayLineRe.FindStringSubmatch(l); m != nil {
				r, _ := strconv.Atoi(m[2])
				f, _ := strconv.Atoi(m[3])
				runs, failed = runs+r, failed+f
			}
		}
		return runs == n && failed == n/2
	}, "40 runs, 20 failed, in the runs note")
	if runs, err := e.Runner().Store().Runs(jobs.RunFilter{Status: jobs.Failed}); err != nil || len(runs) != n/2 {
		t.Errorf("%d runs failed, %v", len(runs), err)
	}
}
