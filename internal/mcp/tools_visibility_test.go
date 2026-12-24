package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/projects"
)

func TestMCP_HiddenProjectFiltersListProjects(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	_, _ = s.vault.CreateProject("Visible")
	_, _ = s.vault.CreateProject("Hidden")

	pstore, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := pstore.Set("Hidden", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(pstore)

	res, _ := s.handleListProjects(ctx, call(map[string]any{}))
	body := resultText(t, res)
	if !strings.Contains(body, "Visible") {
		t.Errorf("missing Visible: %s", body)
	}
	if strings.Contains(body, "Hidden") {
		t.Errorf("Hidden leaked: %s", body)
	}
}

func TestMCP_HiddenProjectExplicit403OnListNotes(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	_, _ = s.vault.CreateProject("Hidden")

	pstore, _ := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	_ = pstore.Set("Hidden", projects.Flags{HiddenFromMCP: true})
	s.SetProjects(pstore)

	res, _ := s.handleListNotes(ctx, call(map[string]any{"project": "Hidden"}))
	msg := expectError(t, res)
	if !strings.Contains(msg, "hidden") {
		t.Errorf("expected hidden error, got %q", msg)
	}
}

func TestMCP_HiddenProjectFiltersSearch(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	admin := context.WithValue(context.Background(), tokenCtxKey, auth.AdminToken())
	_, _ = s.vault.CreateProject("Visible")
	_, _ = s.vault.CreateProject("Hidden")
	_, _ = s.handleCreate(admin, call(map[string]any{"path": "Visible/v.md", "content": "find me"}))
	_, _ = s.handleCreate(admin, call(map[string]any{"path": "Hidden/h.md", "content": "find me"}))

	pstore, _ := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	_ = pstore.Set("Hidden", projects.Flags{HiddenFromMCP: true})
	s.SetProjects(pstore)

	// vault-wide search: hidden project silently filtered
	res, _ := s.handleSearch(ctx, call(map[string]any{"query": "find"}))
	body := resultText(t, res)
	if !strings.Contains(body, "Visible/v.md") {
		t.Errorf("missing Visible hit: %s", body)
	}
	if strings.Contains(body, "Hidden/h.md") {
		t.Errorf("Hidden hit leaked: %s", body)
	}

	// explicit projects=[Hidden] → 403
	res, _ = s.handleSearch(ctx, call(map[string]any{"query": "find", "projects": []any{"Hidden"}}))
	msg := expectError(t, res)
	if !strings.Contains(msg, "hidden") {
		t.Errorf("expected hidden error, got %q", msg)
	}
}

// memory_recent and memory_backlinks list notes like the other listings:
// a project hidden from MCP stays out of them, and is refused when named
// (IMP-248). The recent notes are a full page: the hidden ones are left
// out before the limit.
func TestMCP_HiddenProjectFiltersRecentAndBacklinks(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	for _, p := range []string{"Hidden/h1.md", "Hidden/h2.md", "Hidden/h3.md"} {
		_, _ = s.handleCreate(ctx, call(map[string]any{"path": p, "content": "Links [[Visible/target]].\n"}))
	}
	_, _ = s.handleCreate(ctx, call(map[string]any{"path": "Visible/target.md", "content": "The target.\n"}))
	_, _ = s.handleCreate(ctx, call(map[string]any{"path": "Visible/v.md", "content": "Links [[Visible/target]].\n"}))
	// The hidden notes are the most recent ones.
	for i, p := range []string{"Visible/target.md", "Visible/v.md", "Hidden/h1.md", "Hidden/h2.md", "Hidden/h3.md"} {
		mt := time.Now().Add(time.Duration(i-10) * time.Minute)
		if err := os.Chtimes(filepath.Join(s.vault.Root, p), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.vault.ScanInto(s.index); err != nil {
		t.Fatal(err)
	}
	pstore, _ := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	_ = pstore.Set("Hidden", projects.Flags{HiddenFromMCP: true})
	s.SetProjects(pstore)

	var recent struct {
		Notes []recentNoteResponse `json:"notes"`
	}
	res, _ := s.handleRecent(ctx, call(map[string]any{"limit": 2}))
	decodeResult(t, res, &recent)
	if len(recent.Notes) != 2 || recent.Notes[0].Path != "Visible/v.md" || recent.Notes[1].Path != "Visible/target.md" {
		t.Errorf("recent = %+v, want the two visible notes", recent.Notes)
	}
	res, _ = s.handleRecent(ctx, call(map[string]any{"project": "Hidden"}))
	if msg := expectError(t, res); msg != `project "Hidden" is hidden from MCP by config` {
		t.Errorf("recent of the hidden project: %q", msg)
	}

	var back struct {
		Backlinks []backlinkEntry `json:"backlinks"`
	}
	res, _ = s.handleBacklinks(ctx, call(map[string]any{"path": "Visible/target.md"}))
	decodeResult(t, res, &back)
	if len(back.Backlinks) != 1 || back.Backlinks[0].Path != "Visible/v.md" {
		t.Errorf("backlinks = %+v, want Visible/v.md only", back.Backlinks)
	}
}

// The attachments of a project hidden from MCP stay out of the listing, as
// its notes do, and its notes out of who names an attachment.
func TestMCP_HiddenProjectFiltersAttachments(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	const file = "Visible/attachments/0011223344556677.txt"
	putFile(t, s, "Hidden/attachments/8899aabbccddeeff.txt", []byte("x"))
	putFile(t, s, file, []byte("y"))
	for _, p := range []string{"Hidden/n.md", "Visible/n.md"} {
		resultText(t, mustRes(s.handleCreate(ctx, call(map[string]any{"path": p, "content": "[f](/vault-files/" + file + ")\n"}))))
	}
	ps, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Set("Hidden", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(ps)

	var list struct{ Attachments []struct{ Path string } }
	decodeResult(t, mustRes(s.handleListAttachments(ctx, call(map[string]any{}))), &list)
	if len(list.Attachments) != 1 || list.Attachments[0].Path != file {
		t.Errorf("attachments %+v, want the visible one", list.Attachments)
	}
	var info struct {
		ReferencedBy []string `json:"referenced_by"`
	}
	decodeResult(t, mustRes(s.handleAttachmentInfo(ctx, call(map[string]any{"path": file}))), &info)
	if len(info.ReferencedBy) != 1 || info.ReferencedBy[0] != "Visible/n.md" {
		t.Errorf("referenced by %v, want the visible note", info.ReferencedBy)
	}
}
