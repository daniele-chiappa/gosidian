package v1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/plugins"
)

// The tools of an app's plugin (IMP-256): the window of an app of the
// bridge tools/1 calls, for its page, a read tool of the plugin that
// offers the app, in the project of the note it opened, with the rights of
// whoever is logged in. The page holds no credentials: its data come
// through the window, as the agents' through gosidian's MCP.

// ToolsBridge is the contract of an app that reads its plugin's tools.
const ToolsBridge = "tools/1"

// maxToolCallBody caps a call's JSON: the project and the arguments.
const maxToolCallBody = 64 << 10

var toolCallPath = regexp.MustCompile(`^/api/v1/plugins/([a-z][a-z0-9-]{0,31})/tools/([a-z][a-z0-9_]{0,63})$`)

// pluginToolCallBody is what the window sends.
type pluginToolCallBody struct {
	Project   string         `json:"project"`
	Arguments map[string]any `json:"arguments"`
}

// hasToolsApp says whether the plugin's accepted manifest has an app of
// the bridge tools/1 or block/1: only those plugins' tools are called
// this way.
func (r *Router) hasToolsApp(plugin string) bool {
	for _, a := range r.deps.Plugins.Apps() {
		if a.Plugin == plugin && (a.Spec.Bridge == ToolsBridge || a.Spec.Bridge == plugins.BlockBridge) {
			return true
		}
	}
	return false
}

// handlePluginToolCall answers POST /api/v1/plugins/<plugin>/tools/<tool>
// with {"project": …, "arguments": {…}}: the tool's result, {"result": …}.
func (r *Router) handlePluginToolCall(w http.ResponseWriter, req *http.Request) {
	// The settings of a plugin share the prefix (IMP-257).
	if s := settingsPath.FindStringSubmatch(req.URL.Path); s != nil {
		r.handlePluginSettings(w, req, s[1], s[2] != "")
		return
	}
	m := toolCallPath.FindStringSubmatch(req.URL.Path)
	if m == nil {
		WriteError(w, http.StatusNotFound, CodeNotFound, "not found")
		return
	}
	if req.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	plugin, tool := m[1], m[2]
	if r.deps.Plugins == nil {
		WriteError(w, http.StatusNotFound, CodeNotFound, "the plugins are off on this server ([pipelines] enabled)")
		return
	}
	var body pluginToolCallBody
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxToolCallBody)).Decode(&body); err != nil {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "the body is {\"project\": …, \"arguments\": {…}}, at most 64 KiB")
		return
	}
	project := strings.TrimSpace(body.Project)
	if project == "" {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "project names the project the call acts for")
		return
	}
	if !r.canSeeProject(req, project) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "no project "+project)
		return
	}
	if !r.hasToolsApp(plugin) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "plugin "+plugin+" offers no app of the bridge "+ToolsBridge+" or "+plugins.BlockBridge)
		return
	}
	if !slices.Contains(r.deps.Plugins.ExposedIn(plugin), project) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "plugin "+plugin+" is not exposed in project "+project+" (gosidian plugin expose "+plugin+" "+project+")")
		return
	}
	var spec *plugins.ToolSpec
	for _, t := range r.deps.Plugins.Tools() {
		if t.Plugin == plugin && t.Spec.Name == tool {
			s := t.Spec
			spec = &s
			break
		}
	}
	// An app reads: a tool that writes, takes files or is gosidian's own
	// is the agents' or the server's, never a page's.
	if spec == nil || spec.Access != plugins.AccessRead || spec.Internal || len(spec.Files) > 0 {
		WriteError(w, http.StatusNotFound, CodeNotFound, "plugin "+plugin+" offers no read tool "+tool)
		return
	}
	if body.Arguments == nil {
		body.Arguments = map[string]any{}
	}
	user := UserFromContext(req.Context())
	caller := "web"
	if user != nil {
		caller = "web:" + user.Username
	}
	ctx, cancel := context.WithTimeout(req.Context(), r.web.PluginTimeout)
	defer cancel()
	// The plugin's calls at once are the steps', the agents' and the
	// apps' together (IMP-196).
	if r.deps.Pipelines != nil {
		if gate := r.deps.Pipelines.Runner().Gate(); gate != nil {
			res := r.deps.Plugins.ToolResources(plugin, tool)
			if err := gate.Take(ctx, res); err != nil {
				WriteError(w, http.StatusServiceUnavailable, CodeServerInternal, "plugin "+plugin+" is busy: its calls at once (max_concurrent) are all under way; try again in a while")
				return
			}
			defer gate.Release(res)
		}
	}
	res, err := r.deps.Plugins.CallTool(ctx, plugin, tool, body.Arguments,
		map[string]any{plugins.MetaProject: project, plugins.MetaCaller: caller, plugins.MetaAccess: plugins.AccessRead})
	if r.deps.Audit != nil {
		e := audit.Entry{Source: audit.SourceHTTP, Actor: caller, Action: audit.ActionPluginCall, Path: project, To: plugins.ToolName(plugin, tool)}
		if user != nil {
			e.UserID = user.ID
		}
		_ = r.deps.Audit.Write(e)
	}
	if err != nil {
		WriteError(w, http.StatusBadGateway, CodeServerInternal, err.Error())
		return
	}
	out, err := toolResultValue(res)
	if err != nil {
		// The plugin's own error: its message is for the reader (BUG-128).
		var refused *plugins.RefusedError
		if errors.As(err, &refused) {
			WriteError(w, http.StatusUnprocessableEntity, CodePluginRefused, err.Error())
			return
		}
		WriteError(w, http.StatusBadGateway, CodeServerInternal, err.Error())
		return
	}
	b, err := json.Marshal(map[string]any{"result": out})
	if err != nil {
		WriteError(w, http.StatusBadGateway, CodeServerInternal, "plugin "+plugin+", "+tool+": its result is no JSON")
		return
	}
	if len(b) > r.web.PluginMaxResult {
		WriteError(w, http.StatusBadGateway, CodeServerInternal, fmt.Sprintf("plugin %s gave %s a result of %d bytes, more than %d ([mcp] max_plugin_result): ask for less", plugin, tool, len(b), r.web.PluginMaxResult))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// toolResultValue is a tool's result as JSON: its structured content, else
// its text read as JSON, else {"text": …}. An error result is a
// RefusedError with its text.
func toolResultValue(res *mcp.CallToolResult) (any, error) {
	var texts []string
	for _, c := range res.Content {
		if t, ok := c.(mcp.TextContent); ok && t.Text != "" {
			texts = append(texts, t.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if res.IsError {
		if text == "" {
			text = "the tool answered an error without a message"
		}
		return nil, &plugins.RefusedError{Msg: text}
	}
	if res.StructuredContent != nil {
		return res.StructuredContent, nil
	}
	var v any
	if text != "" && json.Unmarshal([]byte(text), &v) == nil {
		return v, nil
	}
	return map[string]any{"text": text}, nil
}
