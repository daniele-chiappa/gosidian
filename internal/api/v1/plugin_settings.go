package v1

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/plugins"
)

// The settings of a plugin (IMP-257), the owner's alone: GET
// /api/v1/plugins/<plugin>/settings gives the form (the schema of the
// accepted manifest, the values, for a secret only whether it is set) and
// the plugin's state; PUT saves the fields it carries, {"values": {…}};
// POST …/settings/test asks the plugin to check the saved ones. The values
// live in the plugin: gosidian hands a secret on and never keeps it, nor
// gives it back, nor writes it in the audit.

var settingsPath = regexp.MustCompile(`^/api/v1/plugins/([a-z][a-z0-9-]{0,31})/settings(/test)?$`)

type pluginSecretView struct {
	Set     bool       `json:"set"`
	Updated *time.Time `json:"updated,omitempty"`
}

type pluginSettingsView struct {
	Plugin string `json:"plugin"`
	// Version and Status are the plugin's, as the list of the plugins
	// gives them; State the whole of it, for the accept command.
	Version   string                      `json:"version"`
	Status    string                      `json:"status"`
	State     pluginView                  `json:"state"`
	ExposedIn []string                    `json:"exposed_in"`
	Schema    json.RawMessage             `json:"schema"`
	Values    map[string]any              `json:"values"`
	Secrets   map[string]pluginSecretView `json:"secrets"`
	Test      bool                        `json:"test"`
}

// handlePluginSettings answers the settings' routes of a plugin.
func (r *Router) handlePluginSettings(w http.ResponseWriter, req *http.Request, plugin string, test bool) {
	user := UserFromContext(req.Context())
	if user == nil {
		WriteError(w, http.StatusUnauthorized, CodeAuthTokenInvalid, "sign in")
		return
	}
	if user.Role != "owner" {
		WriteError(w, http.StatusForbidden, CodeAuthOwnerOnly, "the settings of a plugin are the owner's")
		return
	}
	switch {
	case test && req.Method != http.MethodPost,
		!test && req.Method != http.MethodGet && req.Method != http.MethodPut:
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	spec, state, ok := r.pluginSettingsSpec(plugin)
	if !ok {
		WriteError(w, http.StatusNotFound, CodeNotFound, "plugin "+plugin+" has no settings")
		return
	}
	if test {
		if spec.Test == "" {
			WriteError(w, http.StatusNotFound, CodeNotFound, "plugin "+plugin+" offers no test of its settings")
			return
		}
		var out struct {
			OK      bool   `json:"ok"`
			Message string `json:"message,omitempty"`
		}
		if err := r.callPluginSettings(req, plugin, spec.Test, map[string]any{}, &out); err != nil {
			writePluginError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, out)
		return
	}
	if req.Method == http.MethodPut {
		var body struct {
			Values map[string]any `json:"values"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, plugins.MaxSettingsRequest)).Decode(&body); err != nil {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, "the body is {\"values\": {…}}, at most 64 KiB")
			return
		}
		if err := spec.CheckValues(body.Values); err != nil {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
			return
		}
		if err := r.callPluginSettings(req, plugin, spec.Set, map[string]any{"values": body.Values}, nil); err != nil {
			writePluginError(w, err)
			return
		}
		names := make([]string, 0, len(body.Values))
		for name := range body.Values {
			names = append(names, name)
		}
		slices.Sort(names)
		_ = r.deps.Audit.Write(audit.Entry{Source: audit.SourceHTTP, Actor: user.Username, UserID: user.ID,
			Action: audit.ActionPluginSettings, Path: plugin, To: strings.Join(names, ",")})
	}
	view, err := r.readPluginSettings(req, plugin, spec, state)
	if err != nil {
		writePluginError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, view)
}

// pluginSettingsSpec is the settings of a plugin's accepted manifest, and
// the plugin's state.
func (r *Router) pluginSettingsSpec(plugin string) (*plugins.SettingsSpec, plugins.State, bool) {
	if r.deps.Plugins == nil {
		return nil, plugins.State{}, false
	}
	st, ok := r.deps.Plugins.State(plugin)
	if !ok || st.Accepted == nil || st.Accepted.Manifest.Settings == nil {
		return nil, st, false
	}
	return st.Accepted.Manifest.Settings, st, true
}

// readPluginSettings asks the plugin for its values: a secret field's
// value never leaves gosidian, even when the plugin gives it.
func (r *Router) readPluginSettings(req *http.Request, plugin string, spec *plugins.SettingsSpec, st plugins.State) (pluginSettingsView, error) {
	fields, err := spec.Fields()
	if err != nil {
		return pluginSettingsView{}, err
	}
	var got struct {
		Values  map[string]any              `json:"values"`
		Secrets map[string]pluginSecretView `json:"secrets"`
	}
	if err := r.callPluginSettings(req, plugin, spec.Get, map[string]any{}, &got); err != nil {
		return pluginSettingsView{}, err
	}
	view := pluginSettingsView{Plugin: plugin, Version: st.Accepted.Manifest.Version, Status: st.Status,
		State: pluginViewOf(st, true), ExposedIn: r.deps.Plugins.ExposedIn(plugin), Schema: spec.Schema,
		Values: map[string]any{}, Secrets: map[string]pluginSecretView{}, Test: spec.Test != ""}
	if view.ExposedIn == nil {
		view.ExposedIn = []string{}
	}
	for name, f := range fields {
		if f.Secret {
			view.Secrets[name] = got.Secrets[name]
			continue
		}
		if v, ok := got.Values[name]; ok {
			view.Values[name] = v
		}
	}
	return view, nil
}

// errPluginRefused is the plugin's own error, which the owner reads.
type errPluginRefused struct{ msg string }

func (e errPluginRefused) Error() string { return e.msg }

// callPluginSettings calls an internal tool of the plugin and reads its
// result into out (nil: none wanted).
func (r *Router) callPluginSettings(req *http.Request, plugin, tool string, args map[string]any, out any) error {
	user := UserFromContext(req.Context())
	meta := map[string]any{plugins.MetaCaller: "web:" + user.Username}
	res, err := r.deps.Plugins.CallTool(req.Context(), plugin, tool, args, meta)
	if err != nil {
		return err
	}
	text := toolText(res)
	if res.IsError {
		return errPluginRefused{msg: text}
	}
	if out == nil {
		return nil
	}
	if res.StructuredContent != nil {
		b, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	return json.Unmarshal([]byte(text), out)
}

// toolText is the text of a tool's result.
func toolText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if t, ok := c.(mcp.TextContent); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// writePluginError says a plugin's refusal as the plugin's words, any
// other failure as the plugin's being unreachable.
func writePluginError(w http.ResponseWriter, err error) {
	var refused errPluginRefused
	if errors.As(err, &refused) {
		WriteError(w, http.StatusUnprocessableEntity, CodeValidationFormat, refused.msg)
		return
	}
	WriteError(w, http.StatusBadGateway, CodeServerUnavailable, err.Error())
}
