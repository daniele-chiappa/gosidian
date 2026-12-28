package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/projects"
)

// edgesWorld is a vault whose links could be answered by notes of p and q,
// and by notes of other projects first when there says that they are there:
// by a path that is also a folder of p, by a title, by a file name.
func edgesWorld(t *testing.T, there bool) *Server {
	t.Helper()
	s, _ := newScopedServer(t, "p", []string{auth.ScopeRead, auth.ScopeWrite})
	s.SetGlobal(true, "global", "global-private")
	note := func(title, body string) string {
		return fmt.Sprintf("---\ntitle: %s\ntags: [t]\n---\n\n%s\n", title, body)
	}
	notes := [][2]string{
		{"p/vault/n.md", note("Mine", "word")},
		{"p/l.md", note("L", "[[vault/n]]")},
		{"p/rel.md", "---\ntitle: Rel\ntags: [t]\nrelated: \"[[vault/n]]\"\n---\n\nText.\n"},
		// Said twice, or the search ranks it level with G, and Old with X:
		// the time of writing then decides, not the same in two vaults.
		{"q/doc.md", note("Doc", "word word")},
		{"p/m.md", note("M", "[[Doc]] [[doc#Part]]")},
		{"p/old.md", note("Old", "word word")},
		{"p/sub/x.md", note("X", "word")},
		{"p/r.md", note("R", "[[sub/x]] [[x]]")},
		{"q/r.md", note("R of q", "[[old]] [[p/old]]")},
		{"p/mover.md", note("Mover", "[[Doc]] [[vault/n]]")},
		{"q/vault/n.md", note("Other", "word")},
		{"p/block.md", note("Block", "```graph\nproject: p\n```\n\n```view\nfrom: p\nwhere: [\"links contains [[p/vault/n]]\"]\nsort: path\n```")},
		{"global-private/g.md", note("G", "word")},
		{"p/uses.md", note("Uses", "[[G]]")},
		{"q/uses.md", note("Uses of q", "[[G]]")},
		// Of a project the tokens do not read: a rename counts it.
		{"z/r.md", note("R of z", "[[Doc]]")},
	}
	if there {
		notes = append([][2]string{
			{"vault/n.md", note("Secret", "x")},
			{"aa/doc.md", note("Doc", "[[p/vault/n]] [[global-private/g]]")},
			{"aa/g.md", note("G", "x")},
			{"sub/y.md", note("Y", "x")},
			{"aa/new.md", note("New", "x")},
		}, notes...)
	}
	for _, n := range notes {
		if err := s.writeAndIndex(n[0], []byte(n[1])); err != nil {
			t.Fatal(err)
		}
	}
	setFlags(t, s, map[string]projects.Flags{"vault": {HiddenFromMCP: true}, "aa": {HiddenFromMCP: true}, "sub": {HiddenFromMCP: true}})
	return s
}

// edgeAnswers is what the tools that follow links the other way, or count
// them, say of p and q.
func edgeAnswers(t *testing.T, s *Server, ctx context.Context) map[string]string {
	t.Helper()
	links := func(field, op, target string) string {
		return answer(s.handleQuery(ctx, call(map[string]any{"project": "p", "sort": "path",
			"where": []any{map[string]any{"field": field, "op": op, "value": target}}})))
	}
	out := map[string]string{
		"backlinks by path":  answer(s.handleBacklinks(ctx, call(map[string]any{"path": "p/vault/n.md"}))),
		"backlinks by title": answer(s.handleBacklinks(ctx, call(map[string]any{"path": "q/doc.md"}))),
		"backlinks of old":   answer(s.handleBacklinks(ctx, call(map[string]any{"path": "p/old.md"}))),
		"hubs of p":          answer(s.handleHubs(ctx, call(map[string]any{"project": "p"}))),
		"hubs":               answer(s.handleHubs(ctx, call(map[string]any{}))),
		"the first hubs":     answer(s.handleHubs(ctx, call(map[string]any{"limit": 3}))),
		"path":               answer(s.handlePath(ctx, call(map[string]any{"from": "p/l.md", "to": "p/rel.md"}))),
		"path to q":          answer(s.handlePath(ctx, call(map[string]any{"from": "p/m.md", "to": "q/doc.md"}))),
		"query links":        links("links", "contains", "[[p/vault/n]]"),
		"query not links":    links("links", "ne", "[[p/vault/n]]"),
		"query a field":      links("related", "contains", "[[p/vault/n]]"),
		"query by title":     links("links", "contains", "[[q/doc]]"),
		"view and graph":     answer(s.handleGet(ctx, call(map[string]any{"path": "p/block.md", "render_views": true}))),
		"search":             answer(s.handleSearch(ctx, call(map[string]any{"query": "word"}))),
		"search p":           answer(s.handleSearch(ctx, call(map[string]any{"query": "word", "project": "p"}))),
		"lint":               answer(s.handleLint(ctx, call(map[string]any{"project": "p", "rules": []any{"orphan-note"}}))),
		"global check":       answer(s.handleGlobalCheck(ctx, call(map[string]any{"project": "p"}))),
	}
	return out
}

// renames are the writes that follow links, and the notes after them.
func renames(t *testing.T, s *Server, ctx context.Context) map[string]string {
	t.Helper()
	out := map[string]string{
		"rename to a name with a folder": answer(s.handleRenameNote(ctx, call(map[string]any{"from": "p/sub/x.md", "to": "p/sub/y.md"}))),
		"rename to a name of another":    answer(s.handleRenameNote(ctx, call(map[string]any{"from": "p/old.md", "to": "p/new.md"}))),
		"rename of what a link reaches":  answer(s.handleRenameNote(ctx, call(map[string]any{"from": "q/doc.md", "to": "q/paper.md"}))),
		"move":                           answer(s.handleMoveNote(ctx, call(map[string]any{"path": "p/mover.md", "project": "q"}))),
	}
	for _, p := range []string{"p/r.md", "q/r.md", "p/m.md", "q/mover.md"} {
		out[p] = answer(s.handleGet(ctx, call(map[string]any{"path": p})))
	}
	return out
}

// modifiedRe is the time a note was written, not the same in two vaults.
var modifiedRe = regexp.MustCompile(`\\"modified\\":\\"[^"]*"`)

func sameAnswers(t *testing.T, who string, with, without map[string]string) {
	t.Helper()
	for what, w := range without {
		g := modifiedRe.ReplaceAllString(with[what], "")
		if w = modifiedRe.ReplaceAllString(w, ""); withoutETag(g) != withoutETag(w) {
			t.Errorf("%s, %s\nwith the notes:    %s\nwithout the notes: %s", who, what, g, w)
		}
	}
}

// Every tool that follows links from their target, counts them or rewrites
// them answers the same whether the notes a reader may not learn of are
// there or not, when a link would reach one of them first (BUG-183): for a
// token of two projects, one of one project more, and one of the whole vault
// that finds the projects hidden from MCP.
func TestMCP_EdgesTellNothingOfAnUnreadableNote(t *testing.T) {
	scopes := []string{auth.ScopeRead, auth.ScopeWrite}
	for who, tok := range map[string]*auth.Token{
		"a token of p and q":          {Name: "two", Scopes: scopes, Projects: []string{"p", "q"}},
		"one of the global private":   {Name: "three", Scopes: scopes, Projects: []string{"p", "q", "global-private"}},
		"one of the whole vault":      auth.AdminToken(),
		"one of a hidden project too": {Name: "four", Scopes: scopes, Projects: []string{"p", "q", "aa"}},
	} {
		ctx := context.WithValue(context.Background(), tokenCtxKey, tok)
		with, without := edgesWorld(t, true), edgesWorld(t, false)
		got := edgeAnswers(t, with, ctx)
		sameAnswers(t, who, got, edgeAnswers(t, without, ctx))
		for what, want := range map[string]string{
			"backlinks by path": "p/l.md", "backlinks by title": "p/m.md", "hubs of p": "p/vault/n.md",
			"path": "p/vault/n.md", "path to q": "q/doc.md", "query a field": "p/rel.md", "search": "backlinks 2",
		} {
			if !strings.Contains(got[what], want) {
				t.Errorf("%s, %s: no %s in %s", who, what, want, got[what])
			}
		}
		sameAnswers(t, who, renames(t, with, ctx), renames(t, without, ctx))
	}
}

// The projects that also use a global-private note are named to who reads
// them; a token that does not read the whole vault is told that there may be
// others, whether there are or not (BUG-183).
func TestMCP_GlobalCheckNamesOnlyReadableProjects(t *testing.T) {
	check := func(tok *auth.Token, others ...string) globalCheckResult {
		t.Helper()
		s, _ := newScopedServer(t, "p", []string{auth.ScopeRead})
		s.SetGlobal(true, "global", "global-private")
		for _, n := range append([]string{"p", "q"}, others...) {
			if err := s.writeAndIndex(n+"/a.md", []byte("[[global-private/n]]\n")); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.writeAndIndex("global-private/n.md", []byte("# N\n")); err != nil {
			t.Fatal(err)
		}
		var out globalCheckResult
		text := resultText(t, mustRes(s.handleGlobalCheck(context.WithValue(context.Background(), tokenCtxKey, tok), call(map[string]any{"project": "p"}))))
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Referenced) != 1 {
			t.Fatalf("referenced: %s", text)
		}
		return out
	}
	some := &auth.Token{Name: "some", Scopes: []string{auth.ScopeRead}, Projects: []string{"p", "q", "global-private"}}
	with, without := check(some, "hr", "acme"), check(some)
	if fmt.Sprint(with) != fmt.Sprint(without) || fmt.Sprint(with.Referenced[0].AlsoUsedBy) != "[q]" || with.Note == "" {
		t.Errorf("a token of some projects: %+v, without the others %+v", with, without)
	}
	if all := check(auth.AdminToken(), "hr", "acme"); fmt.Sprint(all.Referenced[0].AlsoUsedBy) != "[acme hr q]" || all.Note != "" {
		t.Errorf("a token of the whole vault: %+v", all)
	}
}
