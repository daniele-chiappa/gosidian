package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/jobs"
)

// deafExecutor runs the steps and does nothing when a run ended: a server of
// v2.197.0 that stopped as it saved a run's end, which it did not know.
type deafExecutor struct {
	*Engine
	ended chan string
}

func (d deafExecutor) Ended(run jobs.Run, _ []jobs.Step, _ *jobs.Ending) { d.ended <- run.ID }

// A child that ended as a server of v2.197.0 stopped told its parent
// nothing: the next start resumes it, in an each too.
func TestRecover_ResumesTheParentOfAnEndedChild(t *testing.T) {
	const hold = `
nodes:
  - {id: hold, use: wait.call, with: {timeout: 1h}}
  - {id: say, use: starlark, with: {input: "{{ hold.word }}", code: "output = input"}}
`
	for name, c := range map[string]struct{ parent, want string }{
		"one": {`
nodes:
  - {id: call, use: pipeline.run, with: {pipeline: hold}}
  - {id: after, use: starlark, with: {input: "{{ call.outputs.say }}", code: "output = input"}}
`, `"later"`},
		"each": {`
nodes:
  - {id: call, use: pipeline.run, each: "{{ trigger.list }}", with: {pipeline: hold}}
  - {id: after, use: starlark, with: {input: "{{ call }}", code: "output = [c['outputs']['say'] for c in input]"}}
`, `["later","later"]`},
	} {
		t.Run(name, func(t *testing.T) {
			e, host := newEngine(t, Config{})
			host.notes["p/hold.md"] = pipelineNote(hold)
			host.notes["p/parent.md"] = pipelineNote(c.parent)
			run, _, err := e.Start(StartRequest{Path: "p/parent.md", Trigger: TriggerManual, Input: map[string]any{"list": []any{1, 2}}})
			if err != nil {
				t.Fatal(err)
			}
			kid := func(n int) jobs.Run {
				t.Helper()
				var kids []jobs.Run
				eventually(t, func() bool { kids = childrenOf(t, e, "parent:"+run.ID+":"); return len(kids) == n }, "the child")
				return waitStatus(t, e, kids[0].ID, jobs.Waiting)
			}
			end := func(id string) {
				t.Helper()
				if err := e.Runner().Resume(id, "", json.RawMessage(`{"word":"later"}`)); err != nil {
					t.Fatal(err)
				}
				waitStatus(t, e, id, jobs.Done)
			}
			first := kid(1)
			waitStatus(t, e, run.ID, jobs.Waiting)
			deaf := deafExecutor{e, make(chan string, 1)}
			e.Runner().Register(Kind, deaf)
			end(first.ID)
			<-deaf.ended
			e.Runner().Register(Kind, e)
			allTold(t, e)

			e.Recover()
			if name == "each" {
				end(kid(2).ID)
			}
			waitStatus(t, e, run.ID, jobs.Done)
			if out := string(stepOf(t, e, run.ID, "after").Output); out != c.want {
				t.Errorf("after %s, want %s", out, c.want)
			}
		})
	}
}

// A parent whose child is still at work keeps waiting.
func TestRecover_LeavesTheParentOfAChildAtWork(t *testing.T) {
	e, host := newEngine(t, Config{})
	host.notes["p/hold.md"] = pipelineNote("nodes: [{id: hold, use: wait.call}]")
	host.notes["p/parent.md"] = pipelineNote("nodes: [{id: call, use: pipeline.run, with: {pipeline: hold}}, {id: own, use: wait.call, after: []}]")
	run, _, err := e.Start(StartRequest{Path: "p/parent.md", Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, jobs.Waiting)
	e.Recover()
	for _, name := range []string{"call", "own"} {
		if st := stepOf(t, e, run.ID, name); st.Status != jobs.Waiting {
			t.Errorf("%s is %s", name, st.Status)
		}
	}
}

// The files of the IN folder a run took do not stay working once it ended,
// whether the server stopped before it heard, or the run was faster than
// their mark.
func TestRecover_TheFilesOfAnEndedRun(t *testing.T) {
	f := newINFixture(t)
	f.host.notes["p/pipelines/each.md"] = pipelineNote("trigger: {on: in, kinds: [pdf]}\nnodes: [{id: a, use: starlark, with: {code: 'output = 1'}}]")
	f.write(t, "p/IN/a.pdf", "a")
	f.arrive(t)
	run := f.runs(t, "p/pipelines/each.md")[0]
	waitStatus(t, f.e, run.ID, jobs.Done)
	eventually(t, func() bool { return f.status(t, "p/IN/a.pdf").Status == infolder.StatusDone }, "the file done")
	if err := f.svc.SetStatus("p", []string{"p/IN/a.pdf"}, infolder.StatusWorking, run.ID); err != nil {
		t.Fatal(err)
	}
	f.e.Recover()
	if got := f.status(t, "p/IN/a.pdf"); got.Status != infolder.StatusDone {
		t.Errorf("the file is %s", got.Status)
	}
}
