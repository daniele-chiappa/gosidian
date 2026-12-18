package v1

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/discussion"
	gmcp "github.com/gosidian/gosidian/internal/mcp"
	"github.com/gosidian/gosidian/internal/vault"
)

// A person of the web UI reads a discussion, writes in it and pauses it,
// through the MCP server's rules: the owner speaks at level 100.
func TestDiscussions_ReadPostStatus(t *testing.T) {
	f := newNotesFixture(t)
	f.router.deps.Discussions = gmcp.New(vault.New(f.vaultRoot), f.idx, nil)
	f.seedNote(t, "p/squadra.md", "---\ntitle: squadra\ntype: team\n---\n\n```team\ncoordinator: capo\nroles:\n  capo:\n    run: claude.run\n    delegates_to: [dev]\n  dev:\n    run: claude.run\n```\n")
	f.seedNote(t, "p/rag.md", "---\ntitle: rag\ntype: discussion\n---\n\n```discussion\nteam: squadra\ntopic: Il RAG in due\n```\n")
	r := f.doAuthRecorder(http.MethodGet, "/api/v1/discussions?path=p/rag.md", "", nil)
	var page discussion.Page
	if r.code != http.StatusOK || json.Unmarshal([]byte(r.body), &page) != nil || page.Topic != "Il RAG in due" ||
		page.You == nil || page.You.Level != discussion.LevelOwner || page.You.Name != "owner" {
		t.Fatalf("read: %d %s", r.code, r.body)
	}
	r = f.doAuthRecorder(http.MethodPost, "/api/v1/discussions", `{"path":"p/rag.md","text":"Ciao @capo","priority":"high"}`, nil)
	if r.code != http.StatusOK || !strings.Contains(r.body, `"to":["capo"]`) {
		t.Fatalf("post: %d %s", r.code, r.body)
	}
	r = f.doAuthRecorder(http.MethodPost, "/api/v1/discussions", `{"path":"p/rag.md","status":"paused"}`, nil)
	if r.code != http.StatusOK || !strings.Contains(f.content(t, "p/rag.md"), "status: paused") {
		t.Fatalf("pause: %d %s", r.code, r.body)
	}
	r = f.doAuthRecorder(http.MethodGet, "/api/v1/discussions?path=p/rag.md", "", nil)
	page = discussion.Page{}
	if r.code != http.StatusOK || json.Unmarshal([]byte(r.body), &page) != nil || page.Status != discussion.StatusPaused ||
		len(page.Messages) != 1 || page.Messages[0].Author != "owner" || !page.Messages[0].Person {
		t.Fatalf("read again: %d %s", r.code, r.body)
	}
	for _, c := range []struct {
		method, url, body string
		code              int
	}{
		{http.MethodGet, "/api/v1/discussions?path=p/squadra.md", "", http.StatusBadRequest},
		{http.MethodGet, "/api/v1/discussions?path=p/none.md", "", http.StatusNotFound},
		{http.MethodGet, "/api/v1/discussions", "", http.StatusBadRequest},
		{http.MethodPost, "/api/v1/discussions", `{"path":"p/rag.md","status":"gone"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/discussions", `{"path":"p/rag.md","text":" "}`, http.StatusBadRequest},
		{http.MethodDelete, "/api/v1/discussions?path=p/rag.md", "", http.StatusMethodNotAllowed},
	} {
		if r := f.doAuthRecorder(c.method, c.url, c.body, nil); r.code != c.code {
			t.Errorf("%s %s %s: %d %s, want %d", c.method, c.url, c.body, r.code, r.body, c.code)
		}
	}
}
