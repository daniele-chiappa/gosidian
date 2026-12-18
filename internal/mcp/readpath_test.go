package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/vault"
)

// The read path of the notes as an agent sees it: what the listings leave
// out, where a long body is cut, which notes the bootstrap names, and what
// a read costs.

func createAll(t *testing.T, s *Server, files map[string]string) {
	t.Helper()
	for p, c := range files {
		if res, err := s.handleCreate(context.Background(), call(map[string]any{"path": p, "content": c})); err != nil || res.IsError {
			t.Fatalf("create %s: %v %+v", p, err, res)
		}
	}
}

// A listing without a project leaves out the notes of a project hidden
// from MCP; named, that project is refused.
func TestListings_HiddenProjectVaultWide(t *testing.T) {
	s, _, _ := newTestServer(t)
	ps, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Set("secret", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(ps)
	createAll(t, s, map[string]string{
		"open/a.md":      "---\ntags: [type:plan]\n---\n# A\n",
		"secret/b.md":    "---\ntags: [type:plan]\n---\n# B\n",
		"secretive/c.md": "---\ntags: [type:plan]\n---\n# C\n",
	})
	ctx := context.Background()
	paths := func(name string, args map[string]any, fn func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error)) []string {
		t.Helper()
		res, err := fn(ctx, call(args))
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", name, err, res)
		}
		var got struct {
			Notes []noteRef `json:"notes"`
		}
		decodeResult(t, res, &got)
		var out []string
		for _, n := range got.Notes {
			out = append(out, n.Path)
		}
		slices.Sort(out)
		return out
	}
	want := []string{"open/a.md", "secretive/c.md"}
	if got := paths("list_notes", map[string]any{}, s.handleListNotes); !slices.Equal(got, want) {
		t.Errorf("list_notes = %v, want %v", got, want)
	}
	if got := paths("notes_by_tag", map[string]any{"tag": "type:plan"}, s.handleNotesByTag); !slices.Equal(got, want) {
		t.Errorf("notes_by_tag = %v, want %v", got, want)
	}
	for name, fn := range map[string]func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error){"list_notes": s.handleListNotes, "notes_by_tag": s.handleNotesByTag} {
		res, _ := fn(ctx, call(map[string]any{"project": "secret", "tag": "type:plan"}))
		if got := expectError(t, res); got != `project "secret" is hidden from MCP by config` {
			t.Errorf("%s of the hidden project: %q", name, got)
		}
	}
}

// A long body is cut at the last line end within the limit: the default
// chunk, or max_bytes.
func TestGet_TruncatedAtALine(t *testing.T) {
	s, _, _ := newTestServer(t)
	var b strings.Builder
	b.WriteString("---\ntitle: Long\n---\n# Long\n\n")
	for i := 0; b.Len() < getBodySoftCap+100; i++ {
		fmt.Fprintf(&b, "line %d of the long note, with some words\n", i)
	}
	body := b.String()
	createAll(t, s, map[string]string{"p/long.md": body})
	cut := func(limit int) string {
		c := body[:limit]
		return c[:strings.LastIndexByte(c, '\n')+1]
	}
	for _, tc := range []struct {
		args  map[string]any
		limit int
	}{
		{map[string]any{"path": "p/long.md"}, getTruncChunk},
		{map[string]any{"path": "p/long.md", "max_bytes": 1000}, 1000},
		{map[string]any{"path": "p/long.md", "max_bytes": 1001}, 1001},
	} {
		res, err := s.handleGet(context.Background(), call(tc.args))
		if err != nil || res.IsError {
			t.Fatalf("get %v: %v %+v", tc.args, err, res)
		}
		var got noteContent
		decodeResult(t, res, &got)
		if !got.Truncated || got.Content != cut(tc.limit) || got.Size != int64(len(body)) {
			t.Errorf("get %v: truncated %v, size %d, content of %d bytes, want %d", tc.args, got.Truncated, got.Size, len(got.Content), len(cut(tc.limit)))
		}
	}
}

// memory_batch_get names the row views of each row of a database, and of
// no other note of its folder.
func TestBatchGet_RowViewsHint(t *testing.T) {
	s, _, _ := newTestServer(t)
	createAll(t, s, map[string]string{
		"p/docs/bugs.md": "---\ntitle: Bugs\ntype: database\nsource: p/docs/bugs\nrows: {kind: bug}\nfields:\n  status: {type: select, options: [open, done]}\n" +
			"row_views:\n  - title: Plans\n    from: p/plans\n    where: [related contains this]\n---\n# Bugs\n",
		"p/docs/bugs/BUG-1.md": "---\ntitle: BUG-1\nkind: bug\nstatus: open\n---\n# BUG-1\n",
		"p/docs/bugs/BUG-2.md": "---\ntitle: BUG-2\nkind: bug\nstatus: done\n---\n# BUG-2\n",
		"p/docs/bugs/notes.md": "---\ntitle: Notes\n---\n# Not a row\n",
	})
	res, err := s.handleBatchGet(context.Background(), call(map[string]any{"paths": []any{"p/docs/bugs/BUG-1.md", "p/docs/bugs/notes.md", "p/docs/bugs/BUG-2.md"}}))
	if err != nil || res.IsError {
		t.Fatalf("batch_get: %v %+v", err, res)
	}
	var got struct {
		Results []batchGetEntry `json:"results"`
	}
	decodeResult(t, res, &got)
	const hint = "1 row view(s) of p/docs/bugs.md not shown (what links to this row, and other views its database declares): read it with memory_get and render_views:true to see them after the body"
	want := []string{hint, "", hint}
	for i, e := range got.Results {
		if e.Hint != want[i] {
			t.Errorf("%s: hint %q, want %q", e.Path, e.Hint, want[i])
		}
	}
}

// The bootstrap of a project names its own plans, skills and agents, not
// those of a project whose name differs only in case or extends it.
func TestBootstrap_OwnProjectOnly(t *testing.T) {
	s, _, _ := newTestServer(t)
	files := map[string]string{}
	for _, p := range []string{"p", "P", "p2", "p_"} {
		files[p+"/plan.md"] = "---\ntitle: " + p + " plan\ntags: [type:plan, status:in-progress]\n---\n# Plan\n"
		files[p+"/skill.md"] = "---\ntitle: " + p + " skill\ntags: [type:skill]\n---\n# Skill\n"
		files[p+"/agent.md"] = "---\ntitle: " + p + " agent\ntags: [type:agent]\n---\n# Agent\n"
	}
	createAll(t, s, files)
	for _, p := range []string{"p", "P", "p_"} {
		res, err := s.handleBootstrap(context.Background(), call(map[string]any{"project": p}))
		if err != nil || res.IsError {
			t.Fatalf("bootstrap %s: %v %+v", p, err, res)
		}
		var got struct {
			Plans  []noteRef `json:"active_plans"`
			Skills []noteRef `json:"available_skills"`
			Agents []noteRef `json:"available_agents"`
		}
		decodeResult(t, res, &got)
		for what, refs := range map[string][]noteRef{"plan": got.Plans, "skill": got.Skills, "agent": got.Agents} {
			if len(refs) != 1 || refs[0].Path != p+"/"+what+".md" {
				t.Errorf("bootstrap %s: %ss %+v", p, what, refs)
			}
		}
	}
}

// benchVault is a vault of ten projects of 500 notes each, plus in p0 a
// note to read, plans, skills and agents, and three databases, one of
// them with row views; one project is hidden from MCP.
func benchVault(b *testing.B) *Server {
	b.Helper()
	dir := b.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	const n = 5000
	for i := 0; i < n; i++ {
		write(fmt.Sprintf("p%d/n%06d.md", i%10, i), scaleNote(i, n))
	}
	for p := 0; p < 10; p++ {
		for i := 0; i < 20; i++ {
			write(fmt.Sprintf("p%d/plans/plan%d.md", p, i), fmt.Sprintf("---\ntitle: Plan %d\ntype: plan\nstatus: in-progress\ntags: [type:plan, status:in-progress]\n---\n# Plan %d\n", i, i))
		}
		for i := 0; i < 10; i++ {
			write(fmt.Sprintf("p%d/skills/skill%d.md", p, i), fmt.Sprintf("---\ntitle: Skill %d\ntags: [type:skill]\n---\n# Skill %d\n\n## Trigger phrase\n\n- \"skill %d\"\n", i, i, i))
			write(fmt.Sprintf("p%d/agents/agent%d.md", p, i), fmt.Sprintf("---\ntitle: Agent %d\ntags: [type:agent]\n---\n# Agent %d\n", i, i))
		}
	}
	for _, db := range []string{"bugs", "tasks", "people"} {
		views := ""
		if db == "bugs" {
			views = "row_views:\n  - title: Plans\n    from: p0/plans\n    where: [related contains this]\n"
		}
		write("p0/docs/"+db+".md", "---\ntitle: "+db+"\ntype: database\nsource: p0/docs/"+db+"\nfields:\n  status: {type: select, options: [open, done]}\n  owner: {type: text}\n"+views+"---\n# "+db+"\n")
		write("p0/docs/"+db+"/row1.md", "---\ntitle: Row\nstatus: open\n---\n# Row\n")
	}
	// A note with two views of each database, as a hot.md has them.
	var blocks strings.Builder
	for _, db := range []string{"bugs", "tasks", "people"} {
		fmt.Fprintf(&blocks, "## %s\n\n```view\nfrom: p0/docs/%s\ncolumns: [title, status, owner]\n```\n\n```view\nfrom: p0/docs/%s\nwhere: [status = open]\nas: count\n```\n\n", db, db, db)
	}
	write("p0/views.md", "---\ntitle: Views\n---\n# Views\n\n"+blocks.String())
	write("p0/read.md", "---\ntitle: A note to read\ntype: doc\nstatus: open\ncreated: 2026-11-01\nupdated: 2026-11-20\nowner: someone\nimportance: 3\nrelated: [\"[[p0/n000000]]\"]\ntags: [doc, status:open, topic:x]\n---\n# A note to read\n\n"+
		strings.Repeat("Some text with a [[p0/n000010]] link and more words.\n\n", 40))
	idx, err := index.Open(filepath.Join(b.TempDir(), "idx.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { idx.Close() })
	v := vault.New(dir)
	if err := v.ScanInto(idx); err != nil {
		b.Fatal(err)
	}
	s := New(v, idx, nil)
	ps, err := projects.Open(filepath.Join(b.TempDir(), "projects.json"))
	if err != nil {
		b.Fatal(err)
	}
	if err := ps.Set("p9", projects.Flags{HiddenFromMCP: true}); err != nil {
		b.Fatal(err)
	}
	s.SetProjects(ps)
	return s
}

func benchCall(b *testing.B, fn func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error), args map[string]any) {
	b.Helper()
	ctx := context.Background()
	req := call(args)
	b.ReportAllocs()
	for b.Loop() {
		if res, err := fn(ctx, req); err != nil || res.IsError {
			b.Fatalf("%v %+v", err, res)
		}
	}
}

func BenchmarkReadPath(b *testing.B) {
	s := benchVault(b)
	b.Run("Get", func(b *testing.B) { benchCall(b, s.handleGet, map[string]any{"path": "p0/read.md"}) })
	b.Run("GetRow", func(b *testing.B) { benchCall(b, s.handleGet, map[string]any{"path": "p0/docs/bugs/row1.md"}) })
	b.Run("GetViews", func(b *testing.B) {
		args := map[string]any{"path": "p0/views.md", "render_views": true}
		res, err := s.handleGet(context.Background(), call(args))
		if err != nil || res.IsError {
			b.Fatalf("%v %+v", err, res)
		}
		if text := res.Content[0].(mcplib.TextContent).Text; strings.Count(text, "gosidian:view-result") < 6 || strings.Contains(text, "⚠️") {
			b.Fatalf("the views did not compute:\n%s", text)
		}
		benchCall(b, s.handleGet, args)
	})
	b.Run("ListNotesVault", func(b *testing.B) { benchCall(b, s.handleListNotes, map[string]any{}) })
	b.Run("NotesByTagVault", func(b *testing.B) { benchCall(b, s.handleNotesByTag, map[string]any{"tag": "scale"}) })
	b.Run("Search", func(b *testing.B) { benchCall(b, s.handleSearch, map[string]any{"query": "nota", "limit": 50}) })
	b.Run("Bootstrap", func(b *testing.B) { benchCall(b, s.handleBootstrap, map[string]any{"project": "p0"}) })
}

// A project named with spaces around it is the project they enclose for
// the whole move: where the note goes, and the path the result, the audit
// and the change event give.
func TestMoveNote_ProjectTrimmed(t *testing.T) {
	s, _, dir := newTestServer(t)
	createAll(t, s, map[string]string{"a/x.md": "# X\n", "b/y.md": "# Y\n"})
	res, err := s.handleMoveNote(context.Background(), call(map[string]any{"path": "a/x.md", "project": " b "}))
	if err != nil || res.IsError {
		t.Fatalf("move: %v %+v", err, res)
	}
	var got struct {
		To string `json:"to"`
	}
	decodeResult(t, res, &got)
	if got.To != "b/x.md" {
		t.Errorf("to = %q, want b/x.md", got.To)
	}
	if _, err := os.Stat(filepath.Join(dir, "b", "x.md")); err != nil {
		t.Errorf("the note is not in b: %v", err)
	}
}

// A move keeps the note's folder (IMP-261): a plan moved landed at the
// project's root, and took a rename to go back in plans/. folder names
// another, inside the project only, whatever the token writes.
func TestMoveNote_Folder(t *testing.T) {
	s, _, dir := newTestServer(t)
	createAll(t, s, map[string]string{"a/plans/x.md": "# X\n", "b/y.md": "# Y\n"})
	move := func(args map[string]any) *mcplib.CallToolResult {
		t.Helper()
		res, err := s.handleMoveNote(context.Background(), call(args))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	from := "a/plans/x.md"
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"project": "b"}, "b/plans/x.md"},
		{map[string]any{"project": "b", "folder": "docs/done"}, "b/docs/done/x.md"},
		{map[string]any{"project": "a", "folder": "/"}, "a/x.md"},
		{map[string]any{"project": "b", "folder": ""}, "b/x.md"},
		{map[string]any{"project": "b", "folder": "plans"}, "b/plans/x.md"},
		{map[string]any{"project": ""}, "x.md"},
	} {
		c.args["path"] = from
		var got struct {
			To string `json:"to"`
		}
		decodeResult(t, move(c.args), &got)
		if got.To != c.want {
			t.Fatalf("%v: to = %q, want %q", c.args, got.To, c.want)
		}
		if _, err := os.Stat(filepath.Join(dir, c.want)); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		from = c.want
	}
	for want, args := range map[string]map[string]any{
		"there already":  {"path": "b/y.md", "project": "b"},
		"invalid folder": {"path": "b/y.md", "project": "b", "folder": "../a"},
		"name a project": {"path": "b/y.md", "project": "", "folder": "plans"},
	} {
		if msg := expectError(t, move(args)); !strings.Contains(msg, want) {
			t.Errorf("%v: %q, want %q", args, msg, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "b", "y.md")); err != nil {
		t.Errorf("a refused move took the note: %v", err)
	}
}

// A note at the vault's root is in no project, even for a flags file that
// names the empty project.
func TestInProjects_RootIsInNone(t *testing.T) {
	if inProjects([]string{""}, "README.md") || !inProjects([]string{"", "p"}, "p/a.md") || inProjects(nil, "p/a.md") {
		t.Error("inProjects")
	}
}
