package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/plugins"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/webauth"
)

// mapPlugin is a plugin with a graph, chunks: three nodes, two edges, one
// edge to a node it does not have, a link to a note and one to a file
// that is no note; it counts its calls and answers with the project of
// the call's _meta as a node's group. Without a collection it refuses the
// call, as an archive does.
func mapPlugin(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer("vec", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(plugins.ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "vec", "version": "1.0", "gosidian": 1,
			"graphs": []any{map[string]any{"name": "chunks", "description": "The chunks and their neighbours",
				"input_schema": map[string]any{"type": "object", "properties": map[string]any{"collection": map[string]any{"type": "string"}}}}},
			"permissions": map[string]any{"files": false, "network": []string{}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool(plugins.GraphTool), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		project, _ := req.Params.Meta.AdditionalFields[plugins.MetaProject].(string)
		with, _ := req.GetArguments()["with"].(map[string]any)
		if c, _ := with["collection"].(string); c == "" {
			return mcp.NewToolResultError(`collection "": lower-case letters, digits and _`), nil
		}
		b, _ := json.Marshal(map[string]any{
			"nodes": []any{
				map[string]any{"id": "a", "label": "A", "group": project, "link": "rc/a.md", "text": "first"},
				map[string]any{"id": "b", "group": with["collection"], "link": "rc/a.pdf"},
				map[string]any{"id": "c", "x": 1.5, "y": -2, "link": "dockers/x.md", "text": "x" + strings.Repeat("è", 1500)},
			},
			"edges": []any{
				map[string]any{"source": "a", "target": "b", "weight": 0.9},
				map[string]any{"source": "b", "target": "a", "weight": 0.9},
				map[string]any{"source": "b", "target": "c", "weight": 0.4},
				map[string]any{"source": "c", "target": "z", "weight": 0.1},
			},
		})
		return mcp.NewToolResultStructured(json.RawMessage(b), string(b)), nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

func TestGraph_PluginSource(t *testing.T) {
	f := graphFixture(t)
	var calls atomic.Int32
	ts := mapPlugin(t, &calls)
	reg, err := plugins.New([]plugins.Config{{Name: "vec", URL: ts.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("vec")
	if _, err := reg.Accept(ctx, "vec", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	f.router.deps.Plugins = reg
	get := func(q string) *recorder {
		return f.doAuthRecorder(http.MethodGet, "/api/v1/graph"+q, "", nil)
	}
	with := url.QueryEscape(`{"collection":"procedure"}`)

	// Not exposed in rc yet: neither listed nor served.
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/graph/sources?project=rc", "", nil); w.code != http.StatusOK || strings.Contains(w.body, "vec/chunks") {
		t.Fatalf("sources before expose: %d %s", w.code, w.body)
	}
	if w := get("?source=vec/chunks&project=rc&with=" + with); w.code != http.StatusNotFound || !strings.Contains(w.body, "not exposed") {
		t.Fatalf("before expose: %d %s", w.code, w.body)
	}
	if _, err := reg.Expose("vec", "rc", "test"); err != nil {
		t.Fatal(err)
	}
	w := f.doAuthRecorder(http.MethodGet, "/api/v1/graph/sources?project=rc", "", nil)
	if w.code != http.StatusOK || !strings.Contains(w.body, `"source":"links"`) || !strings.Contains(w.body, `"source":"vec/chunks"`) || !strings.Contains(w.body, `"collection"`) {
		t.Fatalf("sources: %d %s", w.code, w.body)
	}

	w = get("?source=vec/chunks&project=rc&with=" + with)
	if w.code != http.StatusOK {
		t.Fatalf("graph: %d %s", w.code, w.body)
	}
	var resp pluginGraphResponse
	if err := json.Unmarshal([]byte(w.body), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Stats.NodeCount != 3 || resp.Stats.EdgeCount != 2 || resp.Source != "vec/chunks" || resp.Cached {
		t.Fatalf("graph: %+v", resp)
	}
	byID := map[string]pluginGraphNode{}
	for _, n := range resp.Nodes {
		byID[n.ID] = n
	}
	// The project comes from gosidian, the arguments from the view; a
	// link to no note is dropped; edges twice or to nowhere are dropped.
	if a := byID["a"]; a.Group != "rc" || a.Link != "rc/a.md" || a.Degree != 1 || a.Text != "first" {
		t.Errorf("a: %+v", a)
	}
	if b := byID["b"]; b.Group != "procedure" || b.Link != "" || b.Label != "b" || b.Degree != 2 {
		t.Errorf("b: %+v", b)
	}
	if c := byID["c"]; c.X == nil || *c.X != 1.5 || c.Z != nil {
		t.Errorf("c: %+v", c)
	}
	if resp.Edges[0].Weight != 0.9 || resp.Edges[0].Count != 1 {
		t.Errorf("edges: %+v", resp.Edges)
	}
	if last, _ := f.auditLog.TailFiltered(audit.TailOpts{Limit: 1}); len(last) != 1 || last[0].Action != audit.ActionPluginCall || last[0].Source != audit.SourceHTTP ||
		last[0].Actor != "web:owner" || last[0].UserID != f.owner.ID || last[0].Path != "rc" || last[0].To != "vec/chunks" {
		t.Errorf("audit: %+v", last)
	}

	// Kept a while; refresh asks the plugin again.
	if w := get("?source=vec/chunks&project=rc&with=" + with); !strings.Contains(w.body, `"cached":true`) || calls.Load() != 1 {
		t.Errorf("cache: %d calls, %s", calls.Load(), w.body)
	}
	if get("?source=vec/chunks&project=rc&refresh=1&with=" + with); calls.Load() != 2 {
		t.Errorf("refresh: %d calls", calls.Load())
	}
	for q, code := range map[string]int{
		"?source=vec/chunks":                         http.StatusBadRequest,
		"?source=vec/chunks&project=rc&with=%5B1%5D": http.StatusBadRequest,
		"?source=Vec&project=rc":                     http.StatusBadRequest,
		"?source=vec/maps&project=rc":                http.StatusBadGateway,
		// A graph the plugin refuses is the reader's to fix, not a server
		// that is down (BUG-128).
		"?source=vec/chunks&project=rc":                   http.StatusUnprocessableEntity,
		"?source=vec/chunks&project=dockers&with=" + with: http.StatusNotFound,
	} {
		if w := get(q); w.code != code {
			t.Errorf("%s: %d, want %d (%s)", q, w.code, code, w.body)
		}
	}
	// The links stay the default.
	if w := get("?source=links"); w.code != http.StatusOK || !strings.Contains(w.body, `"node_count":5`) {
		t.Errorf("links: %d %s", w.code, w.body)
	}
}

// A graph kept a while is each reader's: its links are those of whoever
// asks, not of whoever asked first.
func TestGraph_PluginLinksOfEachReader(t *testing.T) {
	for _, ownerFirst := range []bool{true, false} {
		f := graphFixture(t)
		f.setVisibility(t, "rc", projects.VisibilityPublic)
		f.setVisibility(t, "dockers", projects.VisibilityPrivate)
		u, err := f.webauth.AddUser("ann", "ann-pass-1234", webauth.RoleMember)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.webauth.SetRestricted(u.ID, false); err != nil {
			t.Fatal(err)
		}
		ann, _, err := f.spaTokens.Create(u.ID, "test")
		if err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		ts := mapPlugin(t, &calls)
		reg, err := plugins.New([]plugins.Config{{Name: "vec", URL: ts.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		reg.Check(ctx)
		st, _ := reg.State("vec")
		if _, err := reg.Accept(ctx, "vec", st.SHA, "test"); err != nil {
			t.Fatal(err)
		}
		if _, err := reg.Expose("vec", "rc", "test"); err != nil {
			t.Fatal(err)
		}
		f.router.deps.Plugins = reg
		link := func(bearer string) string {
			t.Helper()
			w := f.req(t, http.MethodGet, "/api/v1/graph?source=vec/chunks&project=rc&with="+url.QueryEscape(`{"collection":"x"}`), "", bearer)
			var resp pluginGraphResponse
			if err := json.Unmarshal([]byte(w.body), &resp); err != nil || len(resp.Nodes) != 3 {
				t.Fatalf("graph: %d %s", w.code, w.body)
			}
			if resp.Nodes[0].Link != "rc/a.md" {
				t.Errorf("the link to a note both read: %+v", resp.Nodes[0])
			}
			if strings.ContainsRune(resp.Nodes[2].Text, utf8.RuneError) {
				t.Error("the text is cut in the middle of a character")
			}
			return resp.Nodes[2].Link
		}
		bearers := []string{f.bearer, ann}
		if !ownerFirst {
			bearers = []string{ann, f.bearer}
		}
		for _, b := range bearers {
			want := ""
			if b == f.bearer {
				want = "dockers/x.md"
			}
			if got := link(b); got != want {
				t.Errorf("owner first %v: link %q, want %q", ownerFirst, got, want)
			}
		}
		if calls.Load() != 1 {
			t.Errorf("the plugin was asked %d times", calls.Load())
		}
	}
}
