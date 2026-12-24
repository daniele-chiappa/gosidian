package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/projects"
)

// The media of an image or table note that points into a project the token
// may not read, or hidden from MCP, is what it is for a file that is not
// there (BUG-177): its type and size told the file exists.
func TestMCP_GetMediaOfAnotherProject(t *testing.T) {
	s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead})
	s.vault.SetMediaNotes(true)
	s.vault.SetTableNotes(true)
	putFile(t, s, "secret/attachments/there.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "secret/attachments/there.csv", []byte("a,b\n1,2\n"))
	media := func(ctx context.Context, kind, target string) string {
		t.Helper()
		putFile(t, s, "p/n.md", []byte("---\ntype: "+kind+"\nmedia: "+target+"\n---\n"))
		var got struct {
			Kind  string          `json:"kind"`
			Media json.RawMessage `json:"media"`
		}
		if err := json.Unmarshal([]byte(resultText(t, mustRes(s.handleGet(ctx, call(map[string]any{"path": "p/n.md"}))))), &got); err != nil {
			t.Fatal(err)
		}
		if got.Kind != kind {
			t.Errorf("%s: kind %q", target, got.Kind)
		}
		return strings.ReplaceAll(string(got.Media), "/gone.", "/there.")
	}
	same := func(ctx context.Context, who string) {
		t.Helper()
		for kind, ext := range map[string]string{"image": ".png", "table": ".csv"} {
			there, gone := media(ctx, kind, "secret/attachments/there"+ext), media(ctx, kind, "secret/attachments/gone"+ext)
			if there != gone || !strings.Contains(there, `"broken":true`) {
				t.Errorf("%s, %s: a file that is there %s, one that is not %s", who, kind, there, gone)
			}
		}
	}
	same(ctx, "a token of another project")

	all := context.WithValue(context.Background(), tokenCtxKey, auth.AdminToken())
	if got := media(all, "image", "secret/attachments/there.png"); strings.Contains(got, "broken") || !strings.Contains(got, `"mime":"image/png"`) || !strings.Contains(got, `"size":`) {
		t.Errorf("a token that may: %s", got)
	}
	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("secret", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(store)
	same(all, "a project hidden from MCP")
}
