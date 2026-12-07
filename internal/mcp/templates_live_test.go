package mcp

import (
	"context"
	"strings"
	"testing"
)

// The notes under <global>/templates/ are scaffold sources, copied into a
// project by memory_project_scaffold: a bot or a pipeline there is not one
// of the global project (BUG-166). Without globals the folder is an
// ordinary one.
func TestTemplatesAreNotLive(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetGlobal(true, "global", "global-private")
	ctx := context.Background()
	chat := "---\ntitle: Bot\ntype: chat\n---\n\n```chat\npipeline: pipelines/bot\n```\n"
	pipe := "---\ntitle: Copy\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: manual}\nnodes:\n  - id: a\n    use: starlark\n    with: {code: \"output = {}\"}\n```\n"
	for path, content := range map[string]string{
		"global/templates/rag/bots/assistant.md":  chat,
		"p/bots/assistant.md":                     chat,
		"global/templates/rag/pipelines/bot.md":   pipe,
		"global/pipelines/live.md":                pipe,
		"p/pipelines/copy.md":                     pipe,
		"global-private/templates/x/pipelines.md": pipe,
	} {
		if _, err := s.handleCreate(ctx, call(map[string]any{"path": path, "content": content})); err != nil {
			t.Fatal(err)
		}
	}

	notes, err := chatHost{s}.ChatNotes()
	if err != nil {
		t.Fatal(err)
	}
	var bots []string
	for _, n := range notes {
		bots = append(bots, n.Path)
	}
	if strings.Join(bots, "|") != "p/bots/assistant.md" {
		t.Errorf("bots %v, want p/bots/assistant.md alone", bots)
	}

	ps, err := pipelineHost{s}.Pipelines("")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, p := range ps {
		paths = append(paths, p.Path)
	}
	// Only the public global's templates are scaffold sources.
	if got := strings.Join(paths, "|"); got != "global-private/templates/x/pipelines.md|global/pipelines/live.md|p/pipelines/copy.md" {
		t.Errorf("pipelines %s", got)
	}
	p, err := pipelineHost{s}.Pipeline("global/templates/rag/pipelines/bot.md")
	if err != nil {
		t.Fatal(err)
	}
	if p.Err == nil || !strings.Contains(p.Err.Error(), "template") {
		t.Errorf("a template run as a pipeline: %v", p.Err)
	}

	// Without globals, global/templates/ is a folder like the others.
	s.SetGlobal(false, "global", "global-private")
	if notes, _ := (chatHost{s}).ChatNotes(); len(notes) != 2 {
		t.Errorf("without globals: %d bots, want 2", len(notes))
	}
	if ps, _ := (pipelineHost{s}).Pipelines(""); len(ps) != 4 {
		t.Errorf("without globals: %d pipelines, want 4", len(ps))
	}
}
