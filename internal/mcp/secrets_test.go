package mcp

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/secrets"
)

// The agent that writes a bot with a secret its project does not have is
// told in the answer, and by the lint, which tells of a pipeline too.
func TestSecrets_ToldWhenWritten(t *testing.T) {
	s, _ := pipelineServer(t)
	store, err := secrets.Open(filepath.Join(t.TempDir(), secrets.FileName), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	for name, project := range map[string]string{"site-key": "p", "other-key": "q"} {
		if err := store.Set(name, "invented-value"); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Assign(name, "test", project); err != nil {
			t.Fatal(err)
		}
	}
	js, err := jobs.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { js.Close() })
	s.SetPipelines(pipeline.New(s.PipelineHost(), jobs.NewRunner(js, jobs.Options{}), pipeline.Config{Location: time.UTC}, store, nil))
	ctx := context.Background()
	write := func(path, content string) string {
		t.Helper()
		return strings.Join(callNotesOf(func(ctx context.Context) {
			if res, err := s.handleCreate(ctx, call(map[string]any{"path": path, "content": content})); err != nil || res.IsError {
				t.Fatalf("create %s: %v %+v", path, err, res)
			}
		}), "\n")
	}
	bot := func(secret string) string {
		return "---\ntitle: Bot\ntype: chat\n---\n\n```chat\npipeline: pipelines/copy\naccess:\n  signed: {secret: " + secret + "}\n```\n"
	}
	if out := write("p/own.md", bot("site-key")); strings.Contains(out, "will not be configured") {
		t.Errorf("a bot with its project's secret: %s", out)
	}
	if out := write("p/others.md", bot("other-key")); !strings.Contains(out, "will not be configured: access.signed: the project") || strings.Contains(out, "invented-value") {
		t.Errorf("a bot with another project's: %s", out)
	}
	write("p/pipelines/call.md", "---\ntitle: Call\ntype: pipeline\n---\n\n```pipeline\nnodes: [{id: get, use: http.request, with: {url: https://api.example.com, secret_header: X-Api-Key=other-key}}]\n```\n")
	res, err := s.handleLint(ctx, call(map[string]any{"project": "p", "rules": []any{"pipeline-invalid", "chat-invalid"}}))
	if err != nil {
		t.Fatal(err)
	}
	out := resultText(t, res)
	for _, want := range []string{"p/others.md", "p/pipelines/call.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("the lint, want %s: %s", want, out)
		}
	}
	if strings.Contains(out, "p/own.md") {
		t.Errorf("the lint: %s", out)
	}
}
