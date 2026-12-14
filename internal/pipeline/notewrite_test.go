package pipeline

import (
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/parser"
)

// note.write appending to a note a person wrote keeps its frontmatter as
// written: the date stays a date, the order and the inline list stay, and
// no provenance makes it the pipeline's; a merge changes only its keys
// (an agent's diary, 2026-12-04).
func TestNoteWrite_KeepsAPersonsFrontmatter(t *testing.T) {
	e, host := newEngine(t, Config{})
	head := "---\ntitle: Check-in 2026-12-04\ntags: [journal, diario]\ncreated: 2026-12-04\n---\n"
	host.notes["p/diario/2026-12-04.md"] = head + "\n# Check-in\n\n- Peso: 70,0 kg\n"
	host.notes["p/morning.md"] = pipelineNote(`
trigger: {on: manual}
nodes:
  - id: section
    use: note.write
    with:
      path: diario/2026-12-04
      mode: append
      body: "## Dati dell'orologio\n\nSonno 7 h 50."
  - id: field
    use: note.write
    with:
      path: diario/2026-12-04
      frontmatter_merge: true
      frontmatter: {sleep_min: 470, created: "{{ trigger.none }}"}
`)
	r, _, err := e.Start(StartRequest{Path: "p/morning.md", Trigger: TriggerManual, Input: map[string]any{"none": "2026-12-04"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := waitStatus(t, e, r.ID, jobs.Done); got.Status != jobs.Done {
		t.Fatal(got.Error)
	}
	got := host.note("p/diario/2026-12-04.md")
	want := "---\ntitle: Check-in 2026-12-04\ntags: [journal, diario]\ncreated: 2026-12-04\nsleep_min: 470\n---\n" +
		"\n# Check-in\n\n- Peso: 70,0 kg\n\n## Dati dell'orologio\n\nSonno 7 h 50."
	if strings.TrimRight(got, "\n") != want {
		t.Errorf("the diary:\n%s\nwant:\n%s", got, want)
	}

	// A note the pipeline made gets the run that wrote it last (an engine
	// of its own: the fake host knows one pipeline that writes).
	e, host = newEngine(t, Config{})
	host.notes["p/made.md"] = "---\ntitle: Made\npipeline: '[[p/old]]'\npipeline_run: r0\n---\n\nFirst.\n"
	host.notes["p/again.md"] = pipelineNote(`
trigger: {on: manual}
nodes:
  - {id: more, use: note.write, with: {path: made, mode: append, body: Second.}}
`)
	r, _, err = e.Start(StartRequest{Path: "p/again.md", Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, r.ID, jobs.Done)
	made := host.note("p/made.md")
	// The run's id as YAML reads it: an id of digits and one e, such as
	// 8665639847683e06, is written quoted, or it would read as a number.
	run := parser.ParseFrontmatterFields(parser.ExtractFrontmatterRaw([]byte(made)))["pipeline_run"]
	if run != r.ID || !strings.Contains(made, "[[p/again]]") || strings.Contains(made, "[[p/old]]") ||
		!strings.Contains(made, "First.\n\nSecond.") || strings.Count(made, "pipeline_run:") != 1 {
		t.Errorf("the pipeline's note (run %s):\n%s", r.ID, made)
	}
}

// A note whose frontmatter ends the note, its closing --- without a
// newline, keeps the frontmatter closed when a body is written after it:
// the body was joined to the --- line.
func TestNoteWrite_FrontmatterThatEndsTheNote(t *testing.T) {
	for name, with := range map[string]string{
		"merge":  "      frontmatter_merge: true\n      body: \"New text\"\n",
		"append": "      mode: append\n      body: \"New text\"\n",
	} {
		e, host := newEngine(t, Config{})
		host.notes["p/x.md"] = "---\ntitle: Old\ntags: [a]\n---"
		host.notes["p/w.md"] = pipelineNote("trigger: {on: manual}\nnodes:\n  - id: w\n    use: note.write\n    with:\n      path: x\n" + with)
		r, _, err := e.Start(StartRequest{Path: "p/w.md", Trigger: TriggerManual})
		if err != nil {
			t.Fatal(err)
		}
		if got := waitStatus(t, e, r.ID, jobs.Done); got.Status != jobs.Done {
			t.Fatalf("%s: run %v %q", name, got.Status, got.Error)
		}
		note := host.note("p/x.md")
		if !strings.HasPrefix(note, "---\ntitle: Old\ntags: [a]\n---\n") || !strings.Contains(note, "New text") {
			t.Errorf("%s: note %q", name, note)
		}
	}
}
