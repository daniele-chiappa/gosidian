package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/pipeline"
)

// Config registers a plugin ([[pipelines.plugins]]).
type Config struct {
	Name string
	URL  string // the MCP endpoint (Streamable HTTP)
	// TokenSecret names the secret with its bearer token; "" for none.
	TokenSecret string
	// TokenEnv names the environment variable with the token, in place of
	// TokenSecret (IMP-199).
	TokenEnv string
	// AcceptSHA is the start of the manifest the installer expects: served
	// and not yet the accepted one, Check accepts it, by "preset".
	AcceptSHA string
	// Timeout caps a call; 0: the step's own timeout.
	Timeout time.Duration
	// FilesURL is the server's address as the plugin reaches it, for the
	// files a node with file_refs fetches; "" is the engine's PublicURL.
	FilesURL string
	// MCPURL is gosidian's MCP endpoint as the plugin reaches it, for the
	// nodes that ask for it (NodeSpec.MCP); "" refuses them.
	MCPURL string
	// MaxConcurrent caps its calls at once, in place of its manifest's
	// max_concurrent; 0: the manifest's (IMP-196).
	MaxConcurrent int
	// Resources are the shared resources its calls take a place in.
	Resources []string
}

// RunTokens mints and revokes the MCP tokens of the nodes' calls that ask
// for gosidian's MCP (IMP-193): one per call, for the run's project,
// expiring after ttl, revoked when the call returns. writePaths, for a
// write token, are the only folders it writes in; none: the whole project
// (IMP-195).
type RunTokens interface {
	MintRun(name, project string, write bool, ttl time.Duration, runID string, lim RunLimits) (id, secret string, err error)
	Revoke(id string) error
}

// RunLimits narrow the MCP token of a call: WritePaths are the only
// folders a write token writes in (IMP-195); Tools, with LimitTools, the
// only plugins' tools it sees, by a plugin's name or a tool's (IMP-233).
type RunLimits struct {
	WritePaths []string
	Tools      []string
	LimitTools bool
}

// RunScopes says where a run's write token may write (IMP-195) and which
// plugins' tools its tokens see (IMP-233).
type RunScopes interface {
	// RunWritePaths: scoped is true for a run of a team's task; paths
	// are its role's folders then, empty when the role writes nowhere.
	RunWritePaths(runID string) (paths []string, scoped bool, err error)
	// RunTools: limited is true for a run of a team's task whose role
	// names its tools; tools are those then, empty for none.
	RunTools(runID string) (tools []string, limited bool, err error)
}

// Secrets resolves a secret's name to its value.
type Secrets interface {
	Get(name string) (string, error)
}

// The status of a plugin.
const (
	StatusOK         = "ok"         // up, serving the accepted manifest
	StatusUnaccepted = "unaccepted" // up, its manifest not accepted yet
	StatusChanged    = "changed"    // up, serving another manifest than the accepted one
	StatusDown       = "down"       // unreachable, or serving no valid manifest
	StatusUnknown    = "unknown"    // not checked yet
)

// checkTimeout caps a health check.
const checkTimeout = 20 * time.Second

// reserved are no plugin's name: the base node types' prefixes, and memory,
// whose tools (memory_*) a plugin's would collide with (<plugin>_<tool>).
var reserved = map[string]bool{"note": true, "wait": true, "starlark": true, "http": true, "llm": true, "pipeline": true, "in": true, "memory": true}

// State is what the server knows of a plugin.
type State struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Version and SHA are the live manifest's.
	Version string `json:"version,omitempty"`
	SHA     string `json:"sha,omitempty"`
	// Nodes are the node types the pipelines may use: the accepted
	// manifest's.
	Nodes    []NodeInfo `json:"nodes,omitempty"`
	Accepted *Accepted  `json:"accepted,omitempty"`
	Checked  time.Time  `json:"checked,omitempty"`
	// Live is the manifest the plugin serves (show, accept).
	Live *Manifest `json:"-"`
}

// NodeInfo names a node type of a plugin.
type NodeInfo struct {
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

type liveState struct {
	manifest *Manifest
	sha      string
	err      error
	checked  time.Time
}

// Registry is the registered plugins: their accepted manifests, their
// last health check, and the pipeline.Extension of their node types.
type Registry struct {
	plugins map[string]Config
	order   []string
	store   *store
	secrets Secrets
	version string
	log     *slog.Logger

	mu   sync.Mutex
	live map[string]liveState
	// limits are set once, before the registry serves (SetLimits).
	limits Limits
	// tokens mints the MCP tokens of the calls that ask for them, set
	// once before the registry serves (SetRunTokens); nil refuses them.
	tokens RunTokens
	// scopes narrows the write tokens of the runs of a team's tasks, set
	// once before the registry serves (SetRunScopes); nil: none narrowed.
	scopes RunScopes
}

// SetRunTokens sets who mints the MCP tokens of the nodes that ask for
// gosidian's MCP. Call it before the registry serves.
func (r *Registry) SetRunTokens(t RunTokens) { r.tokens = t }

// SetRunScopes sets who says where the write tokens of the runs of a
// team's tasks may write (IMP-195). Call it before the registry serves.
func (r *Registry) SetRunScopes(s RunScopes) { r.scopes = s }

// Limits are the caps of what goes to and comes from a plugin: the files
// a call names (a node's setting, an agent's tool), the files a result
// gives back and their bytes, the bytes of those that come back as text
// (a step's output), and a graph's bytes.
type Limits struct {
	Files      int
	FilesOut   int
	FilesBytes int64
	TextBytes  int
	GraphBytes int
}

// DefaultLimits are the caps the config does not change.
var DefaultLimits = Limits{Files: 100, FilesOut: 200, FilesBytes: 100 << 20, TextBytes: 1 << 20, GraphBytes: 8 << 20}

// SetLimits sets the caps ([pipelines] max_plugin_files…); a cap of 0
// keeps its default. Call it before the registry serves.
func (r *Registry) SetLimits(l Limits) {
	d := DefaultLimits
	if l.Files <= 0 {
		l.Files = d.Files
	}
	if l.FilesOut <= 0 {
		l.FilesOut = d.FilesOut
	}
	if l.FilesBytes <= 0 {
		l.FilesBytes = d.FilesBytes
	}
	if l.TextBytes <= 0 {
		l.TextBytes = d.TextBytes
	}
	if l.GraphBytes <= 0 {
		l.GraphBytes = d.GraphBytes
	}
	r.limits = l
}

// Limits are the caps in force.
func (r *Registry) Limits() Limits { return r.limits }

// messageCap bounds a message read from a plugin. mcp-go's client reads
// 32 MiB at most since 1.5, under what a result may carry: its files,
// base64, up to max_plugin_files_bytes (100 MiB by default), its text up to
// max_output_bytes with JSON's escapes, six bytes at most for one, and its
// graph up to max_plugin_graph_bytes. The bound is their sum and 1 MiB.
func (r *Registry) messageCap() int64 {
	l := r.limits
	return int64(base64.StdEncoding.EncodedLen(int(l.FilesBytes))) + 6*int64(l.TextBytes) + int64(l.GraphBytes) + 1<<20
}

// New checks the registrations and opens the accepted manifests of
// stateDir. version is the server's, told to the plugins.
func New(cfgs []Config, stateDir string, sec Secrets, version string, logger *slog.Logger) (*Registry, error) {
	if logger == nil {
		logger = slog.Default()
	}
	r := &Registry{plugins: map[string]Config{}, store: newStore(filepath.Join(stateDir, FileName)),
		secrets: sec, version: version, log: logger, live: map[string]liveState{}, limits: DefaultLimits}
	for _, c := range cfgs {
		switch {
		case !ValidName(c.Name):
			return nil, fmt.Errorf("plugin %q: a name of lower-case letters, digits and -, starting with a letter", c.Name)
		case reserved[c.Name]:
			return nil, fmt.Errorf("plugin %q: a name gosidian keeps (the base node types, memory)", c.Name)
		case r.plugins[c.Name].Name != "":
			return nil, fmt.Errorf("plugin %q registered twice", c.Name)
		}
		u, err := url.Parse(c.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("plugin %q: url %q is not an http(s) address", c.Name, c.URL)
		}
		r.plugins[c.Name] = c
		r.order = append(r.order, c.Name)
	}
	return r, nil
}

// Names lists the registered plugins, in the order of the config.
func (r *Registry) Names() []string { return append([]string(nil), r.order...) }

// Start checks the plugins now and every interval until ctx ends.
func (r *Registry) Start(ctx context.Context, every time.Duration) {
	r.Check(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.Check(ctx)
		}
	}
}

// Check fetches every plugin's manifest, at once.
func (r *Registry) Check(ctx context.Context) {
	var wg sync.WaitGroup
	for _, name := range r.order {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, checkTimeout)
			defer cancel()
			m, err := r.Fetch(cctx, name)
			if ctx.Err() != nil {
				return
			}
			ls := liveState{manifest: m, err: err, checked: time.Now().UTC()}
			if m != nil {
				ls.sha = m.SHA()
			}
			r.mu.Lock()
			before := r.live[name]
			r.live[name] = ls
			r.mu.Unlock()
			changed := (before.err == nil) != (err == nil) || before.sha != ls.sha
			if changed {
				if err != nil {
					r.log.Warn("plugin: unreachable", "plugin", name, "err", err)
				} else {
					r.log.Info("plugin: up", "plugin", name, "version", m.Version, "sha", ls.sha[:12])
				}
			}
			if m != nil {
				r.acceptExpected(name, m, ls.sha, changed)
			}
		}(name)
	}
	wg.Wait()
}

// Expected is the start of the manifest a plugin's config expects
// (AcceptSHA), "" when it pins none.
func (r *Registry) Expected(name string) string { return r.plugins[name].AcceptSHA }

// acceptExpected accepts the manifest a plugin serves when it is the one
// its config expects (AcceptSHA) and not the accepted one yet (IMP-199):
// the installer pinned it in the preset, which is their consent. Another
// manifest is left to an owner, with a warning when it shows up.
func (r *Registry) acceptExpected(name string, m *Manifest, sha string, changed bool) {
	want := r.plugins[name].AcceptSHA
	if want == "" {
		return
	}
	if !strings.HasPrefix(sha, want) {
		if changed {
			r.log.Warn("plugin: serves another manifest than the preset expects, accept it by hand if you mean it", "plugin", name,
				"sha", sha[:12], "expected", want, "hint", "gosidian plugin show "+name)
		}
		return
	}
	acc, err := r.store.all()
	if err != nil {
		r.log.Warn("plugin: reading the accepted manifests", "plugin", name, "err", err)
		return
	}
	if a, ok := acc[name]; ok && a.SHA == sha {
		return
	}
	if err := r.store.set(name, &Accepted{SHA: sha, Manifest: *m, At: time.Now().UTC(), By: "preset"}); err != nil {
		r.log.Warn("plugin: accepting the expected manifest", "plugin", name, "err", err)
		return
	}
	r.log.Info("plugin: accepted the manifest the preset expects", "plugin", name, "version", m.Version, "sha", sha[:12])
}

// States is every plugin's state, in the order of the config.
func (r *Registry) States() []State {
	out := make([]State, 0, len(r.order))
	for _, name := range r.order {
		s, _ := r.State(name)
		out = append(out, s)
	}
	return out
}

// State is a plugin's state.
func (r *Registry) State(name string) (State, bool) {
	c, ok := r.plugins[name]
	if !ok {
		return State{}, false
	}
	s := State{Name: name, URL: c.URL, Status: StatusUnknown}
	acc, err := r.store.all()
	if a, ok := acc[name]; ok {
		s.Accepted = &a
		for _, n := range a.Manifest.Nodes {
			s.Nodes = append(s.Nodes, NodeInfo{Type: name + "." + n.Name, Description: n.Description})
		}
	}
	r.mu.Lock()
	ls, checked := r.live[name]
	r.mu.Unlock()
	if checked {
		s.Checked, s.Live, s.SHA = ls.checked, ls.manifest, ls.sha
		if ls.manifest != nil {
			s.Version = ls.manifest.Version
		}
		switch {
		case ls.err != nil:
			s.Status, s.Error = StatusDown, ls.err.Error()
		case s.Accepted == nil:
			s.Status = StatusUnaccepted
		case s.Accepted.SHA != ls.sha:
			s.Status = StatusChanged
		default:
			s.Status = StatusOK
		}
	}
	if err != nil && s.Error == "" {
		s.Error = err.Error()
	}
	return s, true
}

// NodeSchema is a node type of an accepted manifest, with the schemas of
// its settings and output, for the pipeline editor (IMP-169, F4).
type NodeSchema struct {
	Type        string          `json:"type"`
	Plugin      string          `json:"plugin"`
	Status      string          `json:"status"`
	Description string          `json:"description,omitempty"`
	Files       []string        `json:"files,omitempty"`
	Input       json.RawMessage `json:"input_schema,omitempty"`
	Output      json.RawMessage `json:"output_schema,omitempty"`
}

// NodeSchemas lists the node types of the accepted manifests, in the
// order of the config, with each plugin's status.
func (r *Registry) NodeSchemas() []NodeSchema {
	var out []NodeSchema
	for _, s := range r.States() {
		if s.Accepted == nil {
			continue
		}
		for _, n := range s.Accepted.Manifest.Nodes {
			out = append(out, NodeSchema{Type: s.Name + "." + n.Name, Plugin: s.Name, Status: s.Status,
				Description: n.Description, Files: n.Files, Input: n.Input, Output: withFiles(n.Output)})
		}
	}
	return out
}

// withFiles adds to an object's output schema the files a plugin node
// gives back, which gosidian stores as attachments of the project.
func withFiles(out json.RawMessage) json.RawMessage {
	var o map[string]any
	if len(out) == 0 || json.Unmarshal(out, &o) != nil {
		o = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	props, ok := o["properties"].(map[string]any)
	if !ok {
		if t, _ := o["type"].(string); t != "object" && t != "" {
			return out
		}
		props = map[string]any{}
		o["properties"] = props
	}
	if _, has := props["files"]; !has {
		props["files"] = map[string]any{"type": "array", "description": "The files it gave back, stored as attachments; a text file of a type attachments do not take comes back in text",
			"items": map[string]any{"type": "object", "properties": map[string]any{
				"name": map[string]any{"type": "string"}, "path": map[string]any{"type": "string"},
				"mime": map[string]any{"type": "string"}, "markdown": map[string]any{"type": "string"},
				"text": map[string]any{"type": "string"}}}}
	}
	b, err := json.Marshal(o)
	if err != nil {
		return out
	}
	return b
}

// Fetch asks a plugin for its manifest.
func (r *Registry) Fetch(ctx context.Context, name string) (*Manifest, error) {
	c, ok := r.plugins[name]
	if !ok {
		return nil, fmt.Errorf("no plugin %q in [[pipelines.plugins]]", name)
	}
	sess, err := r.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	return fetchManifest(ctx, sess, name)
}

// Accept fetches a plugin's manifest and accepts it, when its SHA starts
// with sha (at least 8 characters, from gosidian plugin show): the
// owner accepts what they read.
func (r *Registry) Accept(ctx context.Context, name, sha, by string) (*Accepted, error) {
	if len(sha) < 8 {
		return nil, errors.New("give at least the first 8 characters of the manifest's sha (gosidian plugin show)")
	}
	m, err := r.Fetch(ctx, name)
	if err != nil {
		return nil, err
	}
	live := m.SHA()
	if !strings.HasPrefix(live, strings.ToLower(sha)) {
		return nil, fmt.Errorf("plugin %s serves the manifest %s now, not %s: read it again with gosidian plugin show %s", name, live[:12], sha, name)
	}
	a := &Accepted{SHA: live, Manifest: *m, At: time.Now().UTC(), By: by}
	if err := r.store.set(name, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Forget drops a plugin's accepted manifest: its nodes stop.
func (r *Registry) Forget(name string) error {
	if _, ok := r.plugins[name]; !ok {
		return fmt.Errorf("no plugin %q in [[pipelines.plugins]]", name)
	}
	return r.store.set(name, nil)
}

// split reads "<plugin>.<node>".
func split(use string) (string, string, bool) {
	p, n, ok := strings.Cut(use, ".")
	return p, n, ok && p != "" && n != ""
}

// Resources are what a call of use, a node of a plugin, takes a place in
// (IMP-196): the plugin, and the shared resources of its config; nil when
// use is no plugin's (pipeline.Engine asks it of its extension).
func (r *Registry) Resources(use string) []string {
	p, _, ok := split(use)
	if !ok {
		return nil
	}
	out := r.PluginResources(p)
	if _, a, spec, ok := r.accepted(use); ok && a.Manifest.ToolLimit(spec.Tool) > 0 {
		out = append(out, ToolResource(p, spec.Tool))
	}
	return out
}

// ToolResources are what a call of the plugin's MCP tool takes a place in:
// the plugin's, and the tool's own when its manifest gives it a limit.
func (r *Registry) ToolResources(plugin, tool string) []string {
	out := r.PluginResources(plugin)
	if out == nil {
		return nil
	}
	acc, _ := r.store.all()
	if a, ok := acc[plugin]; ok && a.Manifest.ToolLimit(tool) > 0 {
		out = append(out, ToolResource(plugin, tool))
	}
	return out
}

// ToolResource names the place of a call of a plugin's MCP tool, apart
// from the plugin's own: plugin:<plugin>/<tool>.
func ToolResource(plugin, tool string) string {
	return "plugin:" + plugin + "/" + tool
}

// ToolMaxConcurrent is how many calls of the plugin's MCP tool may run at
// once: its accepted manifest's ToolLimit; 0 for no limit of its own.
func (r *Registry) ToolMaxConcurrent(plugin, tool string) int {
	if _, ok := r.plugins[plugin]; !ok {
		return 0
	}
	acc, _ := r.store.all()
	m := acc[plugin].Manifest
	return m.ToolLimit(tool)
}

// PluginResources are what a call of the plugin takes a place in: the
// plugin, and its shared resources; nil for no plugin.
func (r *Registry) PluginResources(plugin string) []string {
	c, ok := r.plugins[plugin]
	if !ok {
		return nil
	}
	out := []string{"plugin:" + plugin}
	for _, s := range c.Resources {
		out = append(out, "res:"+s)
	}
	return out
}

// MaxConcurrent is how many calls of the plugin may run at once: its
// config's max_concurrent, else its accepted manifest's; 0 for no limit.
func (r *Registry) MaxConcurrent(plugin string) int {
	c, ok := r.plugins[plugin]
	if !ok {
		return 0
	}
	if c.MaxConcurrent > 0 {
		return c.MaxConcurrent
	}
	acc, _ := r.store.all()
	return max(acc[plugin].Manifest.MaxConcurrent, 0)
}

// FilesURL is the address a plugin fetches the files it gets by reference
// from, when its config sets one; "" for the server's.
func (r *Registry) FilesURL(plugin string) string {
	return r.plugins[plugin].FilesURL
}

// accepted is the accepted manifest's node for use.
func (r *Registry) accepted(use string) (Config, Accepted, NodeSpec, bool) {
	p, n, ok := split(use)
	if !ok {
		return Config{}, Accepted{}, NodeSpec{}, false
	}
	c, ok := r.plugins[p]
	if !ok {
		return Config{}, Accepted{}, NodeSpec{}, false
	}
	acc, _ := r.store.all()
	a, ok := acc[p]
	if !ok {
		return Config{}, Accepted{}, NodeSpec{}, false
	}
	spec, ok := a.Manifest.Node(n)
	return c, a, spec, ok
}

// Contract is the common contract the node use keeps (agent-run/1), ""
// for none or no node: the engine gives the agents of a team's task their
// team's places (IMP-195).
func (r *Registry) Contract(use string) string {
	_, _, spec, ok := r.accepted(use)
	if !ok {
		return ""
	}
	return spec.Contract
}

// Known says whether use is a node of an accepted plugin manifest
// (pipeline.Extension).
func (r *Registry) Known(use string) bool {
	_, _, _, ok := r.accepted(use)
	return ok
}

// Type is the node type of use (pipeline.Extension).
func (r *Registry) Type(use string) (pipeline.Type, bool) {
	if !r.Known(use) {
		return nil, false
	}
	return node{r: r, use: use}, true
}

// Why says why use is no node type, when it names a plugin.
func (r *Registry) Why(use string) string {
	p, n, ok := split(use)
	if !ok || reserved[p] {
		return ""
	}
	if _, ok := r.plugins[p]; !ok {
		return fmt.Sprintf("no plugin %q is registered ([[pipelines.plugins]])", p)
	}
	acc, _ := r.store.all()
	a, ok := acc[p]
	if !ok {
		return fmt.Sprintf("the manifest of plugin %s is not accepted yet (gosidian plugin show %s, then accept)", p, p)
	}
	if _, ok := a.Manifest.Node(n); !ok {
		names := make([]string, 0, len(a.Manifest.Nodes))
		for _, nd := range a.Manifest.Nodes {
			names = append(names, p+"."+nd.Name)
		}
		sort.Strings(names)
		return fmt.Sprintf("plugin %s has no node %q (it has %s)", p, n, strings.Join(names, ", "))
	}
	return ""
}

// connect opens a session with a plugin.
func (r *Registry) connect(ctx context.Context, c Config) (*client.Client, error) {
	headers := map[string]string{}
	if c.TokenEnv != "" {
		tok := strings.TrimSpace(os.Getenv(c.TokenEnv))
		if tok == "" {
			return nil, fmt.Errorf("plugin %s: its token is the variable %s, which is empty", c.Name, c.TokenEnv)
		}
		headers["Authorization"] = "Bearer " + tok
	} else if c.TokenSecret != "" {
		if r.secrets == nil {
			return nil, fmt.Errorf("plugin %s: its token is the secret %q, and the server has no secrets key", c.Name, c.TokenSecret)
		}
		tok, err := r.secrets.Get(c.TokenSecret)
		if err != nil {
			return nil, fmt.Errorf("plugin %s: its token: %w", c.Name, err)
		}
		headers["Authorization"] = "Bearer " + tok
	}
	// No redirects: the token goes to the registered address only.
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sess, err := client.NewStreamableHttpClient(c.URL, transport.WithHTTPHeaders(headers), transport.WithHTTPBasicClient(hc),
		transport.WithHTTPMaxMessageBytes(r.messageCap()))
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %w", c.Name, err)
	}
	if err := sess.Start(ctx); err != nil {
		sess.Close()
		return nil, fmt.Errorf("plugin %s: %w", c.Name, err)
	}
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "gosidian", Version: r.version}
	if _, err := sess.Initialize(ctx, init); err != nil {
		sess.Close()
		return nil, fmt.Errorf("plugin %s: %w", c.Name, err)
	}
	return sess, nil
}

// session opens a session with a plugin serving its accepted manifest. The
// manifest is read again at every call: a plugin that changed it waits for
// the owner's new accept.
func (r *Registry) session(ctx context.Context, c Config, acc Accepted) (*client.Client, error) {
	sess, err := r.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	live, err := fetchManifest(ctx, sess, c.Name)
	if err != nil {
		sess.Close()
		return nil, err
	}
	if sha := live.SHA(); sha != acc.SHA {
		sess.Close()
		return nil, fmt.Errorf("plugin %s serves another manifest (version %s, %s) than the accepted one (version %s, %s): gosidian plugin show %s, then gosidian plugin accept %s <sha>",
			c.Name, live.Version, sha[:12], acc.Manifest.Version, acc.SHA[:12], c.Name, c.Name)
	}
	return sess, nil
}

func callTool(ctx context.Context, sess *client.Client, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	return callToolMeta(ctx, sess, tool, args, nil)
}

// callToolMeta calls a tool with _meta fields too.
func callToolMeta(ctx context.Context, sess *client.Client, tool string, args, meta map[string]any) (*mcp.CallToolResult, error) {
	var req mcp.CallToolRequest
	req.Params.Name = tool
	if args != nil {
		req.Params.Arguments = args
	}
	if len(meta) > 0 {
		req.Params.Meta = mcp.NewMetaFromMap(meta)
	}
	return sess.CallTool(ctx, req)
}

func fetchManifest(ctx context.Context, sess *client.Client, name string) (*Manifest, error) {
	res, err := callTool(ctx, sess, ManifestTool, nil)
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %s: %w", name, ManifestTool, err)
	}
	if res.IsError {
		return nil, fmt.Errorf("plugin %s: %s: %s", name, ManifestTool, resultText(res))
	}
	m, err := ParseManifest(ResultJSON(res), name)
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %w", name, err)
	}
	return m, nil
}

// ResultJSON is a tool result's structured content, else its text.
func ResultJSON(res *mcp.CallToolResult) []byte {
	if len(res.RawStructuredContent) > 0 {
		return res.RawStructuredContent
	}
	if res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			return b
		}
	}
	return []byte(resultText(res))
}

// errorOutput is the structured content of a tool's error, a JSON object,
// or nil: what a step that failed hands on (what it spent).
func errorOutput(res *mcp.CallToolResult) map[string]any {
	raw := res.RawStructuredContent
	if len(raw) == 0 && res.StructuredContent != nil {
		raw, _ = json.Marshal(res.StructuredContent)
	}
	var out map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &out) != nil || len(out) == 0 {
		return nil
	}
	return out
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := mcp.AsTextContent(c); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}
