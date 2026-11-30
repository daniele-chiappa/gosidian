package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/parser"
)

// typedMetas are the ways a note can say, or seem to say, its type t: the
// field, the tag, both, the case, a list, a field that says another type
// next to the tag.
func typedMetas(t, extraTag string) []string {
	tags := func(ts ...string) string {
		if extraTag != "" {
			ts = append(ts, extraTag)
		}
		return "tags: [" + strings.Join(ts, ", ") + "]"
	}
	return []string{
		"type: " + t + "\n" + tags("type:"+t),
		"type: " + t + "\n" + tags(),
		tags("type:" + t),
		"type: " + strings.ToUpper(t[:1]) + t[1:] + "\n" + tags(),
		"type: [doc, " + t + "]\n" + tags(),
		"type: doc\n" + tags("type:"+t),
		tags("type:doc"),
	}
}

// seedTyped writes one note per meta under dir and returns the paths
// parser.HasType says are of type t.
func seedTyped(t *testing.T, s *Server, dir, typ string, metas []string) []string {
	t.Helper()
	var want []string
	for i, meta := range metas {
		p := fmt.Sprintf("%s/%s%02d.md", dir, typ, i)
		content := "---\ntitle: " + typ + fmt.Sprint(i) + "\n" + meta + "\n---\n\n# " + typ + "\n"
		res, err := s.handleCreate(context.Background(), call(map[string]any{"path": p, "content": content}))
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("seed %s: %v %+v", p, err, res)
		}
		if parser.HasType(meta, typ) {
			want = append(want, p)
		}
	}
	slices.Sort(want)
	return want
}

func refPaths(refs []noteRef) []string {
	var out []string
	for _, r := range refs {
		out = append(out, r.Path)
	}
	slices.Sort(out)
	return out
}

// The bootstrap's skills, agents and active plans, memory_skills and
// memory_plans read a note's type by one rule, the index's (IMP-247): a
// skill with the field and no tag is listed, one with type: doc and the
// tag type:skill is not, as memory_query has it.
func TestTypeReaders_TheIndexRule(t *testing.T) {
	s, _, _ := newTestServer(t)
	skills := seedTyped(t, s, "proj/skills", "skill", typedMetas("skill", ""))
	agents := seedTyped(t, s, "proj/agents", "agent", typedMetas("agent", ""))
	plans := seedTyped(t, s, "proj/plans", "plan", typedMetas("plan", "status:in-progress"))
	if len(skills) != 5 || len(agents) != 5 || len(plans) != 5 {
		t.Fatalf("HasType: %d skills, %d agents, %d plans", len(skills), len(agents), len(plans))
	}
	ctx := context.Background()

	res, _ := s.handleBootstrap(ctx, call(map[string]any{"project": "proj"}))
	var boot struct {
		Skills []noteRef `json:"available_skills"`
		Agents []noteRef `json:"available_agents"`
		Plans  []noteRef `json:"active_plans"`
	}
	if err := json.Unmarshal([]byte(resultText(t, res)), &boot); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what      string
		got, want []string
	}{
		{"bootstrap skills", refPaths(boot.Skills), skills},
		{"bootstrap agents", refPaths(boot.Agents), agents},
		{"bootstrap active plans", refPaths(boot.Plans), plans},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %v, want %v", c.what, c.got, c.want)
		}
	}

	res, _ = s.handleSkills(ctx, call(map[string]any{"project": "proj"}))
	var sk struct {
		Skills []skillEntry `json:"skills"`
	}
	_ = json.Unmarshal([]byte(resultText(t, res)), &sk)
	var got []string
	for _, e := range sk.Skills {
		got = append(got, e.Path)
	}
	slices.Sort(got)
	if !slices.Equal(got, skills) {
		t.Errorf("memory_skills: %v, want %v", got, skills)
	}

	res, _ = s.handlePlans(ctx, call(map[string]any{"project": "proj"}))
	var pl struct {
		Plans []planEntry `json:"plans"`
	}
	_ = json.Unmarshal([]byte(resultText(t, res)), &pl)
	got = nil
	for _, e := range pl.Plans {
		got = append(got, e.Path)
	}
	slices.Sort(got)
	if !slices.Equal(got, plans) {
		t.Errorf("memory_plans: %v, want %v", got, plans)
	}
}

// A handoff with the field and no tag is pending like the others, and a
// pipeline with the tag alone is a pipeline (IMP-247).
func TestTypeReaders_HandoffAndPipeline(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	for p, content := range map[string]string{
		"proj/handoffs/both.md":  "---\ntitle: both\ntype: handoff\nstatus: pending\ntags: [type:handoff]\n---\n\n## Summary\n\nx\n",
		"proj/handoffs/field.md": "---\ntitle: field\ntype: handoff\nstatus: pending\n---\n\n## Summary\n\nx\n",
		"proj/handoffs/tag.md":   "---\ntitle: tag\nstatus: pending\ntags: [type:handoff]\n---\n\n## Summary\n\nx\n",
		"proj/handoffs/doc.md":   "---\ntitle: doc\ntype: doc\nstatus: pending\ntags: [type:handoff]\n---\n\n## Summary\n\nx\n",
	} {
		res, err := s.handleCreate(ctx, call(map[string]any{"path": p, "content": content}))
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("seed %s: %v %+v", p, err, res)
		}
	}
	res, _ := s.handlePendingHandoffs(ctx, call(map[string]any{"project": "proj"}))
	var h struct {
		Handoffs []handoffEntry `json:"handoffs"`
	}
	_ = json.Unmarshal([]byte(resultText(t, res)), &h)
	var got []string
	for _, e := range h.Handoffs {
		got = append(got, e.Path)
	}
	slices.Sort(got)
	if want := []string{"proj/handoffs/both.md", "proj/handoffs/field.md", "proj/handoffs/tag.md"}; !slices.Equal(got, want) {
		t.Errorf("pending handoffs: %v, want %v", got, want)
	}

	for _, c := range []struct {
		meta string
		is   bool
	}{
		{"type: pipeline", true}, {"tags: [type:pipeline]", true}, {"type: Pipeline", true},
		{"type: doc\ntags: [type:pipeline]", false},
	} {
		p := pipelineHost{s: s}.fromNote("proj/pipelines/x.md", []byte("---\ntitle: x\n"+c.meta+"\n---\n\n# x\n"))
		notOne := p.Err != nil && strings.Contains(p.Err.Error(), "is not a pipeline note")
		if notOne == c.is {
			t.Errorf("%q: err %v, a pipeline: %v", c.meta, p.Err, c.is)
		}
	}
}
