package lint

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"
)

func TestLint_PipelineInvalid(t *testing.T) {
	l, v, idx := newTestLinter(t)
	block := func(y string) string {
		return "---\ntitle: P\ntype: pipeline\n---\n\n```pipeline\n" + y + "```\n"
	}
	seed(t, v, idx, "p/pipelines/good.md", block("nodes:\n  - {id: a, use: note.read, with: {path: x}}\n"))
	seed(t, v, idx, "p/pipelines/unknown.md", block("nodes:\n  - {id: a, use: shell.run}\n"))
	seed(t, v, idx, "p/pipelines/ref.md", block("nodes:\n  - {id: a, use: note.read, with: {path: \"{{ b.path }}\"}}\n  - {id: b, use: note.read, with: {path: x}}\n"))
	seed(t, v, idx, "p/pipelines/none.md", "---\ntitle: P\ntype: pipeline\n---\n\nNo block.\n")
	seed(t, v, idx, "p/notes/plain.md", "---\ntitle: Plain\n---\n\n```pipeline\nnot: [yaml\n```\n")
	issues, err := l.Run(context.Background(), "p", []string{"pipeline-invalid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, is := range issues {
		got[is.File] = is.Message
	}
	for file, want := range map[string]string{
		"p/pipelines/unknown.md": "shell.run",
		"p/pipelines/ref.md":     "b",
		"p/pipelines/none.md":    "no ```pipeline block",
	} {
		if !strings.Contains(got[file], want) {
			t.Errorf("%s: %q, want it to name %q", file, got[file], want)
		}
	}
	if len(got) != 3 {
		t.Errorf("issues: %+v", issues)
	}
}

// The lint reads a note's type by the index's rule (IMP-247): the field
// whatever its case, the tag only without a field. A note type: doc with
// the tag type:pipeline is no pipeline, for the lint as for the server.
func TestLint_PipelineTypeByTheIndexRule(t *testing.T) {
	l, v, idx := newTestLinter(t)
	for name, meta := range map[string]string{
		"field": "type: pipeline", "upper": "type: Pipeline", "tag": "tags: [type:pipeline]",
		"doc": "type: doc\ntags: [type:pipeline]",
	} {
		seed(t, v, idx, "p/pipelines/"+name+".md", "---\ntitle: P\n"+meta+"\n---\n\nNo block.\n")
	}
	issues, err := l.Run(context.Background(), "p", []string{"pipeline-invalid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, is := range issues {
		got = append(got, is.File)
	}
	sort.Strings(got)
	if want := []string{"p/pipelines/field.md", "p/pipelines/tag.md", "p/pipelines/upper.md"}; !slices.Equal(got, want) {
		t.Errorf("checked as pipelines: %v, want %v", got, want)
	}
}
