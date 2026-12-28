// Package mcp exposes the gosidian vault as a Model Context Protocol server,
// letting agents like Claude Code read and write notes as persistent memory.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/automation"
	"github.com/gosidian/gosidian/internal/chatbot"
	"github.com/gosidian/gosidian/internal/fonts"
	"github.com/gosidian/gosidian/internal/gitsync"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/layout"
	"github.com/gosidian/gosidian/internal/marks"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/plugins"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/trash"
	"github.com/gosidian/gosidian/internal/uploadquota"
	"github.com/gosidian/gosidian/internal/vault"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type ctxKey int

const (
	tokenCtxKey       ctxKey = 1
	correlationCtxKey ctxKey = 2
	basePathCtxKey    ctxKey = 4
	sessionCtxKey     ctxKey = 5
	// checkedCtxKey holds requireToken's check of the request's bearer
	// (checkedToken), for httpContext.
	checkedCtxKey ctxKey = 6
)

// checkedToken is the token requireToken validated and narrowed, and when.
type checkedToken struct {
	tok *auth.Token
	at  time.Time
}

// tokenRecheckAfter is how old requireToken's check may be when a message
// uses it: a request whose body took longer to arrive has its bearer
// checked again, so a token revoked or narrowed meanwhile counts.
const tokenRecheckAfter = 2 * time.Second

// sessionFromContext returns the hashed id of the MCP session the message
// belongs to, or "" when it carries none (a sessionless client, the HTTP byte
// endpoints, tests). The write limiter counts per session with it (IMP-141).
func sessionFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(sessionCtxKey).(string); ok {
		return v
	}
	return ""
}

// basePathFromContext returns the mount prefix of the transport the current
// MCP session arrived on ("/mcp" on the single-port mux, "" on the legacy
// listener). Per-session in ctx rather than a Server field because Handler()
// is called once per transport and a shared field would let the last mount
// win — tickets minted over /mcp/sse would advertise the wrong endpoint.
func basePathFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(basePathCtxKey).(string); ok {
		return v
	}
	return ""
}

// generateCorrelationID returns a short random hex identifier for a message
// that carries no MCP session (protocol 2026-07-28 clients, tests). 8 hex
// chars = 32 bits = enough to disambiguate concurrent agent sessions on a
// self-hosted instance.
func generateCorrelationID() string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "noid"
	}
	return hex.EncodeToString(buf[:])
}

// sessionHash is the hashed transport session id of the message, "" when it
// carries no MCP session.
func sessionHash(ctx context.Context) string {
	if cs := server.ClientSessionFromContext(ctx); cs != nil {
		if sid := cs.SessionID(); sid != "" {
			sum := sha256.Sum256([]byte(sid))
			return hex.EncodeToString(sum[:4])
		}
	}
	return ""
}

// Server wraps a mark3labs MCPServer wired against a gosidian vault + index.
type Server struct {
	// sseServers are the HTTP+SSE transports Handler built, kept so
	// CloseStreams can end their sessions at shutdown. streams ends there
	// too: new HTTP+SSE sessions are refused from then on, and the
	// subscriptions/listen requests tied to it end.
	sseMu      sync.Mutex
	sseServers []*server.SSEServer
	streams    context.Context
	endStreams context.CancelFunc

	vault  *vault.Vault
	index  *index.Index
	tokens *auth.Store
	// calendarLinks says a note has a calendar link (SetCalendarLinks,
	// IMP-240); nil when the links are off.
	calendarLinks func(path string) bool
	// openWhenEmpty is the operator's opt-in to token-less MCP while the
	// token store is empty (SetOpenWhenEmpty, IMP-146).
	openWhenEmpty bool
	// uploadQuota caps the bytes an account uploads in a window, shared
	// with the web UI's uploads (SetUploadQuota, IMP-034); nil = no limit.
	uploadQuota  *uploadquota.Quota
	projects     *projects.Store
	trash        *trash.Bin // nil = memory_delete_project removes from disk
	audit        *audit.Log
	impl         *server.MCPServer
	limiter      *writeLimiter
	maxNoteBytes int64
	// layoutLimits and fonts are for the layout tools (SetLayout);
	// layoutSessions the designs open, under layoutMu.
	layoutLimits   layout.Limits
	fonts          *fonts.Store
	layoutMu       sync.Mutex
	layoutSessions map[string]*layoutSession
	// maxPluginResult caps a plugin tool's result ([mcp] max_plugin_result).
	maxPluginResult int64
	// pluginToolTimeout caps an agent's call of a plugin's tool ([mcp]
	// plugin_tool_timeout), stepOutputShown a step's output in
	// memory_pipelines ([mcp] max_step_output_shown).
	pluginToolTimeout time.Duration
	stepOutputShown   int
	// images are the caps of the images memory_get gives (SetImageLimits);
	// imageSlot is held while one is decoded.
	images    ImageLimits
	imageSlot chan struct{}
	// packageMaxFiles and packageMaxBytes cap a memory_ingest package
	// (IMP-116); SetPackageLimits overrides the defaults.
	packageMaxFiles int
	packageMaxBytes int64
	// shrinkPercent and shrinkMinBytes are the guard against a rewrite
	// that empties a note (SetShrinkGuard, IMP-147); a percent of 0 is off.
	shrinkPercent      int
	shrinkMinBytes     int64
	allowedUploadRoots []string
	bridgeDir          string
	// events is optional. When wired, MCP write handlers (create,
	// update, delete) publish on the `note` and `tree` topics so the
	// SPA SSE stream can invalidate caches in real time. nil keeps
	// the legacy behaviour (no announcements, the SPA polls).
	events *events.Hub
	// lintExtraAllowedTags extends the closed vocabulary checked by
	// the frontmatter-tag-unknown rule, sourced from a vault's
	// .gosidian/config.toml [lint.frontmatter_tag_vocabulary]. Empty
	// or nil means "use built-in vocabulary only" — no behaviour
	// change for vaults that do not configure it. Wired by main at
	// startup via SetLintExtraAllowedTags.
	lintExtraAllowedTags []string
	// lintHotOversizeBytes overrides the hot-oversize rule threshold;
	// <= 0 keeps the lint package default (8 KiB). Wired by main from
	// [lint] hot_oversize_bytes.
	lintHotOversizeBytes int64
	// selfImprove* gate, target and tune the self-improvement loop, wired
	// by main from config. With enabled=false (default) the
	// memory_self_improve tool rejects every call and the nudge middleware
	// stays silent. See plan 20260608-self-improve-feedback-loop.
	selfImproveEnabled       bool
	selfImproveProject       string
	selfImproveEveryN        int           // nudge cadence (tool calls); 0 disables the nudge
	selfImproveMaxPerSession int           // hard cap on nudges per session; 0 disables
	selfImproveCooldown      time.Duration // min time between nudges per session
	nudges                   *nudgeTracker
	// global* enable and name the shared global projects (skills/agents/
	// templates other projects reference). Wired by main from [global];
	// with globalEnabled=false the bootstrap merge is a no-op. See plan
	// 20260608-global-project-shared-skills.
	globalEnabled bool
	globalPublic  string
	globalPrivate string
	// anchorsEnabled is the master switch for local agent-anchor materialisation
	// (plan 20260630-agent-anchors). With anchorsEnabled=false (default) the
	// bootstrap never surfaces an anchors payload — behaviour unchanged.
	// Per-project opt-in is projects.Flags.UseAnchors.
	anchorsEnabled bool
	// waiters tracks in-flight memory_wait_changes calls (one per MCP
	// session, keyed by token id and session hash, BUG-113) so a client
	// cannot pile up blocking long-polls and exhaust connections.
	waiters sync.Map
	// discussionListen holds when each resident role of a discussion last
	// waited on it (IMP-265), for the web UI.
	discussionListen sync.Map
	// tasksRead are the tasks of each project as they were last read
	// (readTask), replaced whole at each listing.
	tasksMu   sync.Mutex
	tasksRead map[string]map[string]readTask
	// discussionSeen holds when each person last had a discussion open in
	// the web UI (listenKey(path, person)): a mention does not tell who
	// is looking at it.
	discussionSeen sync.Map
	// boardLocks are the locks of the boards of cards, by note, and of the
	// sub-tasks, by project (lockBoard, IMP-216).
	boardLocks sync.Map
	// ingestURLAllow is the URL-prefix allowlist for the memory_ingest `url`
	// source (ADR-018). Empty (default) keeps the channel disabled — the
	// allowlist is the SSRF boundary, so there is no implicit default.
	ingestURLAllow []ingestPrefix
	// ingestTickets are those of memory_ingest transfer:http, each waiting
	// for the bytes of its intent.
	ingestTickets tickets[ingestIntent]
	// ingestTicketTTL overrides the ticket lifetime; <= 0 uses the default.
	ingestTicketTTL time.Duration
	// downloadTickets are those of memory_get transfer:http, each for one
	// note (IMP-142).
	downloadTickets tickets[string]

	// automations runs the rules of database notes (IMP-127 iteration 3);
	// nil when they are off. memory_automations reads it.
	automations *automation.Engine
	// pipelines runs the pipeline notes (IMP-167); nil when [pipelines]
	// is off. pipelinesOn is the switch, known before the engine exists.
	pipelines   *pipeline.Engine
	pipelinesOn bool
	// in is the state of the IN folders (IMP-172), nil in tests.
	in *infolder.Service
	// plugins are the MCP servers whose nodes the pipelines use (IMP-168).
	plugins *plugins.Registry
	// chat keeps the bots configured in their plugins (IMP-191); nil
	// while the pipelines are off.
	chat *chatbot.Service
	// marks keeps the marks the pipelines put on notes (IMP-188); nil
	// keeps none.
	marks *marks.Store
	// pluginTools are the plugins' tools registered as tools of this server
	// (IMP-182), by name; pluginToolsKey is the set they were registered
	// from (syncPluginTools).
	pluginToolsMu  sync.Mutex
	pluginTools    map[string]pluginTool
	pluginToolsKey string
	// accessResolver maps an OAuth access token (internal/oauth) to the grant
	// it was issued for; nil when OAuth is off. Consulted only for bearers the
	// static token store does not know.
	accessResolver func(plaintext string) (*auth.Token, bool)
	// git is the git sync, for the versions of a note; nil without one.
	git *gitsync.Sync
	// principalResolver maps a token's OwnerUserID to that account's authz
	// principal (role) so a token can never outrun the account it belongs to:
	// see effectiveToken (BUG-055). nil (tests, deployments without web
	// accounts) leaves the token's own scope as the only gate.
	principalResolver func(userID string) (authz.Principal, bool)
	// accounts lists the enabled web accounts, for the people a discussion
	// may mention (those that read its project); nil, none.
	accounts func() []Account
	// oauthChallenge is the WWW-Authenticate value advertised on 401 when the
	// OAuth authorization server is enabled (carries resource_metadata so
	// clients can discover it); empty falls back to the plain realm.
	oauthChallenge string
	// dnsRebindingOff disables mcp-go's DNS-rebinding guard on both MCP
	// transports (403 for a request that arrived on a loopback-bound
	// connection with a Host header that is not a localhost value). The zero
	// value keeps the guard on; only a same-host reverse proxy that forwards
	// over 127.0.0.1 while preserving the public Host header needs it off.
	// Wired by main from [mcp] disable_dns_rebinding_protection.
	dnsRebindingOff bool
}

// SetEvents wires the SSE hub used to broadcast note/tree changes
// from MCP write handlers. The publisher path is best-effort — a nil
// hub no-ops, and a slow subscriber loses events under the hub's
// drop-oldest policy rather than back-pressuring the writer.
func (s *Server) SetEvents(h *events.Hub) {
	s.events = h
}

// SetLintExtraAllowedTags installs the per-vault extension to the
// frontmatter-tag-unknown rule's closed vocabulary. The list is the raw
// extra_allowed entries from the vault's config; the lint package
// validates and dedupes them. Pass nil to revert to built-in only.
func (s *Server) SetLintExtraAllowedTags(extra []string) {
	s.lintExtraAllowedTags = extra
}

// SetLintHotOversizeLimit overrides the hot-oversize lint threshold in
// bytes. Values <= 0 keep the lint package default.
func (s *Server) SetLintHotOversizeLimit(bytes int64) {
	s.lintHotOversizeBytes = bytes
}

// SetSelfImprove configures the agent-sourced self-improvement loop: the
// master switch and the target project for raw insights. With enabled=false
// (default) memory_self_improve rejects every call. An empty project keeps
// the built-in default ("insights").
func (s *Server) SetSelfImprove(enabled bool, project string) {
	s.selfImproveEnabled = enabled
	if project != "" {
		s.selfImproveProject = project
	}
}

// SetSelfImproveNudge configures the periodic nudge (Phase 2): a nudge is
// appended to a tool result every everyN calls, at most maxPerSession times
// per session, throttled by cooldown. Zero everyN or maxPerSession disables
// the nudge while leaving the memory_self_improve tool usable.
func (s *Server) SetSelfImproveNudge(everyN, maxPerSession int, cooldown time.Duration) {
	s.selfImproveEveryN = everyN
	s.selfImproveMaxPerSession = maxPerSession
	s.selfImproveCooldown = cooldown
}

// SetGlobal configures the shared global projects: the master switch and the
// public/private project names. With enabled=false the bootstrap global merge
// is a no-op.
func (s *Server) SetGlobal(enabled bool, public, private string) {
	s.globalEnabled = enabled
	s.globalPublic = public
	s.globalPrivate = private
}

// SetAgentAnchors configures the master switch for local agent-anchor
// materialisation. With enabled=false (default) the bootstrap never returns an
// anchors payload. Per-project opt-in is projects.Flags.UseAnchors.
func (s *Server) SetAgentAnchors(enabled bool) {
	s.anchorsEnabled = enabled
}

// SetDNSRebindingProtection toggles mcp-go's DNS-rebinding guard on both
// MCP transports. On by default; see dnsRebindingOff.
func (s *Server) SetDNSRebindingProtection(enabled bool) {
	s.dnsRebindingOff = !enabled
}

// SetAccessTokenResolver installs the OAuth access-token resolver (IMP-092).
// Bearers that are not static tokens are handed to fn; a hit yields the
// grant the token was minted for, which then authorizes the call exactly
// like a static token with the same projects and scopes.
func (s *Server) SetAccessTokenResolver(fn func(plaintext string) (*auth.Token, bool)) {
	s.accessResolver = fn
}

// SetPrincipalResolver installs the lookup from a token's OwnerUserID to the
// account's authz principal; a miss means the account is gone or disabled.
// With it set, every bearer owned by a non-owner account is narrowed on each
// request to what that account may currently read and write (BUG-055).
func (s *Server) SetPrincipalResolver(fn func(userID string) (authz.Principal, bool)) {
	s.principalResolver = fn
}

// Account is an enabled web account: its name and its authz principal.
type Account struct {
	Name      string
	Principal authz.Principal
}

// SetAccounts installs the list of the enabled web accounts: a discussion
// may mention, and tell, those that read its project (IMP-265).
func (s *Server) SetAccounts(fn func() []Account) {
	s.accounts = fn
}

// SetOAuthChallenge sets the WWW-Authenticate value sent on 401 responses
// from every MCP endpoint (transports and byte endpoints), e.g. the one
// oauth.Server.Challenge builds with resource_metadata and scope.
func (s *Server) SetOAuthChallenge(challenge string) {
	s.oauthChallenge = challenge
}

// wwwAuthenticate is the 401 challenge shared by every MCP endpoint.
func (s *Server) wwwAuthenticate() string {
	if s.oauthChallenge != "" {
		return s.oauthChallenge
	}
	return `Bearer realm="gosidian"`
}

// publishNoteChange broadcasts a note-level write (create/update/
// delete) on the `note` topic. For mutations that change the tree
// shape (create, delete, rename) the tree topic is published too so
// the SPA sidebar invalidates its cache. Best-effort: no error
// surfaced to the caller, and slow subscribers lose events under the
// hub's drop-oldest policy.
func (s *Server) publishNoteChange(action, path string, etag string, treeAffected bool) {
	if s.events == nil {
		return
	}
	payload := map[string]any{
		"action": action,
		"path":   path,
		"source": "mcp",
	}
	if etag != "" {
		payload["etag"] = etag
	}
	s.events.Publish(events.TopicNote, payload)
	if treeAffected {
		s.events.Publish(events.TopicTree, payload)
	}
}

// publishTreeChange broadcasts a project-level mutation (rename/delete of a
// whole project) on the tree topic only: there is no single note to point
// at, but the sidebar and memory_wait_changes still need to learn that the
// tree changed shape.
func (s *Server) publishTreeChange(action, path string, extra map[string]any) {
	if s.events == nil {
		return
	}
	payload := map[string]any{"action": action, "path": path, "source": "mcp"}
	for k, v := range extra {
		payload[k] = v
	}
	s.events.Publish(events.TopicTree, payload)
}

// publishSidebar tells the web UI that a project appeared, changed or went
// away, on the sidebar topic its project list listens to: the same event
// the web UI's own project endpoints send.
func (s *Server) publishSidebar(action, project string) {
	if s.events == nil {
		return
	}
	s.events.Publish(events.TopicSidebar, map[string]any{"action": action, "project": project})
}

// publishRename broadcasts a note move as a delete of the old path plus a
// create of the new one — the two actions every subscriber already handles —
// followed by an update for each note whose links were rewritten.
func (s *Server) publishRename(from, to string, rewritten []string) {
	s.publishNoteChange("delete", from, "", true)
	etag := ""
	if fresh, err := s.vault.Load(to); err == nil {
		etag = fresh.ETag()
	}
	s.publishNoteChange("create", to, etag, true)
	for _, p := range rewritten {
		if p != to && p != from {
			s.publishNoteChange("update", p, "", false)
		}
	}
}

// SetProjects wires the per-project flag store. When non-nil, projects with
// HiddenFromMCP=true are filtered out of list-style tools and rejected with
// an explicit "hidden by config" error when a tool receives the project name
// directly. nil = no per-project visibility filter (current behaviour).
func (s *Server) SetProjects(p *projects.Store) {
	s.projects = p
}

// SetTrash wires the trash bin: memory_delete_project then moves the project
// there, restorable from the web UI, as the web UI's delete does. nil keeps
// deleting from disk.
func (s *Server) SetTrash(b *trash.Bin) { s.trash = b }

// SetUploadQuota wires the upload quota shared with the web UI (IMP-034).
func (s *Server) SetUploadQuota(q *uploadquota.Quota) { s.uploadQuota = q }

// reserveUpload counts n bytes of an upload against the caller's account
// (IMP-034). A refusal means nothing may be stored; otherwise refund gives
// the bytes back when the store fails.
func (s *Server) reserveUpload(tok *auth.Token, n int64) (refund func(), refusal *uploadquota.Refusal) {
	key := uploadKey(tok)
	if r := s.uploadQuota.Reserve(key, n); r != nil {
		return func() {}, r
	}
	return func() { s.uploadQuota.Refund(key, n) }, nil
}

// uploadKey is the account an upload by tok counts against.
func uploadKey(tok *auth.Token) string {
	if tok == nil {
		return uploadquota.Key("", "")
	}
	return uploadquota.Key(tok.OwnerUserID, tok.ID)
}

// SetOpenWhenEmpty lets MCP answer without a token while the token store
// holds none, as admin ([mcp] open, GOSIDIAN_MCP_OPEN). Off by default: an
// empty store used to open MCP to whoever reached the port (IMP-146).
func (s *Server) SetOpenWhenEmpty(open bool) { s.openWhenEmpty = open }

// openMode reports whether a request without a token runs as admin: with
// no token store at all (tests, in-process use), or with the operator's
// opt-in while the store is empty. Read at every request, so the first
// token created closes it.
func (s *Server) openMode() bool {
	return s.tokens == nil || (s.openWhenEmpty && s.tokens.Empty())
}

// SetWriteLimits configures the write/minute cap of an MCP session (a token's
// sessions share tokenLimitFactor times that) and the per-note size cap.
// Pass zero values to keep the defaults already set in New().
func (s *Server) SetWriteLimits(perMinute int, maxNoteBytes int64) {
	if perMinute > 0 {
		s.limiter = newWriteLimiter(perMinute)
	}
	if maxNoteBytes > 0 {
		s.maxNoteBytes = maxNoteBytes
	}
}

// SetPluginResultLimit configures the bytes of a plugin tool's result an
// agent may get. Zero keeps the default, 1 MiB.
func (s *Server) SetPluginResultLimit(n int64) {
	if n > 0 {
		s.maxPluginResult = n
	}
}

// SetPluginToolTimeout configures the longest an agent's call of a
// plugin's tool may take, within the plugin's own timeout. Zero keeps the
// default, 2 minutes.
func (s *Server) SetPluginToolTimeout(d time.Duration) {
	if d > 0 {
		s.pluginToolTimeout = d
	}
}

// SetStepOutputShown configures how many bytes of a step's output
// memory_pipelines shows. Zero keeps the default, 4 KiB.
func (s *Server) SetStepOutputShown(n int) {
	if n > 0 {
		s.stepOutputShown = n
	}
}

// SetPackageLimits configures the caps of a memory_ingest package: its
// files, and its size unpacked. Zero keeps the defaults.
func (s *Server) SetPackageLimits(maxFiles int, maxBytes int64) {
	if maxFiles > 0 {
		s.packageMaxFiles = maxFiles
	}
	if maxBytes > 0 {
		s.packageMaxBytes = maxBytes
	}
}

// SetShrinkGuard sets the guard against a rewrite that empties a note: a
// content under percent % of a note of at least minBytes is refused unless
// the call allows it. A percent of 0 or less turns the guard off; above 100
// it is 100.
func (s *Server) SetShrinkGuard(percent int, minBytes int64) {
	s.shrinkPercent = min(max(percent, 0), 100)
	s.shrinkMinBytes = max(minBytes, 0)
}

// ToolCount is how many tools the server registered: /healthz reports it,
// so a rebuild can be checked for a new tool without reconnecting a client
// (IMP-030).
func (s *Server) ToolCount() int {
	return len(s.impl.ListTools())
}

// SetAllowedUploadRoots configures the filesystem roots from which the
// source_path upload parameter is allowed to read. The vault root is always
// implicitly allowed and does not need to be listed.
func (s *Server) SetAllowedUploadRoots(roots []string) {
	s.allowedUploadRoots = roots
}

// SetBridgeDir configures the staging directory for bridge_filename uploads
// (IMP-059): an agent stages a file there cheaply (via a shared mount) and
// references it by bare filename; the server reads and consumes it. Empty
// disables the feature. The dir is automatically an allowed source_path root.
func (s *Server) SetBridgeDir(dir string) { s.bridgeDir = dir }

// SetIngestURLAllowlist configures the URL prefixes the memory_ingest `url`
// source may fetch from (ADR-018). Empty keeps the channel disabled: the
// allowlist is the SSRF boundary, so every prefix — including private-network
// ones like an internal screenshot service — must be an explicit choice.
// Entries are parsed up front; a malformed one is an error rather than a
// silently-ignored (or silently-permissive) prefix.
func (s *Server) SetIngestURLAllowlist(prefixes []string) error {
	parsed := make([]ingestPrefix, 0, len(prefixes))
	for _, raw := range prefixes {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		p, err := parseIngestPrefix(raw)
		if err != nil {
			return fmt.Errorf("ingest url allowlist: %w", err)
		}
		parsed = append(parsed, p)
	}
	s.ingestURLAllow = parsed
	return nil
}

// BridgeDir returns the configured staging directory (empty when unset).
func (s *Server) BridgeDir() string { return s.bridgeDir }

// effectiveUploadRoots returns the allowed roots with the vault root prepended
// and the bridge dir (when set) appended.
func (s *Server) effectiveUploadRoots() []string {
	roots := append([]string{s.vault.Root}, s.allowedUploadRoots...)
	if s.bridgeDir != "" {
		roots = append(roots, s.bridgeDir)
	}
	return roots
}

// SetAuditLog wires the audit sink for mutating tool handlers.
func (s *Server) SetAuditLog(a *audit.Log) { s.audit = a }

// auditWrite records a mutating MCP operation. Token id from ctx if any.
// The actor field carries the human-friendly token name plus a session
// correlation id so multiple operations from the same MCP session can be
// grouped at retrospect time.
func (s *Server) auditWrite(ctx context.Context, action audit.Action, path, to string, size int64) {
	tok := s.tokenFromContext(ctx)
	// What a run's token writes, the gate of its team's task reads (IMP-195).
	if tok != nil && tok.Kind == auth.KindRun && tok.RunID != "" && s.pipelines != nil {
		s.pipelines.RunWrote(tok.RunID, path)
		s.pipelines.RunWrote(tok.RunID, to)
	}
	if s.audit == nil {
		return
	}
	tokenID := ""
	tokenName := ""
	if tok != nil {
		tokenID = tok.ID
		tokenName = tok.Name
	}
	if cid := correlationIDFromContext(ctx); cid != "" {
		if tokenName != "" {
			tokenName = tokenName + "@" + cid
		} else {
			tokenName = "@" + cid
		}
	}
	_ = s.audit.Write(audit.Entry{
		Source: audit.SourceMCP,
		Token:  tokenID,
		Actor:  tokenName,
		Action: action,
		Path:   path,
		To:     to,
		Size:   size,
	})
}

// correlationIDFromContext returns the per-session id, or empty string when
// the request didn't go through an HTTP transport (tests).
func correlationIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(correlationCtxKey).(string); ok {
		return v
	}
	return ""
}

// Version is the release version advertised as serverInfo.version in the
// initialize handshake. Set by cmd/gosidian/main.go before New, like
// apiv1.Version, so the handshake matches /healthz.
var Version = "dev"

// Tokens is the server's token store: nil when it runs without one.
func (s *Server) Tokens() *auth.Store { return s.tokens }

// New builds an MCP server exposing the given vault and index. Tools are
// registered immediately; the server is not yet listening. With tokens,
// Bearer-token auth is enforced on both transports and the byte endpoints,
// unless open mode lets an empty store through (openMode).
func New(v *vault.Vault, idx *index.Index, tokens *auth.Store) *Server {
	s := &Server{
		vault:           v,
		index:           idx,
		tokens:          tokens,
		limiter:         newWriteLimiter(60),
		maxNoteBytes:    1 << 20,
		maxPluginResult: defaultMaxPluginResult,
		// The two below: SetPluginToolTimeout, SetStepOutputShown.
		pluginToolTimeout: defaultPluginToolTimeout,
		stepOutputShown:   defaultStepOutputShown,
		images:            defaultImageLimits,
		imageSlot:         make(chan struct{}, 1),
		packageMaxFiles:   500,
		packageMaxBytes:   20 << 20,
		shrinkPercent:     10,
		shrinkMinBytes:    1024,
		nudges:            newNudgeTracker(),
		// SetSelfImprove keeps it on an empty project.
		selfImproveProject: "insights",
	}
	s.streams, s.endStreams = context.WithCancel(context.Background())
	// The self-improve nudge middleware is bound to s, so s must exist
	// before NewMCPServer captures it. s.impl is assigned right after and
	// is only dereferenced at tool-call time, by which point it is set.
	// The plugins' tools (IMP-182) follow plugins.json, which the CLI writes
	// from another process: they are registered again, when it changed,
	// before the server lists or calls its tools.
	hooks := &server.Hooks{}
	hooks.AddBeforeListTools(func(context.Context, any, *mcp.ListToolsRequest) { s.syncPluginTools() })
	hooks.AddBeforeCallTool(func(context.Context, any, *mcp.CallToolRequest) { s.syncPluginTools() })
	s.impl = server.NewMCPServer(
		"gosidian",
		Version,
		server.WithHooks(hooks),
		server.WithToolCapabilities(true),
		server.WithToolHandlerMiddleware(instrumentMiddleware),
		server.WithToolHandlerMiddleware(recoverMiddleware),
		server.WithToolHandlerMiddleware(s.selfImproveNudgeMiddleware),
		server.WithToolHandlerMiddleware(s.unknownArgsMiddleware),
		server.WithToolHandlerMiddleware(callNotesMiddleware),
		// Per-token tool profile: applied to tools/list and enforced on
		// tools/call by mcp-go (access-control boundary, not cosmetic).
		server.WithToolFilter(s.filterToolsByProfile),
	)
	s.registerTools()
	s.registerResourcesAndPrompts()
	return s
}

// Handler returns an http.Handler exposing both MCP HTTP transports and the
// sibling byte endpoints, ready to be mounted on any mux under basePath:
//
//   - <basePath>          Streamable HTTP (POST JSON-RPC). GET answers 405:
//     gosidian sends nothing server→client on its own — change events travel
//     inside memory_wait_changes. The one long-lived request is the
//     subscriptions/listen of protocol 2026-07-28 (endListensOnClose).
//   - <basePath>/sse      HTTP+SSE, the legacy transport, kept for older
//     clients; <basePath>/message carries its client→server messages.
//   - <basePath>/upload, /download, /append, /ingest/<ticket>,
//     /in-upload/<id>  byte endpoints.
//
// basePath is the prefix the transports announce to clients (the SSE
// handshake ships back the /message URL to POST to; tickets advertise the
// /ingest/ URL). Pass "" for the legacy standalone listener: it stays
// SSE-only because Streamable HTTP needs a non-empty exact path to route on.
//
// Both transports share one context func (bearer → token, correlation id,
// basePath) and one bearer guard: a request without a
// valid bearer gets 401, unless openMode (no token store, or the operator's
// opt-in while it is empty). Each invocation constructs fresh
// transport servers — obtain one handler per mount point.
//
// The mux must route both the exact prefix and the prefix subtree to this
// handler WITHOUT StripPrefix: the transports match r.URL.Path exactly.
func (s *Server) Handler(basePath string) http.Handler {
	ctxFn := s.httpContext(basePath)
	opts := []server.SSEOption{
		server.WithSSEContextFunc(ctxFn),
		server.WithSSEDisableLocalhostProtection(s.dnsRebindingOff),
		server.WithSSEMaxRequestBodyBytes(s.requestBodyCap()),
	}
	if basePath != "" {
		opts = append(opts, server.WithStaticBasePath(basePath))
	}
	sse := server.NewSSEServer(s.impl, opts...)
	s.sseMu.Lock()
	s.sseServers = append(s.sseServers, sse)
	s.sseMu.Unlock()

	mux := http.NewServeMux()
	// Sibling HTTP upload endpoint at <basePath>/upload, sharing the MCP
	// bearer auth (IMP-059): agents POST file bytes over HTTP instead of
	// pushing them through the model context as base64.
	mux.HandleFunc(basePath+"/upload", s.handleHTTPUpload)
	// Read-side twin: GET the raw bytes of a note with the same bearer, so a
	// large note reaches the agent's disk without crossing the model context
	// (IMP-081).
	mux.HandleFunc(basePath+"/download", s.handleHTTPDownload)
	// The same without a bearer: a single-use ticket minted by memory_get
	// transfer:"http" (IMP-142).
	mux.HandleFunc(basePath+"/download/", s.handleDownloadTicketRedeem)
	// Append-only write endpoint for scripts that hold a bearer but no MCP
	// session (Claude Code hooks, IMP-094); same pipeline as memory_append.
	mux.HandleFunc(basePath+"/append", s.handleHTTPAppend)
	// Note listing for local read-only mirrors, per project, opt-in (IMP-102).
	mux.HandleFunc(basePath+"/manifest", s.handleHTTPManifest)
	// Single-use ticket redemption for memory_ingest transfer:http (ADR-018).
	// No bearer here: the unguessable ticket id, bound to the minting token,
	// is the credential.
	mux.HandleFunc(basePath+"/ingest/", s.handleIngestTicketRedeem)
	// The pieces of an upload into IN by an agent (IMP-172 phase 5b): the
	// upload's ticket from memory_in_upload is the bearer.
	mux.HandleFunc(basePath+"/in-upload/", s.handleINUploadHTTP)
	if basePath != "" {
		streamable := server.NewStreamableHTTPServer(s.impl,
			server.WithHTTPContextFunc(ctxFn),
			server.WithDisableStreaming(true),
			server.WithDisableLocalhostProtection(s.dnsRebindingOff),
			server.WithMaxRequestBodyBytes(s.requestBodyCap()),
		)
		// Exact path only: the subtree below stays with the SSE server.
		mux.Handle(basePath, s.transport(s.endListensOnClose(streamable)))
	}
	mux.Handle("/", s.transport(s.refuseStreamsWhenClosed(sse)))
	return mux
}

// requestBodyCap bounds the body of a JSON-RPC request, on both
// transports. mcp-go puts 4 MiB since 1.5, under what a tool takes in its
// arguments: base64 data up to an attachment (uploads.max_attachment_bytes,
// 10 MiB by default) or a package (mcp.package_max_bytes, 20 MiB), a note's
// body (mcp.max_note_bytes) with JSON's escapes, six bytes at most for one.
// The bound is the largest of them and 1 MiB for the rest of the request,
// so it follows those settings, which are read before the handler is made.
func (s *Server) requestBodyCap() int64 {
	data := max(attach.MaxBytes(), s.packageMaxBytes)
	return max(int64(base64.StdEncoding.EncodedLen(int(data))), 6*s.maxNoteBytes) + 1<<20
}

// refuseStreamsWhenClosed answers 503 to a new HTTP+SSE stream once
// CloseStreams ran: a request already in flight at shutdown would otherwise
// open a session the shutdown then waits on (BUG-069).
func (s *Server) refuseStreamsWhenClosed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && s.streams.Err() != nil {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "gosidian is shutting down", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// endListensOnClose ends a subscriptions/listen request when CloseStreams
// runs, or at once if it arrives afterwards. From protocol 2026-07-28 the
// listen is a POST that mcp-go holds open until its request context ends, so
// a graceful shutdown would wait its whole timeout on it (BUG-072). Either
// way the client sees the stream end after the acknowledgement, as when the
// shutdown timeout cut it, and opens it again on the next process. The
// Mcp-Method header is enough to spot it: mcp-go refuses a modern request
// whose header and body disagree.
func (s *Server) endListensOnClose(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get(mcp.HeaderMethod) != string(mcp.MethodSubscriptionsListen) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(s.streams, cancel)()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// CloseStreams ends every HTTP+SSE session and subscriptions/listen request
// of the handlers built so far and refuses new ones. Neither kind of stream
// goes idle, so without this a graceful shutdown waits its whole timeout with
// the port already closed (BUG-069, BUG-072). Idempotent.
func (s *Server) CloseStreams() {
	s.endStreams()
	s.sseMu.Lock()
	servers := append([]*server.SSEServer(nil), s.sseServers...)
	s.sseMu.Unlock()
	for _, sse := range servers {
		sse.CloseSessions()
	}
}

// httpContext returns the per-message context decorator shared by both HTTP
// transports: the session's hash and correlation id, the mount prefix the
// message arrived on (tickets advertise it), and the bearer token when
// valid. mcp-go invokes it once per JSON-RPC message with the client
// session already in ctx.
//
// The correlation id tags one MCP session's tool calls in the audit log,
// in git auto-commit messages and in the self-improve nudge budget. A
// random id minted here, once per message, tagged nothing (BUG-053): it is
// the hash of the transport session id instead, stable for the life of an
// SSE connection or of a Streamable HTTP Mcp-Session-Id, and hashed
// because the raw SSE session id authorises POSTs on the message endpoint
// and must not land in a log line. A sessionless message gets a fresh
// random id.
func (s *Server) httpContext(basePath string) func(ctx context.Context, r *http.Request) context.Context {
	return func(ctx context.Context, r *http.Request) context.Context {
		id := sessionHash(ctx)
		if id != "" {
			ctx = context.WithValue(ctx, sessionCtxKey, id)
		} else {
			id = generateCorrelationID()
		}
		ctx = context.WithValue(ctx, correlationCtxKey, id)
		ctx = context.WithValue(ctx, basePathCtxKey, basePath)
		// requireToken's check is in ctx, which both transports build from
		// the request's context: a fresh one is used as it is. An old one
		// (a slow body: Streamable HTTP reads it all first) is done again,
		// and so is the bearer of a request no requireToken guarded, with
		// no token store.
		var tok *auth.Token
		if c, ok := ctx.Value(checkedCtxKey).(checkedToken); ok && time.Since(c.at) < tokenRecheckAfter {
			tok = c.tok
		} else {
			tok = s.authenticate(r)
		}
		if tok != nil {
			ctx = context.WithValue(ctx, tokenCtxKey, tok)
		}
		return ctx
	}
}

// transport wraps a transport handler with what both share: the bearer guard
// (decided at each request: see openMode), and X-Accel-Buffering: no, which tells
// nginx-style proxies not to buffer the response — an SSE stream held in a
// proxy buffer never reaches the client.
func (s *Server) transport(next http.Handler) http.Handler {
	if s.tokens != nil {
		next = s.requireToken(next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Accel-Buffering", "no")
		next.ServeHTTP(w, r)
	})
}

// authDenial says why a request carried no usable token, so the response can
// tell a wrong token from a valid one whose account lost its access.
type authDenial int

const (
	// denyInvalid: no bearer, or one that is unknown, revoked or expired.
	denyInvalid authDenial = iota
	// denyOwnerGone: a valid token whose owning account was deleted or
	// disabled.
	denyOwnerGone
	// denyNoAccess: a valid token whose owning account can read no project.
	denyNoAccess
)

// authenticate extracts and validates a Bearer token, returning nil on any
// failure. Callers decide whether to enforce.
func (s *Server) authenticate(r *http.Request) *auth.Token {
	tok, _ := s.authenticateWhy(r)
	return tok
}

// authenticateWhy is authenticate plus the reason for a nil token.
func (s *Server) authenticateWhy(r *http.Request) (*auth.Token, authDenial) {
	if s.openMode() {
		return auth.AdminToken(), denyInvalid
	}
	raw := auth.ExtractBearer(r.Header.Get("Authorization"))
	if raw == "" {
		return nil, denyInvalid
	}
	if tok, err := s.tokens.Validate(raw); err == nil {
		return s.effectiveTokenWhy(tok)
	}
	if s.accessResolver != nil {
		if tok, ok := s.accessResolver(raw); ok {
			return s.effectiveTokenWhy(tok)
		}
	}
	return nil, denyInvalid
}

// denyAuth writes the refusal for a request authenticateWhy turned down. A
// wrong token keeps the plain 401. A valid token whose owner no longer
// resolves is a 401 invalid_token, and one whose account can read nothing is
// a 403 insufficient_scope, both saying why (RFC 6750 §3.1) so a client or
// an operator can tell them apart. jsonBody selects the byte endpoints'
// {"error": ...} shape over the transport's text/plain.
func (s *Server) denyAuth(w http.ResponseWriter, why authDenial, jsonBody bool) {
	status, code, msg := http.StatusUnauthorized, "", "missing or invalid bearer token"
	switch why {
	case denyOwnerGone:
		code, msg = "invalid_token", "token owner not found or disabled"
	case denyNoAccess:
		status, code, msg = http.StatusForbidden, "insufficient_scope", "the account that owns this token has no readable project"
	}
	challenge := s.wwwAuthenticate()
	if code != "" {
		challenge += fmt.Sprintf(`, error=%q, error_description=%q`, code, msg)
	}
	w.Header().Set("WWW-Authenticate", challenge)
	if jsonBody {
		writeJSONError(w, status, msg)
		return
	}
	if code == "" {
		msg = "unauthorized"
	}
	http.Error(w, msg, status)
}

// effectiveToken narrows a validated token to the live access of the account
// that owns it. A token records the projects and scopes granted at creation
// (or at OAuth consent); the account's project access can shrink afterwards
// — a membership removed or downgraded to read, member_scope switched, a
// project made private — and nothing rewrites the token, so the runtime
// re-derives the effective scope on every request instead:
//
//   - tokens without an owner (CLI/admin) or owned by the owner account keep
//     their scope unchanged;
//   - an owner that no longer resolves (deleted/disabled) fails closed (nil);
//   - otherwise the project list becomes the declared list — or every project
//     when the record is unscoped — filtered by CanAccessProject, the write
//     scope is dropped when the account may write none of them, and narrowed
//     per project when it may write only some (Token.AllowsWrite);
//   - an account left with no readable project is refused (nil): an empty
//     project list would otherwise mean "admin".
//
// The result is a copy; the stored record is never modified.
func (s *Server) effectiveToken(tok *auth.Token) *auth.Token {
	eff, _ := s.effectiveTokenWhy(tok)
	return eff
}

// effectiveTokenWhy is effectiveToken plus the reason for a nil result, which
// is also logged: the client only sees the category, the log has the token.
func (s *Server) effectiveTokenWhy(tok *auth.Token) (*auth.Token, authDenial) {
	if tok == nil {
		return nil, denyInvalid
	}
	if tok.OwnerUserID == "" || s.principalResolver == nil {
		return tok, denyInvalid
	}
	princ, ok := s.principalResolver(tok.OwnerUserID)
	if !ok {
		slog.Info("mcp.auth refused: token owner not found or disabled", "token", tok.ID, "owner", tok.OwnerUserID)
		return nil, denyOwnerGone
	}
	eff, err := authz.NarrowToken(tok, princ, s.projects.AccessConfig(), s.vault.ProjectNames)
	if errors.Is(err, authz.ErrNoAccess) {
		slog.Info("mcp.auth refused: token owner has no readable project", "token", tok.ID, "owner", tok.OwnerUserID)
		return nil, denyNoAccess
	}
	if err != nil {
		return nil, denyInvalid
	}
	return eff, denyInvalid
}

// requireToken enforces Bearer auth at the HTTP layer before any transport
// handshake, and passes its check on in the request's context, where
// httpContext finds it: a request's bearer is validated and narrowed to its
// account's access once, not twice (IMP-248), unless its body was slow.
func (s *Server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok, why := s.authenticateWhy(r)
		if tok == nil {
			s.denyAuth(w, why, false)
			return
		}
		checked := checkedToken{tok: tok, at: time.Now()}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), checkedCtxKey, checked)))
	})
}

// tokenFromContext returns the authenticated token from ctx, or an admin
// token in open mode (see openMode).
func (s *Server) tokenFromContext(ctx context.Context) *auth.Token {
	if tok, ok := ctx.Value(tokenCtxKey).(*auth.Token); ok && tok != nil {
		return tok
	}
	if s.openMode() {
		return auth.AdminToken()
	}
	// Should not happen: auth middleware would have rejected the request.
	return nil
}
