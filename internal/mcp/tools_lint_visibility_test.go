package mcp

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/projects"
)

// What memory_lint says of a link into a project its caller may not read
// does not tell what is there (BUG-178): an attachment that exists is
// reported as one that does not, and the headings of a note are not checked.
func TestMCP_LintOfAnotherProject(t *testing.T) {
	s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead})
	putFile(t, s, "secret/attachments/there.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "p/attachments/own.png", grayPNG(t, 10, 10, 1))
	all := context.WithValue(context.Background(), tokenCtxKey, auth.AdminToken())
	for path, body := range map[string]string{
		"secret/n.md": "# N\n\n## There\n",
		"p/img.md":    "# Img\n\n![[there.png]] ![[gone.png]] ![[own.png]]\n",
		"p/byPath.md": "# By path\n\n![[secret/attachments/there.png]] ![[secret/attachments/gone.png]]\n",
		"p/head.md":   "# Head\n\n[[secret/n#There]] [[secret/n#Gone]]\n",
	} {
		if err := s.writeAndIndex(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	lint := func(ctx context.Context, target string) bool {
		t.Helper()
		text := resultText(t, mustRes(s.handleLint(ctx, call(map[string]any{
			"project": "p", "rules": []any{"broken-wikilink", "broken-anchor"},
		}))))
		return strings.Contains(text, target)
	}
	for _, target := range []string{"\\\"there.png", "\\\"gone.png", "secret/attachments/there.png", "secret/attachments/gone.png"} {
		if !lint(ctx, target) {
			t.Errorf("a token of p: no issue for %s", target)
		}
	}
	if lint(ctx, "own.png") {
		t.Error("a token of p: its own attachment reported")
	}
	if there, gone := lint(ctx, "n#There"), lint(ctx, "n#Gone"); there != gone {
		t.Errorf("a token of p: heading that is there %v, one that is not %v", there, gone)
	}
	owner := func(who string) {
		t.Helper()
		for target, want := range map[string]bool{
			"there.png": false, "\\\"gone.png": true, "own.png": false, "attachments/gone.png": true, "n#There": false, "n#Gone": true,
		} {
			if got := lint(all, target); got != want {
				t.Errorf("%s: %s reported %v, want %v", who, target, got, want)
			}
		}
	}
	owner("the owner")

	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("secret", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(store)
	// Its notes are as ones that are not there, whatever heading the link names.
	if !lint(all, "\\\"there.png") || !lint(all, "n#Gone") || !lint(all, "n#There") {
		t.Error("a project hidden from MCP: the lint tells of its files")
	}
}
