package lint

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A pipeline or a bot that names a secret its project may not use is an
// issue, before it fails at night; without a server that knows, none is.
func TestLint_Secrets(t *testing.T) {
	l, v, idx := newTestLinter(t)
	call := func(secret string) string {
		return "---\ntitle: P\ntype: pipeline\n---\n\n```pipeline\nnodes: [{id: get, use: http.request, with: {url: https://api.example.com, secret_header: 'X-Api-Key=" + secret + "'}}]\n```\n"
	}
	seed(t, v, idx, "p/pipelines/own.md", call("own"))
	seed(t, v, idx, "p/pipelines/others.md", call("others"))
	seed(t, v, idx, "p/pipelines/later.md", call("{{ trigger.name }}"))
	seed(t, v, idx, "p/bot.md", "---\ntitle: Bot\ntype: chat\n---\n\n```chat\npipeline: pipelines/own\naccess:\n  signed: {secret: others}\n```\n")
	rules := []string{"pipeline-invalid", "chat-invalid"}
	issues, err := l.Run(context.Background(), "p", rules, "")
	if err != nil || len(issues) != 0 {
		t.Fatalf("a server without pipelines: %+v, %v", issues, err)
	}
	l.WithSecrets(func(project, name string) error {
		if project != "p" || name != "own" {
			return errors.New("not of " + project)
		}
		return nil
	})
	if issues, err = l.Run(context.Background(), "p", rules, ""); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, i := range issues {
		got[i.File] = i.Rule + ": " + i.Message
	}
	if len(got) != 2 || !strings.HasPrefix(got["p/pipelines/others.md"], "pipeline-invalid: a node of the pipeline would fail: node get: not of p") ||
		!strings.Contains(got["p/bot.md"], "chat-invalid: the bot at line 6: access.signed: not of p") {
		t.Errorf("issues: %v", got)
	}
}
