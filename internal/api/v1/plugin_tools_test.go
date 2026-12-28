package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/plugins"
)

// watchPlugin is a plugin with an app of the bridge it is given (none
// when "") and tools: context answers the call's project and arguments,
// as_text the same as JSON text, plain a text that is no JSON, refuse an
// error of its own, big more than the cap; edit writes, engine_open is
// gosidian's own.
func watchPlugin(t *testing.T, name string, bridge string) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer(name, "1.0.0", server.WithToolCapabilities(false))
	obj := map[string]any{"type": "object"}
	man := map[string]any{
		"name": name, "version": "1.0", "gosidian": 1,
		"tools": []any{
			map[string]any{"name": "context", "access": "read", "input_schema": obj},
			map[string]any{"name": "as_text", "access": "read", "input_schema": obj},
			map[string]any{"name": "plain", "access": "read", "input_schema": obj},
			map[string]any{"name": "refuse", "access": "read", "input_schema": obj},
			map[string]any{"name": "big", "access": "read", "input_schema": obj},
			map[string]any{"name": "edit", "access": "write", "input_schema": obj},
			map[string]any{"name": "engine_open", "access": "read", "internal": true, "input_schema": obj},
		},
		"permissions": map[string]any{"files": false, "network": []string{}},
	}
	switch bridge {
	case ToolsBridge:
		man["apps"] = []any{map[string]any{"name": "watch", "title": "Orologio", "url": "https://watch.example.com/app/",
			"note_type": "watch", "bridge": ToolsBridge}}
	case plugins.BlockBridge:
		man["apps"] = []any{map[string]any{"name": "gesto", "title": "Gesto", "url": "https://gesto.example.com/app/",
			"note_type": "gesto", "bridge": plugins.BlockBridge, "block": "gesto", "inline": true}}
	}
	s.AddTool(mcp.NewTool(plugins.ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(man)
		return mcp.NewToolResultText(string(b)), nil
	})
	echo := func(req mcp.CallToolRequest) []byte {
		b, _ := json.Marshal(map[string]any{"project": req.Params.Meta.AdditionalFields[plugins.MetaProject],
			"caller": req.Params.Meta.AdditionalFields[plugins.MetaCaller], "access": req.Params.Meta.AdditionalFields[plugins.MetaAccess],
			"args": req.GetArguments()})
		return b
	}
	s.AddTool(mcp.NewTool("context"), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b := echo(req)
		return mcp.NewToolResultStructured(json.RawMessage(b), string(b)), nil
	})
	s.AddTool(mcp.NewTool("as_text"), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText(string(echo(req))), nil
	})
	s.AddTool(mcp.NewTool("plain"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText("no JSON here"), nil
	})
	s.AddTool(mcp.NewTool("refuse"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultError("the library is empty: no sync has run yet"), nil
	})
	s.AddTool(mcp.NewTool("big"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{"text": strings.Repeat("x", 2048)})
		return mcp.NewToolResultStructured(json.RawMessage(b), string(b)), nil
	})
	for _, n := range []string{"edit", "engine_open"} {
		s.AddTool(mcp.NewTool(n), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			t.Errorf("%s was called", n)
			return mcp.NewToolResultText("{}"), nil
		})
	}
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

func TestPluginToolCall(t *testing.T) {
	f := graphFixture(t)
	watch := watchPlugin(t, "watch", ToolsBridge)
	vec := watchPlugin(t, "vec", "")
	gesto := watchPlugin(t, "gesto", plugins.BlockBridge)
	reg, err := plugins.New([]plugins.Config{{Name: "watch", URL: watch.URL + "/mcp"}, {Name: "vec", URL: vec.URL + "/mcp"},
		{Name: "gesto", URL: gesto.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	for _, name := range []string{"watch", "vec", "gesto"} {
		st, _ := reg.State(name)
		if _, err := reg.Accept(ctx, name, st.SHA, "test"); err != nil {
			t.Fatalf("accept %s: %v", name, err)
		}
	}
	f.router.deps.Plugins = reg
	f.router.web.PluginMaxResult = 1024
	call := func(path, body string) *recorder {
		return f.doAuthRecorder(http.MethodPost, path, body, map[string]string{"Content-Type": "application/json"})
	}
	ctxBody := `{"project":"rc","arguments":{"days":7}}`

	// Not exposed in rc yet.
	if w := call("/api/v1/plugins/watch/tools/context", ctxBody); w.code != http.StatusNotFound || !strings.Contains(w.body, "not exposed") {
		t.Fatalf("before expose: %d %s", w.code, w.body)
	}
	for _, name := range []string{"watch", "vec", "gesto"} {
		if _, err := reg.Expose(name, "rc", "test"); err != nil {
			t.Fatal(err)
		}
	}

	// The project and the caller come from gosidian, the arguments from
	// the page; the access is read.
	w := call("/api/v1/plugins/watch/tools/context", ctxBody)
	if w.code != http.StatusOK {
		t.Fatalf("context: %d %s", w.code, w.body)
	}
	var got struct {
		Result struct {
			Project, Caller, Access string
			Args                    map[string]any
		}
	}
	if err := json.Unmarshal([]byte(w.body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Result.Project != "rc" || !strings.HasPrefix(got.Result.Caller, "web") || got.Result.Access != "read" || got.Result.Args["days"] != float64(7) {
		t.Errorf("context: %+v", got.Result)
	}
	if last, _ := f.auditLog.TailFiltered(audit.TailOpts{Limit: 1}); len(last) != 1 || last[0].Action != audit.ActionPluginCall || last[0].Source != audit.SourceHTTP ||
		last[0].Actor != "web:owner" || last[0].UserID != f.owner.ID || last[0].Path != "rc" || last[0].To != "watch_context" {
		t.Errorf("audit: %+v", last)
	}
	// A text result that is JSON is read as such, one that is not comes as
	// text; no arguments are an empty object.
	if w := call("/api/v1/plugins/watch/tools/as_text", `{"project":"rc"}`); w.code != http.StatusOK || !strings.Contains(w.body, `"args":{}`) || !strings.Contains(w.body, `"project":"rc"`) {
		t.Errorf("as_text: %d %s", w.code, w.body)
	}
	if w := call("/api/v1/plugins/watch/tools/plain", `{"project":"rc"}`); w.code != http.StatusOK || w.body != `{"result":{"text":"no JSON here"}}` {
		t.Errorf("plain: %d %s", w.code, w.body)
	}
	// An app that edits a block of its notes reads its plugin's tools the
	// same way (IMP-260).
	if w := call("/api/v1/plugins/gesto/tools/context", ctxBody); w.code != http.StatusOK || !strings.Contains(w.body, `"access":"read"`) {
		t.Errorf("block/1 app: %d %s", w.code, w.body)
	}

	for path, want := range map[string]struct {
		body string
		code int
		msg  string
	}{
		// The plugin's own error is the reader's, not a server down.
		"/api/v1/plugins/watch/tools/refuse": {ctxBody, http.StatusUnprocessableEntity, "no sync has run yet"},
		"/api/v1/plugins/watch/tools/big":    {ctxBody, http.StatusBadGateway, "max_plugin_result"},
		// A page reads: no tool that writes, none of gosidian's own, none
		// the manifest lacks.
		"/api/v1/plugins/watch/tools/edit":        {ctxBody, http.StatusNotFound, "no read tool edit"},
		"/api/v1/plugins/watch/tools/engine_open": {ctxBody, http.StatusNotFound, "no read tool"},
		"/api/v1/plugins/watch/tools/nothing":     {ctxBody, http.StatusNotFound, "no read tool"},
		// Only the plugins of an app of the bridge tools/1.
		"/api/v1/plugins/vec/tools/context":  {ctxBody, http.StatusNotFound, "offers no app of the bridge tools/1 or block/1"},
		"/api/v1/plugins/none/tools/context": {ctxBody, http.StatusNotFound, "offers no app"},
		// A project it is not exposed in, none, a body that is no JSON.
		"/api/v1/plugins/watch/tools/context?": {`{"project":"dockers"}`, http.StatusNotFound, "not exposed"},
		"/api/v1/plugins/watch/tools/context":  {`{"arguments":{}}`, http.StatusBadRequest, "project"},
		"/api/v1/plugins/watch/tools/as_text":  {`[1]`, http.StatusBadRequest, "at most 64 KiB"},
		"/api/v1/plugins/Watch/tools/context":  {ctxBody, http.StatusNotFound, "not found"},
		"/api/v1/plugins/watch/context":        {ctxBody, http.StatusNotFound, "not found"},
	} {
		if w := call(path, want.body); w.code != want.code || !strings.Contains(w.body, want.msg) {
			t.Errorf("%s %s: %d %s, want %d %q", path, want.body, w.code, w.body, want.code, want.msg)
		}
	}
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/plugins/watch/tools/context", "", nil); w.code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", w.code)
	}
	// The apps' list is still its own route (here without pipelines).
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/plugins/apps", "", nil); !strings.Contains(w.body, "pipelines are off") {
		t.Errorf("apps: %d %s", w.code, w.body)
	}
}
