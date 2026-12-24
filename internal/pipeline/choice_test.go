package pipeline

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/jobs"
)

// choiceSrc forks on trigger.kind: small from icons, large from photos,
// nothing from other; both waits for the two branches, tail comes after small.
const choiceSrc = `
nodes:
  - id: kind
    use: choice
    with:
      cases:
        - {exit: icons, when: '{{ trigger.kind == "icons" }}'}
        - {exit: photos, when: '{{ trigger.kind == "photos" }}'}
      default: other
      end: [other]
  - {id: small, use: starlark, after: [kind.icons], with: {code: "output = 'small'"}}
  - {id: tail, use: starlark, with: {code: "output = 'tail'"}}
  - {id: large, use: starlark, after: [kind.photos], with: {code: "output = 'large'"}}
  - id: both
    use: starlark
    after: [tail, large]
    with: {input: {small: "{{ small }}", large: "{{ large }}", exit: "{{ kind.exit }}"}, code: "output = input"}
`

// forkRun runs src with input to its end and gives its steps by name.
func forkRun(t *testing.T, src string, input any, want jobs.Status) (jobs.Run, map[string]StepView) {
	t.Helper()
	e, host := newEngine(t, Config{})
	host.notes["p/pipelines/fork.md"] = pipelineNote(src)
	run, _, err := e.Start(StartRequest{Path: "p/pipelines/fork.md", Trigger: TriggerManual, Input: input, Actor: "t"})
	if err != nil {
		t.Fatal(err)
	}
	run = waitStatus(t, e, run.ID, want)
	return run, viewsOf(t, e, run)
}

func viewsOf(t *testing.T, e *Engine, run jobs.Run) map[string]StepView {
	t.Helper()
	steps, err := e.Runner().Store().Steps(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]StepView{}
	for _, v := range StepViews(run, steps, 1<<10) {
		out[v.Name] = v
	}
	return out
}

func statuses(views map[string]StepView, names ...string) string {
	var out []string
	for _, n := range names {
		out = append(out, n+" "+string(views[n].Status))
	}
	return strings.Join(out, ", ")
}

func TestChoice_TakesOneExitAndSkipsTheOthers(t *testing.T) {
	for kind, want := range map[string]struct{ exit, steps, both string }{
		"icons":  {"icons", "small done, tail done, large skipped, both done", `{"exit":"icons","large":null,"small":"small"}`},
		"photos": {"photos", "small skipped, tail skipped, large done, both done", `{"exit":"photos","large":"large","small":null}`},
		// No case: the default, after which nothing runs, the join neither.
		"text": {"other", "small skipped, tail skipped, large skipped, both skipped", "null"},
	} {
		_, v := forkRun(t, choiceSrc, map[string]any{"kind": kind}, jobs.Done)
		if got := statuses(v, "small", "tail", "large", "both"); got != want.steps {
			t.Errorf("%s: %s, want %s", kind, got, want.steps)
		}
		if b, _ := json.Marshal(v["kind"].Output); string(b) != `{"exit":"`+want.exit+`"}` {
			t.Errorf("%s: the choice gave %s", kind, b)
		}
		if b, _ := json.Marshal(v["both"].Output); string(b) != want.both {
			t.Errorf("%s: both gave %s, want %s", kind, b, want.both)
		}
	}
}

// The first true case wins, and a node may start from more exits.
func TestChoice_FirstCaseAndANodeFromTwoExits(t *testing.T) {
	const src = `
nodes:
  - id: size
    use: choice
    with:
      cases: [{exit: yes, when: "{{ trigger.a }}"}, {exit: no, when: "{{ trigger.b }}"}, {exit: never, when: "{{ trigger.c }}"}]
  - {id: one, use: starlark, after: [size.yes, size.no], with: {code: "output = 1"}}
  - {id: two, use: starlark, after: [size.no], with: {code: "output = 2"}}
  - {id: three, use: starlark, after: [size.never], with: {code: "output = 3"}}
`
	_, v := forkRun(t, src, map[string]any{"a": true, "b": true}, jobs.Done)
	if got := statuses(v, "one", "two", "three"); got != "one done, two skipped, three skipped" {
		t.Errorf("both true: %s", got)
	}
	_, v = forkRun(t, src, map[string]any{"b": 1}, jobs.Done)
	if got := statuses(v, "one", "two", "three"); got != "one done, two done, three skipped" {
		t.Errorf("the second true: %s", got)
	}
}

func TestChoice_NoCaseAndNoDefaultFailsTheRun(t *testing.T) {
	run, v := forkRun(t, `
nodes:
  - {id: kind, use: choice, with: {cases: [{exit: icons, when: '{{ trigger.kind == "icons" }}'}]}}
  - {id: small, use: starlark, after: [kind.icons], with: {code: "output = 1"}}
`, map[string]any{"kind": "text"}, jobs.Failed)
	if want := "kind: no exit to take: none of its cases is true (icons) and it has no default"; run.Error != want {
		t.Errorf("error %q, want %q", run.Error, want)
	}
	if v["small"].Status != jobs.Canceled {
		t.Errorf("small %s, want canceled", v["small"].Status)
	}
}

// A choice skipped, by its condition or in a branch not taken, skips what
// starts from its exits; a node that waits for a done node as well runs, as
// it does beside a skipped one.
func TestChoice_SkippedAndBesideADoneNode(t *testing.T) {
	const src = `
nodes:
  - {id: prep, use: starlark, with: {code: "output = 1"}}
  - id: kind
    use: choice
    unless: "{{ trigger.off }}"
    with: {cases: [{exit: icons, when: '{{ trigger.kind == "icons" }}'}], default: other}
  - {id: small, use: starlark, after: [kind.icons], with: {code: "output = 1"}}
  - {id: inner, use: choice, after: [kind.other], with: {cases: [{exit: deep, when: "{{ prep }}"}]}}
  - {id: deep, use: starlark, after: [inner.deep], with: {code: "output = 1"}}
  - {id: mixed, use: starlark, after: [prep, kind.icons], with: {code: "output = 1"}}
`
	_, v := forkRun(t, src, map[string]any{"off": true}, jobs.Done)
	if got := statuses(v, "kind", "small", "inner", "deep", "mixed"); got != "kind skipped, small skipped, inner skipped, deep skipped, mixed done" {
		t.Errorf("skipped choice: %s", got)
	}
	if s := v["kind"].Skip; s == nil || s.Reason != "condition" {
		t.Errorf("kind skipped for %+v", s)
	}
	_, v = forkRun(t, src, map[string]any{"kind": "icons"}, jobs.Done)
	if got := statuses(v, "small", "inner", "deep", "mixed"); got != "small done, inner skipped, deep skipped, mixed done" {
		t.Errorf("icons: %s", got)
	}
}

func TestStepViews_SayWhyAStepWasSkipped(t *testing.T) {
	_, v := forkRun(t, choiceSrc, map[string]any{"kind": "photos"}, jobs.Done)
	if s := v["small"].Skip; s == nil || s.Reason != "exit" || s.Choice != "kind" || s.Taken != "photos" || strings.Join(s.After, ",") != "kind.icons" {
		t.Errorf("small skipped for %+v", s)
	}
	if s := v["tail"].Skip; s == nil || s.Reason != "after" || strings.Join(s.After, ",") != "small" {
		t.Errorf("tail skipped for %+v", s)
	}
	if v["large"].Skip != nil || v["kind"].Skip != nil {
		t.Error("a step that ran says why it was skipped")
	}
}

// A run resumed after a wait still knows the exit taken before it.
func TestChoice_ExitHoldsAcrossAWait(t *testing.T) {
	e, host := newEngine(t, Config{})
	host.notes["p/pipelines/fork.md"] = pipelineNote(`
nodes:
  - {id: ask, use: choice, with: {cases: [{exit: person, when: "{{ trigger.person }}"}], default: alone}}
  - {id: hold, use: wait.call, after: [ask.person]}
  - {id: reply, use: starlark, after: [hold, ask.alone], with: {input: "{{ hold.text }}", code: "output = input"}}
  - {id: solo, use: starlark, after: [ask.alone], with: {code: "output = 1"}}
`)
	run, _, err := e.Start(StartRequest{Path: "p/pipelines/fork.md", Trigger: TriggerManual, Input: map[string]any{"person": true}, Actor: "t"})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, jobs.Waiting)
	if err := e.Runner().Resume(run.ID, "hold", json.RawMessage(`{"text":"go"}`)); err != nil {
		t.Fatal(err)
	}
	run = waitStatus(t, e, run.ID, jobs.Done)
	v := viewsOf(t, e, run)
	if got := statuses(v, "hold", "reply", "solo"); got != "hold done, reply done, solo skipped" || v["reply"].Output != "go" {
		t.Errorf("%s, reply %v", got, v["reply"].Output)
	}
}

func TestParse_ChoiceRefusals(t *testing.T) {
	types := NewRegistry()
	const yes = `{exit: yes, when: "{{ trigger.a }}"}`
	next := func(after string) string {
		return "\n  - {id: b, use: note.read, after: [" + after + "], with: {path: x}}"
	}
	node := func(with, more string) string {
		return "nodes:\n  - {id: kind, use: choice, with: {" + with + "}" + more + "}"
	}
	for name, c := range map[string]struct{ src, want string }{
		"no cases":        {node("default: yes", "") + next("kind.yes"), `node "kind": with.cases is a list`},
		"unknown setting": {node("cases: ["+yes+"], else: no", "") + next("kind.yes"), `node "kind": with.else`},
		"unknown key":     {node("cases: [{exit: yes, if: x}]", "") + next("kind.yes"), `node "kind": case 1: if`},
		"bad name":        {node(`cases: [{exit: Yes-1, when: "{{ trigger.a }}"}]`, "") + next("kind.yes"), `exit "Yes-1"`},
		"a bool":          {node(`cases: [{exit: true, when: "{{ trigger.a }}"}]`, "") + next("kind.yes"), `exit "true"`},
		"twice":           {node("cases: ["+yes+"], default: yes", "") + next("kind.yes"), `exit "yes" is there twice`},
		"when missing":    {node("cases: [{exit: yes}]", "") + next("kind.yes"), `node "kind": exit "yes": when is one`},
		"when a text":     {node("cases: [{exit: yes, when: always}]", "") + next("kind.yes"), `node "kind": exit "yes": when is one`},
		"when unknown":    {node(`cases: [{exit: yes, when: "{{ z.a }}"}]`, "") + next("kind.yes"), `there is no node "z"`},
		"each":            {node("cases: ["+yes+"]", `, each: "{{ trigger.l }}"`) + next("kind.yes"), "it has no each"},
		"on_error":        {node("cases: ["+yes+"]", ", on_error: continue") + next("kind.yes"), "give it a default"},
		"unknown exit":    {node("cases: ["+yes+"]", "") + next("kind.yes, kind.maybe"), `node "b": after names "kind.maybe", but the choice "kind" has no exit "maybe" (yes)`},
		"no exit":         {node("cases: ["+yes+"]", "") + next("kind"), `node "b": it comes after the choice "kind" without its exit`},
		"no after":        {node("cases: ["+yes+"]", "") + "\n  - {id: b, use: note.read}", `node "b": it comes after the choice "kind" without its exit`},
		"never used":      {node("cases: ["+yes+"], default: no", "") + next("kind.yes"), `node "kind": no node starts from its exit "no"`},
		"end not an exit": {node("cases: ["+yes+"], end: [z]", "") + next("kind.yes"), `end names "z"`},
		"end used":        {node("cases: ["+yes+"], end: [yes]", "") + next("kind.yes"), `node "kind": its exit "yes" is in end, but node "b" starts from it`},
		"not a choice":    {"nodes:\n  - {id: a, use: note.read}" + next("a.body"), `node "b": after names "a.body", but "a" has no exits`},
		"not a node":      {"nodes:\n  - {id: a, use: note.read}" + next("z.yes"), `after names "z", which is not a node`},
		"cycle": {`nodes:
  - {id: a, use: note.read, after: [kind.again]}
  - {id: kind, use: choice, after: [a], with: {cases: [{exit: again, when: "{{ a.body }}"}]}}`, `node "a": the nodes after it lead back to it (a cycle, through the exit "kind.again")`},
		"each compares":  {`nodes: [{id: a, use: note.read, each: "{{ trigger.a == 1 }}"}]`, "each is a list"},
		"two operators":  {`nodes: [{id: a, use: note.read, when: "{{ trigger.a == 1 == 2 }}"}]`, "one comparison"},
		"no right side":  {`nodes: [{id: a, use: note.read, when: "{{ trigger.a == }}"}]`, "a side of the comparison is missing"},
		"open quotes":    {`nodes: [{id: a, use: note.read, when: '{{ trigger.a == "x }}'}]`, "not a text in quotes"},
		"ref not before": {`nodes: [{id: a, use: note.read, when: '{{ "x" == b.body }}'}, {id: b, use: note.read}]`, `"b" does not run before it`},
	} {
		_, err := Parse(c.src, types)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

func TestExpr_Comparisons(t *testing.T) {
	sc := scope{
		"trigger": map[string]any{"kind": "icons", "n": float64(3), "ok": true, "l": []any{float64(1)}, "odd": "a == b", "empty": ""},
		"index":   float64(0),
		// Ids a comparison reads as values are references alone.
		"true": map[string]any{"x": "node"},
	}
	for src, want := range map[string]any{
		`{{ trigger.kind == "icons" }}`:         true,
		`{{trigger.kind=='icons'}}`:             true,
		`{{ trigger.kind != "icons" }}`:         false,
		`{{ "photos" == trigger.kind }}`:        false,
		`{{ trigger.odd == "a == b" }}`:         true,
		`{{ trigger.odd != 'a != b' }}`:         true,
		`{{ trigger.n == 3 }}`:                  true,
		`{{ trigger.n == 3.0 }}`:                true,
		`{{ trigger.n == "3" }}`:                false,
		`{{ trigger.n != -3 }}`:                 true,
		`{{ index == 0 }}`:                      true,
		`{{ trigger.ok == true }}`:              true,
		`{{ trigger.missing == null }}`:         true,
		`{{ trigger.missing == "" }}`:           false,
		`{{ trigger.empty == "" }}`:             true,
		`{{ trigger.l == trigger.l }}`:          true,
		`{{ trigger.l == trigger.kind }}`:       false,
		`is it? {{ trigger.kind == "icons" }}`:  "is it? true",
		`x == y {{ trigger.n }} != z`:           "x == y 3 != z",
		`{{ true.x }}`:                          "node",
		`{{ trigger.kind == "{a}" }}`:           `{{ trigger.kind == "{a}" }}`,
		"{{ trigger.kind }} == {{ trigger.n }}": "icons == 3",
	} {
		if got, err := sc.eval(src); err != nil || got != want {
			t.Errorf("%s = %v (%v), want %v", src, got, err, want)
		}
	}
	if _, err := sc.eval("{{ trigger.kind.x == 1 }}"); err == nil {
		t.Error("a field of a text compared")
	}
}

// The spec a run keeps is JSON: the choice reads the same back.
func TestChoice_SurvivesTheRunsSpec(t *testing.T) {
	s, err := Parse(choiceSrc, NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	back, err := SpecOf(jobs.Run{Spec: b})
	if err != nil {
		t.Fatal(err)
	}
	n, _ := back.Node("kind")
	c, err := readChoice(n.With)
	if err != nil || strings.Join(c.exits(), ",") != "icons,photos,other" || strings.Join(c.end, ",") != "other" {
		t.Fatalf("%+v %v", c, err)
	}
}
