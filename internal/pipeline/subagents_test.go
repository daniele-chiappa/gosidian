package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/fleet"
)

// herdedTeam gives the role doc two sub-agents: one as its note is, one
// with a harness block.
func herdedTeam(host *fakeHost, agents string) {
	host.put("p/squadra.md", strings.Replace(flowTeam, "  doc:\n    run: x.run\n", "  doc:\n    run: x.run\n    agents: "+agents+"\n", 1))
	host.put("p/agents/lettore.md", "---\ntitle: Lettore\ntype: agent\ndescription: Reads long notes.\n---\n\n# Lettore\n\nYou read, and say what matters.\n")
	host.put("p/agents/fonti.md", "---\ntype: agent\nharness:\n  name: source-finder\n  description: Finds the source of a claim.\n  model: opus\n  tools: [Read, mcp__gosidian__memory_search]\n---\n\n# Fonti\n\n## How\n\nSearch first.\n")
}

// The notes a role's agents name reach its executor as sub-agents, beside
// the system prompt, with no model of their own; a role without them, and
// an executor asked for nothing, are as before.
func TestTaskFlow_ARolesAgentsReachItsExecutor(t *testing.T) {
	e, host, c := flowEngine(t)
	c.agents = true
	herdedTeam(host, "[agents/lettore, \"[[p/agents/fonti]]\"]")
	c.answers = []map[string]any{{"text": "Wrote the note.", "wrote": []any{"p/kb/nota.md"}}}
	host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
	waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Completed }, "a completed")
	c.mu.Lock()
	defer c.mu.Unlock()
	got, err := json.Marshal(c.asked[0]["agents"])
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"description":"Reads long notes.","name":"lettore","prompt":"You read, and say what matters."},` +
		`{"description":"Finds the source of a claim.","name":"source-finder","prompt":"## How\n\nSearch first.","tools":["Read","mcp__gosidian__memory_search"]}]`
	if string(got) != want {
		t.Fatalf("agents:\n%s\nwant:\n%s", got, want)
	}
	if _, ok := c.asked[0]["system"]; ok {
		t.Fatalf("the sub-agents are not the role's prompt: %v", c.asked[0]["system"])
	}
}

// Each sub-agent receives the role's guides after its own text, the team's
// first, and not its skills.
func TestTaskFlow_TheSubAgentsReceiveTheGuides(t *testing.T) {
	e, host, c := flowEngine(t)
	c.agents = true
	herdedTeam(host, "[agents/lettore, agents/fonti]\n    guide: guide/doc\n    skills: [skills/cite]")
	host.put("p/squadra.md", strings.Replace(host.note("p/squadra.md"), "coordinator: capo\n", "coordinator: capo\nguide: regole\n", 1))
	host.put("p/regole.md", "# Regole\n\nNever invent.\n")
	host.put("p/guide/doc.md", "# Doc\n\nShort sentences.\n")
	host.put("p/skills/cite.md", "---\ntype: skill\n---\n\nCite.\n")
	c.answers = []map[string]any{{"text": "Wrote the note.", "wrote": []any{"p/kb/nota.md"}}}
	host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
	a := waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Completed }, "a completed")
	c.mu.Lock()
	defer c.mu.Unlock()
	guides := "\n\n# Guide: p/regole.md (p/regole.md)\n\nNever invent.\n\n# Guide: p/guide/doc.md (p/guide/doc.md)\n\nShort sentences."
	agents := asList(c.asked[0]["agents"])
	if len(agents) != 2 {
		t.Fatalf("agents: %v", agents)
	}
	for i, own := range []string{"You read, and say what matters.", "## How\n\nSearch first."} {
		if got := agents[i].(map[string]any)["prompt"]; got != own+guides {
			t.Errorf("sub-agent %d:\n%s\nwant:\n%s", i, got, own+guides)
		}
	}
	if s, _ := c.asked[0]["system"].(string); !strings.Contains(s, "# Skill: p/skills/cite.md") {
		t.Errorf("the role's agent has the skill: %q", s)
	}
	if strings.Contains(host.note(a.Path), "goes without the guide") {
		t.Errorf("every guide fits:\n%s", host.note(a.Path))
	}
}

// Guides that take the sub-agents over the limit do not stop a role that ran
// without them: each is left out where it does not fit, and the task, the
// step and the sub-agent say which.
func TestTaskFlow_AGuideThatDoesNotFitIsLeftOut(t *testing.T) {
	e, host, c := flowEngineWith(t, TaskConfig{MaxAttempts: 2, MaxPromptNotes: 1024})
	c.agents = true
	herdedTeam(host, "[agents/lettore, agents/fonti]\n    guide: guide/doc")
	host.put("p/guide/doc.md", "# Doc\n\n"+strings.Repeat("Short sentences. ", 40)+"\n")
	c.answers = []map[string]any{{"text": "Wrote the note.", "wrote": []any{"p/kb/nota.md"}}}
	host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
	a := waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Completed }, "a completed")
	c.mu.Lock()
	defer c.mu.Unlock()
	agents := asList(c.asked[0]["agents"])
	first, second := agents[0].(map[string]any)["prompt"].(string), agents[1].(map[string]any)["prompt"].(string)
	if !strings.Contains(first, "# Guide: p/guide/doc.md") || strings.Contains(second, "# Guide:") ||
		!strings.Contains(second, "The guide p/guide/doc.md (p/guide/doc.md) holds for you too, and is too long to be here") {
		t.Fatalf("the first has the guide, the second is told of it:\n%s\n---\n%s", first, second)
	}
	note := host.note(a.Path)
	if want := "role doc: sub-agent p/agents/fonti.md goes without the guide p/guide/doc.md: with it the role's sub-agents would be"; strings.Count(note, want) != 1 {
		t.Fatalf("the task does not say %q once:\n%s", want, note)
	}
}

// A pipeline that calls the executor itself hears of it from task.context.
func TestTaskContext_SaysTheGuidesLeftOut(t *testing.T) {
	e, host, _ := flowEngineWith(t, TaskConfig{MaxAttempts: 2, MaxPromptNotes: 1024})
	herdedTeam(host, "[agents/lettore, agents/fonti]\n    guide: guide/doc")
	host.put("p/guide/doc.md", "# Doc\n\n"+strings.Repeat("Short sentences. ", 40)+"\n")
	host.put("p/pipelines/squadra-work.md", pipelineNote(`trigger: {on: task, team: "[[p/squadra]]", coordinator: false}
nodes:
  - {id: ctx, use: task.context}
  - {id: done, use: task.complete, with: {report: "Out: {{ ctx.guides_left_out }}"}}
`))
	host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
	a := waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Completed }, "a completed")
	if note := host.note(a.Path); strings.Count(note, "sub-agent p/agents/fonti.md goes without the guide p/guide/doc.md") != 1 || strings.Contains(note, "sub-agent p/agents/lettore.md goes") {
		t.Fatalf("the output does not say it once:\n%s", note)
	}
}

// What the office's map says of a role's sub-agents is what its run would.
func TestSubAgentProblems(t *testing.T) {
	e, host, c := flowEngineWith(t, TaskConfig{MaxPromptNotes: 1024})
	c.agents = true
	read := func(p string) (NoteData, error) { return host.ReadNote("p", p) }
	herdedTeam(host, "[]")
	host.put("p/regole.md", "# Regole\n\n"+strings.Repeat("Never invent. ", 80))
	host.put("p/skills/cite.md", "---\ntype: skill\n---\n\nCite.\n")
	host.put("p/agents/lungo.md", "---\ntype: agent\n---\n\n"+strings.Repeat("Read the page. ", 80))
	host.put("p/agents/bash.md", "---\ntype: agent\nharness:\n  tools: [Bash]\n---\n\nRun.\n")
	host.put("p/agents/misto.md", "---\ntype: agent\nharness:\n  tools: [Bash, Read, mcp__gosidian__memory_get]\n---\n\nRun.\n")
	for name, tc := range map[string]struct {
		agents []string
		guide  string
		tools  []string
		old    bool
		want   string
	}{
		"none": {old: true},
		"fine": {agents: []string{"p/agents/lettore.md", "p/agents/fonti.md"}, tools: []string{"Read"}},
		"all of them": {agents: []string{"p/agents/no.md", "p/skills/cite.md", "p/agents/lettore.md"},
			want: "p/agents/no.md stops=true role doc: sub-agent p/agents/no.md is no note of the project\n" +
				"p/skills/cite.md stops=true role doc: sub-agent p/skills/cite.md is no note type: agent"},
		"a guide left out": {agents: []string{"p/agents/lettore.md"}, guide: "p/regole.md",
			want: "p/agents/lettore.md stops=false role doc: sub-agent p/agents/lettore.md goes without the guide p/regole.md: with it the role's sub-agents would be 1203 bytes, over [agents] max_prompt_notes (1024): shorten the guide, give the role fewer sub-agents, or raise the setting"},
		"too long": {agents: []string{"p/agents/lungo.md"},
			want: " stops=true role doc: its sub-agents are 1216 bytes, over [agents] max_prompt_notes (1024): give the role fewer, or raise the setting"},
		"an old plugin": {agents: []string{"p/agents/lettore.md"}, old: true,
			want: " stops=true role doc names sub-agents (agents), which its executor x.run does not take: a version of its plugin that has them, with its manifest accepted, or a role without them"},
		"tools": {agents: []string{"p/agents/bash.md", "p/agents/misto.md"}, tools: []string{"Read", "Grep"},
			want: "p/agents/bash.md stops=true role doc: sub-agent p/agents/bash.md names tools its executor x.run does not give (Bash): none is left, and the run stops\n" +
				"p/agents/misto.md stops=false role doc: sub-agent p/agents/misto.md names tools its executor x.run does not give (Bash): it goes without them"},
	} {
		t.Run(name, func(t *testing.T) {
			c.agents, c.old, c.tools = !tc.old, tc.old, tc.tools
			var got []string
			for _, p := range e.SubAgentProblems(fleet.Team{Path: "p/squadra.md", Guide: tc.guide}, fleet.Role{Name: "doc", Run: "x.run", Agents: tc.agents}, read) {
				got = append(got, fmt.Sprintf("%s stops=%v %s", p.Path, p.Stops, p.Msg))
			}
			if strings.Join(got, "\n") != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), tc.want)
			}
		})
	}
	// An executor nobody registered is the role's problem, said elsewhere.
	bare, _ := newEngine(t, Config{})
	if got := bare.SubAgentProblems(fleet.Team{Path: "p/squadra.md"}, fleet.Role{Name: "doc", Run: "y.run", Agents: []string{"p/agents/lettore.md"}}, read); got != nil {
		t.Errorf("no executor: %v", got)
	}
}

func TestTaskFlow_ARoleWithoutAgentsAsksNone(t *testing.T) {
	e, host, c := flowEngine(t)
	c.agents = true
	c.answers = []map[string]any{{"text": "Wrote the note.", "wrote": []any{"p/kb/nota.md"}}}
	host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
	waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Completed }, "a completed")
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.asked[0]["agents"]; ok {
		t.Fatalf("agents: %v", v)
	}
}

// What is wrong with a role's agents stops its run before the agent: the
// task fails and says why.
func TestTaskFlow_AgentsThatCannotBeStopTheRun(t *testing.T) {
	note := func(front, body string) string { return "---\ntype: agent\n" + front + "---\n\n# X\n\n" + body }
	for name, tc := range map[string]struct {
		agents, note, why string
		old               bool
	}{
		"missing":         {agents: "[agents/x]", why: "role doc: sub-agent p/agents/x.md is no note of the project"},
		"another project": {agents: "[\"[[p/../q/agents/x]]\"]", why: "is no note of the project p"},
		"no agent":        {agents: "[agents/x]", note: "---\ntype: skill\n---\n\nCite.\n", why: "role doc: sub-agent p/agents/x.md is no note type: agent"},
		"no text":         {agents: "[agents/x]", note: note("", ""), why: "role doc: sub-agent p/agents/x.md has no text"},
		"a bad name":      {agents: "[agents/x]", note: note("harness:\n  name: due parole\n", "Read.\n"), why: `the name "due parole" is not letters`},
		"the same name":   {agents: "[agents/x, agents/lettore]", note: note("harness:\n  name: lettore\n", "Read.\n"), why: "are both named lettore"},
		"too long":        {agents: "[agents/x]", note: note("", strings.Repeat("Read the page. ", 5000)), why: "its sub-agents are 750"},
		"an old plugin":   {agents: "[agents/lettore]", old: true, why: "role doc names sub-agents (agents), which its executor x.run does not take"},
	} {
		t.Run(name, func(t *testing.T) {
			e, host, c := flowEngine(t)
			c.agents, c.old = !tc.old, tc.old
			herdedTeam(host, tc.agents)
			if tc.note != "" {
				host.put("p/agents/x.md", tc.note)
			}
			if name == "another project" {
				// The block does not read: the team takes no task.
				_, problems := fleet.Parse("roles:\n  doc: {run: x.run, agents: "+tc.agents+"}\n", "p/squadra.md")
				if len(problems) != 1 || !strings.Contains(problems[0].Msg, tc.why) {
					t.Fatalf("problems: %v", problems)
				}
				return
			}
			c.answers = []map[string]any{{"text": "Wrote the note.", "wrote": []any{"p/kb/nota.md"}}}
			host.put("p/tasks/a.md", taskNote("nota", "doc", "submitted", ""))
			a := waitTask(t, e, host, "p/tasks/a.md", func(x fleet.Task) bool { return x.Status == fleet.Failed }, "a failed")
			if note := host.note(a.Path); !strings.Contains(note, tc.why) {
				t.Fatalf("the task does not say %q:\n%s", tc.why, note)
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if len(c.asked) != 0 {
				t.Fatalf("the agent ran: %v", c.asked)
			}
		})
	}
}
