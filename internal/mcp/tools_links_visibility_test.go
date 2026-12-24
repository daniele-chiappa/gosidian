package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/webauth"
)

// linksWorld is a vault with notes of p and q whose links, relations, roles
// and names point into hr, and with the notes of hr when there says so.
func linksWorld(t *testing.T, there bool) (*Server, context.Context) {
	t.Helper()
	s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead, auth.ScopeWrite})
	tok := *ctx.Value(tokenCtxKey).(*auth.Token)
	tok.Project, tok.Projects = "", []string{"p", "q"}
	ctx = context.WithValue(ctx, tokenCtxKey, &tok)
	notes := [][2]string{
		{"q/both.md", "---\ntitle: Both\ntags: [q]\n---\n\n# Both\n\n## Part\n\nThe part of q.\n"},
		{"p/b.md", "---\ntitle: B\ntags: [p]\n---\n\n[[hr/there]]\n"},
		{"p/d.md", "---\ntitle: D\ntags: [p]\n---\n\n[[p/b]]\n"},
		{"p/c.md", "---\ntitle: C\ntags: [p]\n---\n\n[[p/d]]\n"},
		{"p/a.md", "---\ntitle: A\ntags: [p]\nrelated: \"[[hr/there]]\"\n---\n\n[[p/c]] [[hr/there]] [[hr/gone]] [[Salaries]] [[both#Nope]] [[both]]\n"},
		{"p/embed.md", "---\ntitle: Embed\ntags: [p]\n---\n\n![[both#Part]]\n"},
		{"p/mover.md", "---\ntitle: Mover\ntags: [p]\n---\n\n[[both]]\n"},
		{"p/lonely.md", "---\ntitle: Lonely\ntags: [p]\n---\n\nNo links.\n"},
		{"p/team.md", "---\ntitle: Team\ntype: team\ntags: [p]\n---\n\n```team\nroles:\n  one: {agent: hr/there, run: claude.run}\n  two: {agent: hr/gone, run: claude.run}\n```\n"},
		{"p/rows.md", "---\ntitle: Rows\ntype: database\ntags: [p]\nsource: p/rows\nfields:\n  title: {type: text}\nrow_views:\n  - title: V\n    from: p/rows\n    where: [\"related contains [[hr/there]]\"]\nautomations:\n  - {name: freeze, every: \"monday 09:00\", snapshot: hr/there}\n---\n\n# Rows\n"},
	}
	if there {
		notes = append([][2]string{
			{"hr/there.md", "---\ntitle: Salaries\ntags: [hr]\n---\n\n[[p/lonely]]\n"},
			{"hr/both.md", "---\ntitle: Both\ntags: [hr]\n---\n\n# Both\n"},
		}, notes...)
	}
	for _, n := range notes {
		if err := s.writeAndIndex(n[0], []byte(n[1])); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx
}

// answer is the text of a tool's result, an error's too.
func answer(res *mcplib.CallToolResult, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	b, _ := json.Marshal(res.Content)
	return string(b)
}

// linkAnswers is what the tools that follow links say of p.
func linkAnswers(t *testing.T, s *Server, ctx context.Context) map[string]string {
	t.Helper()
	out := map[string]string{
		"outlinks":  answer(s.handleOutlinks(ctx, call(map[string]any{"path": "p/a.md"}))),
		"path":      answer(s.handlePath(ctx, call(map[string]any{"from": "p/a.md", "to": "p/b.md"}))),
		"backlinks": answer(s.handleBacklinks(ctx, call(map[string]any{"path": "p/lonely.md"}))),
		"embed":     answer(s.handleGet(ctx, call(map[string]any{"path": "p/embed.md", "render_views": true}))),
		"query": answer(s.handleQuery(ctx, call(map[string]any{
			"project": "p", "where": []any{map[string]any{"field": "nope", "op": "contains", "value": "[[both]]"}}}))),
	}
	for _, rule := range []string{"broken-wikilink", "broken-anchor", "team-invalid", "orphan-note", "database-field-invalid"} {
		out["lint "+rule] = answer(s.handleLint(ctx, call(map[string]any{"project": "p", "rules": []any{rule}})))
	}
	var boot struct {
		Maintenance json.RawMessage `json:"maintenance"`
	}
	if err := json.Unmarshal([]byte(resultText(t, mustRes(s.handleBootstrap(ctx, call(map[string]any{"project": "p"}))))), &boot); err != nil {
		t.Fatal(err)
	}
	out["bootstrap"] = string(boot.Maintenance)
	return out
}

// etags are not the same in two vaults: the files have other times.
func withoutETag(s string) string {
	head, rest, ok := strings.Cut(s, "etag")
	if !ok {
		return s
	}
	if _, after, ok := strings.Cut(rest, ","); ok {
		return head + after
	}
	return head
}

// Every tool that follows a link answers a token the same whether the notes
// of a project it cannot read are there or not (BUG-179).
func TestMCP_LinksTellNothingOfAnUnreadableNote(t *testing.T) {
	with, ctx := linksWorld(t, true)
	without, ctx2 := linksWorld(t, false)
	got, want := linkAnswers(t, with, ctx), linkAnswers(t, without, ctx2)
	for tool, w := range want {
		if g := got[tool]; withoutETag(g) != withoutETag(w) {
			t.Errorf("%s\nwith the note:    %s\nwithout the note: %s", tool, g, w)
		}
	}
	if !strings.Contains(got["path"], "p/c.md") {
		t.Errorf("the path through the readable notes is not found: %s", got["path"])
	}

	// A note that changes project keeps its links as they are written.
	for _, w := range []struct {
		s   *Server
		ctx context.Context
	}{{with, ctx}, {without, ctx2}} {
		resultText(t, mustRes(w.s.handleMoveNote(w.ctx, call(map[string]any{"path": "p/mover.md", "project": "q"}))))
		if text := resultText(t, mustRes(w.s.handleGet(w.ctx, call(map[string]any{"path": "q/mover.md"})))); !strings.Contains(text, "[[both]]") {
			t.Errorf("the note moved: %s", text)
		}
	}
}

// To every token, one of the whole vault too, a note of a project hidden from
// MCP is as one that is not there.
func TestMCP_LinksTellNothingOfAHiddenProject(t *testing.T) {
	hide := map[string]projects.Flags{"hr": {HiddenFromMCP: true}}
	with, ctx := linksWorld(t, true)
	without, _ := linksWorld(t, false)
	setFlags(t, with, hide)
	setFlags(t, without, hide)
	reader := *ctx.Value(tokenCtxKey).(*auth.Token)
	reader.Projects = []string{"p", "q", "hr"}
	for who, tok := range map[string]*auth.Token{"the whole vault's": auth.AdminToken(), "one of hr too": &reader} {
		ctx := context.WithValue(context.Background(), tokenCtxKey, tok)
		got, want := linkAnswers(t, with, ctx), linkAnswers(t, without, ctx)
		for tool, w := range want {
			if g := got[tool]; withoutETag(g) != withoutETag(w) {
				t.Errorf("%s, %s\nwith the note:    %s\nwithout the note: %s", who, tool, g, w)
			}
		}
	}
}

// For a token of the whole vault the links reach every note.
func TestMCP_LinksOfTheWholeVaultToken(t *testing.T) {
	s, _ := linksWorld(t, true)
	got := linkAnswers(t, s, context.WithValue(context.Background(), tokenCtxKey, auth.AdminToken()))
	for tool, want := range map[string]string{
		"outlinks": "hr/there.md", "lint broken-wikilink": "hr/gone", "lint team-invalid": "hr/gone", "bootstrap": `"broken_links":1`,
	} {
		if !strings.Contains(got[tool], want) {
			t.Errorf("%s: no %s in %s", tool, want, got[tool])
		}
	}
	if db := got["lint database-field-invalid"]; strings.Contains(db, "names no note") {
		t.Errorf("a row view's link that resolves is reported: %s", db)
	}
	for _, tool := range []string{"lint broken-wikilink", "lint team-invalid", "lint orphan-note"} {
		if strings.Contains(got[tool], "hr/there") || strings.Contains(got[tool], "p/lonely.md") {
			t.Errorf("%s reports a link that resolves: %s", tool, got[tool])
		}
	}
}

func setFlags(t *testing.T, s *Server, flags map[string]projects.Flags) {
	t.Helper()
	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	for p, f := range flags {
		if err := store.Set(p, f); err != nil {
			t.Fatal(err)
		}
	}
	s.SetProjects(store)
}

// A link to a note of a public project, or of the global project every
// token is given the skills and the agents of, goes on resolving for a
// token of another project; not one of a public project hidden from MCP,
// nor for an account held to its own grants.
func TestMCP_LinksToPublicProjects(t *testing.T) {
	s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead})
	s.SetGlobal(true, "global", "global-private")
	setFlags(t, s, map[string]projects.Flags{
		"open":  {Visibility: projects.VisibilityPublic},
		"inner": {Visibility: projects.VisibilityInternal},
		"shy":   {Visibility: projects.VisibilityPublic, HiddenFromMCP: true},
	})
	for _, p := range []string{"open", "inner", "shy", "global", "global-private"} {
		if err := s.writeAndIndex(p+"/n.md", []byte("---\ntitle: N\ntype: agent\ntags: ["+p+"]\n---\n\nText.\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.writeAndIndex("p/a.md", []byte("---\ntitle: A\ntags: [p]\n---\n\n[[open/n]] [[inner/n]] [[shy/n]] [[global/n]] [[global-private/n]]\n\n"+
		"```team\nroles:\n  a: {agent: open/n, run: claude.run}\n  b: {agent: inner/n, run: claude.run}\n  c: {agent: global/n, run: claude.run}\n```\n")); err != nil {
		t.Fatal(err)
	}
	check := func(who string, ctx context.Context, reached ...string) {
		t.Helper()
		var out struct {
			Outlinks []outlinkEntry `json:"outlinks"`
		}
		if err := json.Unmarshal([]byte(resultText(t, mustRes(s.handleOutlinks(ctx, call(map[string]any{"path": "p/a.md"}))))), &out); err != nil {
			t.Fatal(err)
		}
		lint := resultText(t, mustRes(s.handleLint(ctx, call(map[string]any{"project": "p", "rules": []any{"broken-wikilink", "team-invalid"}}))))
		for _, o := range out.Outlinks {
			want := ""
			for _, p := range reached {
				if o.Target == p+"/n" {
					want = p + "/n.md"
				}
			}
			if o.ResolvedPath != want {
				t.Errorf("%s: [[%s]] reaches %q, want %q", who, o.Target, o.ResolvedPath, want)
			}
			if got := strings.Contains(lint, `\"`+o.Target+`\"`); got != (want == "") {
				t.Errorf("%s: the lint reports [[%s]]: %v", who, o.Target, got)
			}
		}
		for _, p := range []string{"open", "inner", "global"} {
			want := true
			for _, r := range reached {
				want = want && r != p
			}
			if got := strings.Contains(lint, "agent "+p+"/n.md is no note"); got != want {
				t.Errorf("%s: the lint reports the agent %s/n: %v, want %v", who, p, got, want)
			}
		}
	}
	check("a token of p", ctx, "open", "global")

	s.SetPrincipalResolver(func(string) (authz.Principal, bool) {
		return authz.Principal{UserID: "u", Role: webauth.RoleMember, Restricted: true}, true
	})
	tok := *ctx.Value(tokenCtxKey).(*auth.Token)
	tok.OwnerUserID = "u"
	check("a restricted account's", context.WithValue(context.Background(), tokenCtxKey, &tok), "global")
}

// memory_global_check names the global-private notes to a token that reads
// them; to another it says it cannot look, whether there are any or not.
func TestMCP_GlobalCheckOfAnUnreadableProject(t *testing.T) {
	check := func(there bool) string {
		s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead})
		s.SetGlobal(true, "global", "global-private")
		if there {
			if err := s.writeAndIndex("global-private/n.md", []byte("# N\n")); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.writeAndIndex("p/a.md", []byte("[[global-private/n]]\n")); err != nil {
			t.Fatal(err)
		}
		return resultText(t, mustRes(s.handleGlobalCheck(ctx, call(map[string]any{"project": "p"}))))
	}
	with, without := check(true), check(false)
	if with != without || !strings.Contains(with, "cannot read global-private") {
		t.Errorf("with the note:    %s\nwithout the note: %s", with, without)
	}
}
