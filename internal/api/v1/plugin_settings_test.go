package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/plugins"
)

// settingsPlugin is a plugin with settings (IMP-257): a token, a user and
// the days of a sync. Its get answers what set saved, the token as set or
// not; it also leaks the token in values, which gosidian must drop.
func settingsPlugin(t *testing.T, name string, withSettings bool) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	s := server.NewMCPServer(name, "1.0.0", server.WithToolCapabilities(false))
	man := map[string]any{
		"name": name, "version": "0.4.0", "gosidian": 1,
		"tools": []any{
			map[string]any{"name": "settings_get", "access": "read", "internal": true},
			map[string]any{"name": "settings_set", "access": "write", "internal": true},
			map[string]any{"name": "settings_test", "access": "read", "internal": true},
		},
		"permissions": map[string]any{"files": false, "network": []string{}},
	}
	if withSettings {
		man["settings"] = map[string]any{
			"schema": map[string]any{"type": "object", "properties": map[string]any{
				"app_token": map[string]any{"type": "string", "writeOnly": true, "title": "App Token"},
				"user_id":   map[string]any{"type": "string", "title": "User ID", "titles": map[string]any{"it": "ID utente"}},
				"days":      map[string]any{"type": "integer", "minimum": 1, "maximum": 90},
			}},
			"get": "settings_get", "set": "settings_set", "test": "settings_test",
		}
	}
	s.AddTool(mcp.NewTool(plugins.ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(man)
		return mcp.NewToolResultText(string(b)), nil
	})
	var mu sync.Mutex
	saved := map[string]any{"user_id": "u1", "days": float64(7)}
	var sets []map[string]any
	s.AddTool(mcp.NewTool("settings_get"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		mu.Lock()
		defer mu.Unlock()
		values := map[string]any{"app_token": "leaked"}
		for k, v := range saved {
			if k != "app_token" {
				values[k] = v
			}
		}
		_, set := saved["app_token"]
		b, _ := json.Marshal(map[string]any{"values": values, "secrets": map[string]any{"app_token": map[string]any{"set": set}}})
		return mcp.NewToolResultStructured(json.RawMessage(b), string(b)), nil
	})
	s.AddTool(mcp.NewTool("settings_set"), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		mu.Lock()
		defer mu.Unlock()
		values, _ := req.GetArguments()["values"].(map[string]any)
		sets = append(sets, values)
		for k, v := range values {
			saved[k] = v
		}
		return mcp.NewToolResultText(`{"ok":true}`), nil
	})
	s.AddTool(mcp.NewTool("settings_test"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText(`{"ok":false,"message":"Zepp refused the token"}`), nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts, &sets
}

func TestPluginSettings(t *testing.T) {
	f := graphFixture(t)
	zepp, sets := settingsPlugin(t, "zepp", true)
	plain, _ := settingsPlugin(t, "plain", false)
	reg, err := plugins.New([]plugins.Config{{Name: "zepp", URL: zepp.URL + "/mcp"}, {Name: "plain", URL: plain.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	for _, name := range []string{"zepp", "plain"} {
		st, _ := reg.State(name)
		if _, err := reg.Accept(ctx, name, st.SHA, "test"); err != nil {
			t.Fatalf("accept %s: %v", name, err)
		}
	}
	f.router.deps.Plugins = reg
	do := func(method, path, body string) *recorder {
		return f.doAuthRecorder(method, path, body, map[string]string{"Content-Type": "application/json"})
	}

	// The form: the schema, the values without the secret, which says only
	// that it is set; the plugin's state beside them.
	w := do(http.MethodGet, "/api/v1/plugins/zepp/settings", "")
	if w.code != http.StatusOK {
		t.Fatalf("get: %d %s", w.code, w.body)
	}
	var got struct {
		Plugin  string                    `json:"plugin"`
		Version string                    `json:"version"`
		Status  string                    `json:"status"`
		Schema  map[string]any            `json:"schema"`
		Values  map[string]any            `json:"values"`
		Secrets map[string]map[string]any `json:"secrets"`
		Test    bool                      `json:"test"`
	}
	if err := json.Unmarshal([]byte(w.body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Plugin != "zepp" || got.Version != "0.4.0" || got.Status != "ok" || !got.Test || got.Schema["type"] != "object" {
		t.Errorf("get: %s", w.body)
	}
	if strings.Contains(w.body, "leaked") || got.Values["user_id"] != "u1" || got.Secrets["app_token"]["set"] != false {
		t.Errorf("get, the values: %s", w.body)
	}

	// A save carries the fields changed alone; the answer is the form again.
	w = do(http.MethodPut, "/api/v1/plugins/zepp/settings", `{"values":{"app_token":"tok-123","days":30}}`)
	if w.code != http.StatusOK || strings.Contains(w.body, "tok-123") || strings.Contains(w.body, "leaked") || !strings.Contains(w.body, `"set":true`) {
		t.Fatalf("put: %d %s", w.code, w.body)
	}
	if len(*sets) != 1 || (*sets)[0]["app_token"] != "tok-123" || (*sets)[0]["days"] != float64(30) || len((*sets)[0]) != 2 {
		t.Errorf("the plugin got %v", *sets)
	}
	// The audit says which plugin and which fields, never a value.
	var entries []audit.Entry
	if err := f.router.deps.Audit.Each(func(e audit.Entry) { entries = append(entries, e) }); err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.Action != "plugin_settings" || last.Path != "zepp" || last.To != "app_token,days" {
		t.Errorf("audit %+v", last)
	}
	if b, _ := json.Marshal(entries); strings.Contains(string(b), "tok-123") {
		t.Error("the token in the audit")
	}

	// The plugin's test of the saved settings.
	if w := do(http.MethodPost, "/api/v1/plugins/zepp/settings/test", ""); w.code != http.StatusOK || !strings.Contains(w.body, "Zepp refused the token") || !strings.Contains(w.body, `"ok":false`) {
		t.Errorf("test: %d %s", w.code, w.body)
	}

	for name, c := range map[string]struct {
		method, path, body string
		code               int
		msg                string
	}{
		"a field the schema lacks": {http.MethodPut, "/api/v1/plugins/zepp/settings", `{"values":{"password":"x"}}`, http.StatusBadRequest, "no field"},
		"a value of another type":  {http.MethodPut, "/api/v1/plugins/zepp/settings", `{"values":{"days":"30"}}`, http.StatusBadRequest, "days"},
		"past the maximum":         {http.MethodPut, "/api/v1/plugins/zepp/settings", `{"values":{"days":91}}`, http.StatusBadRequest, "at most"},
		"nothing to save":          {http.MethodPut, "/api/v1/plugins/zepp/settings", `{"values":{}}`, http.StatusBadRequest, "no field"},
		"a body that is no JSON":   {http.MethodPut, "/api/v1/plugins/zepp/settings", `[`, http.StatusBadRequest, "values"},
		"a plugin without":         {http.MethodGet, "/api/v1/plugins/plain/settings", ``, http.StatusNotFound, "no settings"},
		"no such plugin":           {http.MethodGet, "/api/v1/plugins/none/settings", ``, http.StatusNotFound, "no settings"},
		"another method":           {http.MethodDelete, "/api/v1/plugins/zepp/settings", ``, http.StatusMethodNotAllowed, "method"},
	} {
		if w := do(c.method, c.path, c.body); w.code != c.code || !strings.Contains(w.body, c.msg) {
			t.Errorf("%s: %d %s, want %d %q", name, w.code, w.body, c.code, c.msg)
		}
	}
	if len(*sets) != 1 {
		t.Errorf("a refused save reached the plugin: %v", *sets)
	}

	// The list of the plugins says which have settings.
	for name, want := range map[string]bool{"zepp": true, "plain": false} {
		st, _ := reg.State(name)
		if got := pluginViewOf(st, true).Settings; got != want {
			t.Errorf("%s: settings %v", name, got)
		}
	}

	// The owner's alone.
	_, member := f.memberUser(t, "bob")
	for _, m := range []string{http.MethodGet, http.MethodPut} {
		w := f.request(m, "/api/v1/plugins/zepp/settings", `{"values":{"days":3}}`, map[string]string{"Authorization": "Bearer " + member, "Content-Type": "application/json"})
		if w.Code != http.StatusForbidden {
			t.Errorf("a member, %s: %d %s", m, w.Code, w.Body.String())
		}
	}
}

// A plugin that does not answer about its settings ends the wait at [web]
// plugin_timeout, as its graphs do.
func TestPluginSettings_MutePlugin(t *testing.T) {
	f := graphFixture(t)
	zepp, _ := settingsPlugin(t, "zepp", true)
	h := zepp.Config.Handler
	mute := make(chan struct{})
	t.Cleanup(func() { close(mute) }) // before the server closes, which waits for its calls
	zepp.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "settings_test") {
			<-mute
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		h.ServeHTTP(w, r)
	})
	reg, err := plugins.New([]plugins.Config{{Name: "zepp", URL: zepp.URL + "/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("zepp")
	if _, err := reg.Accept(ctx, "zepp", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	f.router.deps.Plugins = reg
	f.router.web.PluginTimeout = 200 * time.Millisecond
	done := make(chan *recorder, 1)
	go func() {
		done <- f.doAuthRecorder(http.MethodPost, "/api/v1/plugins/zepp/settings/test", "", nil)
	}()
	select {
	case w := <-done:
		if w.code != http.StatusBadGateway {
			t.Errorf("%d %s", w.code, w.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the plugin")
	}
}
