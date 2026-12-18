package v1

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/calfeed"
	"github.com/gosidian/gosidian/internal/chatbot"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/fonts"
	"github.com/gosidian/gosidian/internal/gitsync"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/marks"
	"github.com/gosidian/gosidian/internal/oauth"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/plugins"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/ratelimit"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/trash"
	"github.com/gosidian/gosidian/internal/uploadquota"
	"github.com/gosidian/gosidian/internal/vault"
)

// Deps bundles every backend dependency the v1 handlers need. Wired
// once by cmd/gosidian/main.go and held by the *Router for the
// lifetime of the process. Optional fields (Index, Trash, Renderer)
// gate the corresponding endpoints — handlers return 503 with
// CodeServerUnavailable when their dependency is nil so the SPA can
// surface the missing-feature state cleanly.
type Deps struct {
	// UploadQuota caps the bytes an account uploads in a window, shared
	// with its MCP tokens (IMP-034); nil = no limit.
	UploadQuota *uploadquota.Quota
	// Web is the caps of the views ([web]); a zero keeps its default.
	Web        WebLimits
	Auth       *AuthDeps
	Audit      *audit.Log
	Vault      *vault.Vault
	Events     *events.Hub
	Index      *index.Index
	Trash      *trash.Bin
	Renderer   *parser.Renderer
	Projects   *projects.Store
	GitSync    *gitsync.Sync // optional; nil disables /history
	ConfigPath string        // path to cfg.toml; "" disables /settings PUT
	OAuth      *oauth.Server // optional; nil disables the consent API (IMP-092)
	// Pipelines is the pipeline engine (IMP-166); nil while [pipelines] is
	// off, and the /pipelines and /runs routes answer 404.
	Pipelines *pipeline.Engine
	// Plugins is the registry of the pipelines' plugins (IMP-168), nil
	// when the pipelines are off.
	Plugins *plugins.Registry
	// IN is the state of the projects' IN folders (IMP-172); nil in tests
	// that need none.
	IN *infolder.Service
	// Fonts is the installation's catalog of fonts for the page-layout
	// editor (IMP-226).
	Fonts *fonts.Store
	// Marks are the marks the pipelines put on notes (IMP-188); nil keeps
	// none.
	Marks *marks.Store
	// Chat is the bots' service (IMP-191), nil while the pipelines are
	// off: /chat answers 404.
	Chat *chatbot.Service
	// CalendarFeeds is the calendar links of the notes (IMP-240), nil when
	// [calendar] feeds is off; CalendarFeedRate how often one link may be
	// read in an hour, 0 for DefaultFeedRequestsPerHour.
	CalendarFeeds    *calfeed.Store
	CalendarFeedRate int
	// Cards moves the cards of boards (IMP-216): the MCP server, so that a
	// person's move goes through the rules and the lock of an agent's. Nil
	// edits a card's fields as any note's.
	Cards Cards
	// Discussions are the discussions of the teams (IMP-265): the MCP
	// server. Nil answers 404.
	Discussions Discussions
}

// Cards moves a board's card for the person actor (mcp.Server.MoveCard):
// the warning of a column past its limit, or a *fleet.MoveError.
type Cards interface {
	MoveCard(ctx context.Context, actor, rel string, m fleet.CardMove) (warning string, err error)
}

// Router owns the http.Handler tree under /api/v1/*. A separate type
// (rather than free functions on a mux) keeps state out of package
// globals, makes tests trivial — construct a Router with a tmpdir
// vault, call ServeHTTP — and gives a single place to attach
// telemetry hooks.
type Router struct {
	deps *Deps
	// web is the caps of the views, Deps.Web with its defaults.
	web           WebLimits
	mux           *routeMux
	handler       http.Handler // mux in the common middleware, see NewRouter
	loginLimiter  *loginLimiter
	exportLimiter *ratelimit.Window // per account, see export.go
	runLimiter    *ratelimit.Window // per run token and resume key, see pipelines.go
	// graphCache keeps the plugins' graphs a while (graph_plugins.go).
	graphCache graphCache
}

// WebLimits are the caps of the web UI's views ([web] in config.toml): the
// nodes of a graph asked without a limit, and at most; the edges of a
// plugin's graph; the chunks the cut view reads from an archive; and the
// longest it waits for a plugin.
type WebLimits struct {
	GraphDefaultNodes int
	GraphMaxNodes     int
	GraphMaxEdges     int
	CutMaxChunks      int
	PluginTimeout     time.Duration
	// LayoutMaxBytes caps a page layout's package, all its entries
	// unpacked; LayoutMaxDocumentBytes its document.json;
	// LayoutMaxEntries its entries, LayoutMaxFontBytes a font added to the
	// catalog (IMP-226).
	LayoutMaxBytes         int64
	LayoutMaxDocumentBytes int64
	LayoutMaxEntries       int
	LayoutMaxFontBytes     int
	// PluginMaxResult caps a tool's result an app of the bridge tools/1
	// asks for, as [mcp] max_plugin_result caps the agents' (IMP-256).
	PluginMaxResult int
}

// withDefaults is l with a default for each cap left at zero.
func (l WebLimits) withDefaults() WebLimits {
	for _, n := range []struct {
		dst *int
		def int
	}{{&l.GraphDefaultNodes, 2000}, {&l.GraphMaxNodes, 5000}, {&l.GraphMaxEdges, 50000}, {&l.CutMaxChunks, 5000}, {&l.LayoutMaxEntries, 10000}} {
		if *n.dst <= 0 {
			*n.dst = n.def
		}
	}
	if l.PluginTimeout <= 0 {
		l.PluginTimeout = 2 * time.Minute
	}
	if l.LayoutMaxBytes <= 0 {
		l.LayoutMaxBytes = 256 << 20
	}
	if l.LayoutMaxDocumentBytes <= 0 {
		l.LayoutMaxDocumentBytes = 16 << 20
	}
	if l.LayoutMaxFontBytes <= 0 {
		l.LayoutMaxFontBytes = 32 << 20
	}
	if l.PluginMaxResult <= 0 {
		l.PluginMaxResult = 1 << 20
	}
	// A default over the most a graph may ask would never be honoured.
	l.GraphDefaultNodes = min(l.GraphDefaultNodes, l.GraphMaxNodes)
	return l
}

// NewRouter wires the v1 routes against the given dependencies. The
// caller mounts the returned handler under the /api/v1/ prefix.
func NewRouter(deps *Deps) *Router {
	runRate := runTokenMax
	if deps.Pipelines != nil {
		runRate = deps.Pipelines.Config().RunTokenRate
	}
	r := &Router{
		deps:          deps,
		web:           deps.Web.withDefaults(),
		mux:           &routeMux{ServeMux: http.NewServeMux()},
		loginLimiter:  newLoginLimiter(),
		exportLimiter: ratelimit.New(exportWindow, exportMax),
		runLimiter:    ratelimit.New(runTokenWindow, runRate),
	}
	r.registerPublic()
	r.registerAuthed()
	// Common middleware chain applied to every v1 endpoint, including
	// the public ones, built once. Order matters:
	//   securityHeadersMW → outermost so cheap defense-in-depth
	//                       headers land on every response, even
	//                       errors that short-circuit early.
	//   observe          → slow-handler logging.
	//   originValidate   → conservative: allows missing Origin
	//                       (server-to-server, curl) and only rejects
	//                       browser-shaped requests with a mismatch.
	//   jsonHeaders      → Content-Type: application/json default.
	//   gzipJSON         → a large JSON answer in gzip (IMP-225), inside
	//                       jsonHeaders so a handler's own type wins.
	r.handler = securityHeadersMW(observe(originValidate(jsonHeaders(gzipJSON(r.mux)))))
	return r
}

// ServeHTTP implements http.Handler so the parent mux can mount the
// router under any prefix without a wrapper.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.handler.ServeHTTP(w, req)
}

// Patterns are the paths the router serves, as registered: the server's
// metrics check their route families against them (IMP-249).
func (r *Router) Patterns() []string { return slices.Clone(r.mux.patterns) }

// routeMux is the router's ServeMux, keeping the patterns it is given.
type routeMux struct {
	*http.ServeMux
	patterns []string
}

func (m *routeMux) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, h)
}

func (m *routeMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, h)
}

// registerPublic wires endpoints reachable without a Bearer token.
// Login is the entry point that issues new tokens; the rest are
// handshake utilities the SPA fetches before login (i18n catalog,
// build version banner).
func (r *Router) registerPublic() {
	r.mux.HandleFunc("/api/v1/health", r.handleHealth)
	r.mux.HandleFunc("/api/v1/version", r.handleVersion)
	r.mux.HandleFunc("/api/v1/auth-config", r.handleAuthConfig)
	r.mux.HandleFunc("/api/v1/i18n", r.handleI18nCatalog)
	r.mux.HandleFunc("/api/v1/login", r.handleLogin)
	r.mux.HandleFunc("/api/v1/signup", r.handleSignup)
	// A file a plugin fetches by reference (IMP-172): the ticket is the key.
	r.mux.HandleFunc(pipeline.FileTicketPath, r.handleRunFile)
	// SSE events endpoint is "public" in the routing sense — its own
	// handler validates the token from the query string because
	// EventSource cannot send custom headers.
	r.mux.HandleFunc("/api/v1/events", r.handleEvents)
}

// registerAuthed wires the rest of the API behind requireAuth (and
// requireOwner where applicable).
func (r *Router) registerAuthed() {
	authed := func(h http.HandlerFunc) http.Handler {
		return r.deps.Auth.requireAuth(r.eventsSeq(h))
	}
	owner := func(h http.HandlerFunc) http.Handler {
		return r.deps.Auth.requireAuth(r.deps.Auth.requireOwner(r.eventsSeq(h)))
	}

	r.mux.Handle("/api/v1/me", authed(r.handleMe))
	r.mux.Handle("/api/v1/me/access", authed(r.handleMeAccess))
	r.mux.Handle("/api/v1/me/password", authed(r.handleMePassword))
	r.mux.Handle("/api/v1/me/tokens", authed(r.handleMeTokens))
	r.mux.Handle("/api/v1/me/tokens/", authed(r.handleMeTokenItem))
	r.mux.Handle("/api/v1/refresh", authed(r.handleRefresh))
	r.mux.Handle("/api/v1/logout", authed(r.handleLogout))

	r.mux.Handle("/api/v1/totp", authed(r.handleTOTPDisenroll))
	r.mux.Handle("/api/v1/totp/enroll", authed(r.handleTOTPEnroll))
	r.mux.Handle("/api/v1/totp/confirm", authed(r.handleTOTPConfirm))
	r.mux.Handle("/api/v1/totp/recovery-codes", authed(r.handleTOTPRecoveryCodes))
	// OAuth consent (IMP-092): the SPA screen reads the pending request and
	// posts the decision; the OAuth server itself lives outside /api/v1.
	r.mux.Handle("/api/v1/oauth/requests/", authed(r.handleOAuthRequest))

	r.mux.Handle("/api/v1/notes", authed(r.handleNotes))
	r.mux.Handle("/api/v1/notes/", authed(r.handleNoteByPath))
	r.mux.Handle("/api/v1/note-titles", authed(r.handleNoteTitles))
	r.mux.Handle("/api/v1/preview", authed(r.handlePreview))
	// The times of the calendars of a note, or of a calendar being edited
	// (IMP-240).
	r.mux.Handle("/api/v1/calendar", authed(r.handleCalendar))
	// An .ics added to a calendar being edited, and the calendar links of a
	// note (IMP-240, F3).
	r.mux.Handle("/api/v1/calendar/import", authed(r.handleCalendarImport))
	r.mux.Handle("/api/v1/calendar/feeds", authed(r.handleCalendarFeeds))
	r.mux.Handle("/api/v1/admin/calendar-feeds", owner(r.handleAdminCalendarFeeds))
	r.mux.Handle("/api/v1/cut/collections", authed(r.handleCutCollections))
	r.mux.Handle("/api/v1/marks", authed(r.handleMarks))
	// A team of agents as the office's map draws it (IMP-233).
	r.mux.Handle("/api/v1/fleet/teams/", authed(r.handleFleetTeam))
	// The discussions of the teams (IMP-265).
	r.mux.Handle("/api/v1/discussions", authed(r.handleDiscussion))

	r.mux.Handle("/api/v1/projects", authed(r.handleProjects))
	r.mux.Handle("/api/v1/projects/", authed(r.handleProjectByName))

	r.mux.Handle("/api/v1/tags", authed(r.handleTags))
	r.mux.Handle("/api/v1/tags/", authed(r.handleTagByName))

	r.mux.Handle("/api/v1/search", authed(r.handleSearch))
	r.mux.Handle("/api/v1/query", authed(r.handleQuery))
	r.mux.Handle("/api/v1/graph", authed(r.handleGraph))
	r.mux.Handle("/api/v1/graph/sources", authed(r.handleGraphSources))
	r.mux.Handle("/api/v1/tree", authed(r.handleTree))
	r.mux.Handle("/api/v1/folders/", authed(r.handleFolderByPath))
	r.mux.Handle("/api/v1/command-palette", authed(r.handleCommandPalette))

	r.mux.Handle("/api/v1/upload", authed(r.handleUpload))
	r.mux.Handle("/api/v1/attach", authed(r.handleAttach))

	r.mux.Handle("/api/v1/settings", authed(r.handleSettings))

	r.mux.Handle("/api/v1/trash", authed(r.handleTrash))
	r.mux.Handle("/api/v1/trash/", authed(r.handleTrashItem))

	r.mux.Handle("/api/v1/admin/tokens", owner(r.handleAdminTokens))
	r.mux.Handle("/api/v1/admin/tokens/", owner(r.handleAdminTokenItem))
	r.mux.Handle("/api/v1/admin/spa-tokens", owner(r.handleAdminSpaTokens))
	r.mux.Handle("/api/v1/admin/spa-tokens/", owner(r.handleAdminSpaTokenItem))
	r.mux.Handle("/api/v1/admin/users", owner(r.handleAdminUsers))
	r.mux.Handle("/api/v1/admin/users/", owner(r.handleAdminUserItem))
	r.mux.Handle("/api/v1/admin/teams", owner(r.handleAdminTeams))
	r.mux.Handle("/api/v1/admin/teams/", owner(r.handleAdminTeamItem))
	r.mux.Handle("/api/v1/admin/invites", owner(r.handleAdminInvites))
	r.mux.Handle("/api/v1/admin/invites/", owner(r.handleAdminInviteItem))
	r.mux.Handle("/api/v1/admin/audit", owner(r.handleAdminAudit))
	r.mux.Handle("/api/v1/admin/fonts", owner(r.handleAdminFonts))
	r.mux.Handle("/api/v1/admin/fonts/", owner(r.handleAdminFontItem))
	r.mux.Handle("/api/v1/admin/export.zip", owner(r.handleVaultExport))

	r.mux.Handle("/api/v1/insights/pending", owner(r.handleInsightsPending))

	// Pipelines (IMP-166, IMP-167). Starting one and resuming a waiting run
	// also take a run token or a resume key, without an account: those
	// handlers authenticate themselves and fall back to authed.
	r.mux.Handle("/api/v1/pipelines", authed(r.handlePipelines))
	r.mux.Handle("/api/v1/plugins", authed(r.handlePlugins))
	r.mux.Handle("/api/v1/plugins/apps", authed(r.handlePluginApps))
	r.mux.Handle("/api/v1/plugins/", authed(r.handlePluginToolCall))
	r.mux.Handle("/api/v1/layouts/", authed(r.handleLayouts))
	r.mux.Handle("/api/v1/fonts", authed(r.handleFonts))
	r.mux.Handle("/api/v1/fonts/", authed(r.handleFontFile))
	r.mux.Handle("/api/v1/attachments", authed(r.handleAttachmentList))
	r.mux.Handle("/api/v1/pipelines/", r.pipelineRoutes(authed))
	r.mux.Handle("/api/v1/runs", authed(r.handleRuns))
	r.mux.Handle("/api/v1/runs/", r.runRoutes(authed))
	// The pipeline editor (IMP-169, F4): there with the pipelines off too.
	r.mux.Handle("/api/v1/pipeline-nodes", authed(r.handlePipelineNodes))
	r.mux.Handle("/api/v1/pipeline-check", authed(r.handlePipelineCheck))
	// The IN folders (IMP-172).
	r.mux.Handle("/api/v1/in/", authed(r.handleIN))
	// The bots of the notes type: chat (IMP-191).
	r.mux.Handle("/api/v1/chat/status", authed(r.handleChatStatus))
	r.mux.Handle("/api/v1/chat/token", authed(r.handleChatToken))
	r.mux.Handle("/api/v1/chat/configure", authed(r.handleChatConfigure))
}

// handleHealth confirms the v1 mux is wired and reachable.
func (r *Router) handleHealth(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]any{
		"api":      "v1",
		"status":   "ok",
		"sse_subs": r.deps.Events.SubCount(),
	})
}
