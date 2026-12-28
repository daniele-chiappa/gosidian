package mcp

import (
	"fmt"
	"testing"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/pipeline"
)

// Every pipeline is listed, and so starts by its trigger: the ones after the
// first 500 of the vault, by path, were left out, and nothing said so.
func TestPipelines_All(t *testing.T) {
	s, _, _ := newTestServer(t)
	const n = index.QueryMaxLimit + 1
	content := []byte("---\ntype: " + pipeline.NoteType + "\n---\n")
	for i := range n {
		p := fmt.Sprintf("p/pipelines/n%03d.md", i)
		if err := s.vault.Save(p, content); err != nil {
			t.Fatal(err)
		}
		if err := s.index.Upsert(index.NoteDoc{Path: p, Title: p, Body: string(content)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{"", "p"} {
		ps, err := pipelineHost{s}.Pipelines(project)
		if err != nil || len(ps) != n || ps[n-1].Path != fmt.Sprintf("p/pipelines/n%03d.md", n-1) {
			t.Errorf("project %q: %d pipelines %v, want %d", project, len(ps), err, n)
		}
	}
}
