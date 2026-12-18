// Package server wires the v2.0 HTTP surface: the Vue SPA shell at /,
// the embedded Vite assets at /static/dist/*, the REST API under
// /api/v1/*, and the MCP transports at /mcp and /mcp/*. The legacy HTMX
// templates + per-page handlers were retired at the v2.0 cutover;
// see docs/migration-v2.md for the downgrade path.
package server

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/gitsync"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/metrics"
	"github.com/gosidian/gosidian/internal/vault"
)

type Server struct {
	vault   *vault.Vault
	index   *index.Index
	mux     *http.ServeMux
	gitSync *gitsync.Sync

	// Build + runtime info, populated by SetBuildInfo for /healthz.
	version   string
	gitSyncOn bool
	// mcpTools counts the MCP server's tools for /healthz (IMP-030); nil
	// leaves the field out.
	mcpTools func() int

	// vaultFileAuthz gates /vault-files/ (ADR-022, BUG-031). It returns 0 to
	// allow, or the HTTP status to answer with (401 unauthenticated, 404 when
	// the principal must not learn the file exists). Injected by main from the
	// api/v1 router — this package cannot import it. nil fails closed.
	vaultFileAuthz func(r *http.Request, rel string) int
	// healthDetails says whether a /healthz request may see the vault path,
	// the note count and git's last error (IMP-160, S2-10). nil: never.
	healthDetails func(r *http.Request) bool
	// inOpen opens a file of an IN folder, a source's too (IMP-172); nil
	// opens the disk's only.
	inOpen func(ctx context.Context, rel string) (io.ReadSeekCloser, vault.INEntry, error)
}

// SetINOpener installs how a file of an IN folder is opened: through the
// IN folders' state, which reads a source's files from their source.
func (s *Server) SetINOpener(fn func(ctx context.Context, rel string) (io.ReadSeekCloser, vault.INEntry, error)) {
	s.inOpen = fn
}

// SetHealthDetailsAuthorizer installs the check of /healthz's details: true
// for a request carrying the owner's credentials. nil keeps them private.
func (s *Server) SetHealthDetailsAuthorizer(fn func(r *http.Request) bool) {
	s.healthDetails = fn
}

// SetVaultFileAuthorizer installs the /vault-files/ gate. See vaultFileAuthz.
func (s *Server) SetVaultFileAuthorizer(fn func(r *http.Request, rel string) int) {
	s.vaultFileAuthz = fn
}

// New wires the minimal HTTP surface for v2.0. Only the SPA shell,
// Vite-fingerprinted assets, /healthz, /metrics and /vault-files/ are
// registered up front; /api/v1/* and /mcp/*
// arrive through MountAPIv1 / MountMCP after the dependencies are
// built in cmd/gosidian/main.go.
//
// Earlier signatures took (tokens, configPath, webauth) for the HTML
// flows; those parameters were dropped at the v2.0 cutover because
// the SPA carries Bearer-token auth on /api/v1/* and MCP runs its
// own auth. We keep the (vault, idx) pair so /healthz can report
// note counts and /vault-files/ can resolve attachment paths.
func New(v *vault.Vault, idx *index.Index) *Server {
	s := &Server{
		vault: v,
		index: idx,
		mux:   http.NewServeMux(),
	}

	s.mux.HandleFunc("/healthz", s.handleHealth)
	s.mux.Handle("/metrics", metrics.Handler())
	s.mux.HandleFunc("/static/dist/", s.handleSpaStatic)
	s.mux.HandleFunc("/vault-files/", s.handleVaultFile)
	// SPA catch-all on `/` — handles every unmatched route so Vue
	// Router (history mode) can take over: refreshing /notes/foo or
	// /admin/users returns the shell HTML, the client-side router
	// resolves the route, and the matching view paints.
	s.mux.HandleFunc("/", s.handleSPA)
	return s
}

// SetBuildInfo records metadata exposed through /healthz. Called by
// main after construction.
func (s *Server) SetBuildInfo(version string, gitSyncEnabled bool) {
	s.version = version
	s.gitSyncOn = gitSyncEnabled
}

// SetMCPToolCount wires the count of MCP tools that /healthz reports.
func (s *Server) SetMCPToolCount(count func() int) {
	s.mcpTools = count
}

// SetGitSync wires the git-sync helper used by /healthz to report
// pull/commit health.
func (s *Server) SetGitSync(g *gitsync.Sync) {
	s.gitSync = g
}

// MountAPIv1 wires the REST API under /api/v1/. Called once at
// startup with a fully-built apiv1.Router.
func (s *Server) MountAPIv1(handler http.Handler) {
	s.mux.Handle("/api/v1/", handler)
}

// MountMCP wires the MCP transports under /mcp: the exact path serves
// Streamable HTTP, the /mcp/ subtree carries /mcp/sse, /mcp/message and
// the byte endpoints. Both patterns are required — with only the subtree
// registered, http.ServeMux answers a POST on /mcp with a 301 to /mcp/,
// which MCP clients do not follow. The handler must be configured with a
// basePath that matches the mount prefix (see internal/mcp.Server.Handler)
// so the SSE handshake announces the correct /mcp/message URL — otherwise
// clients fall back to "SSE streaming not supported" because their POST
// 404s on the mux.
func (s *Server) MountMCP(handler http.Handler) {
	s.mux.Handle("/mcp", handler)
	s.mux.Handle("/mcp/", handler)
}

// MountOAuth wires the OAuth authorization-server endpoints (IMP-092) at the
// exact paths the handler serves: the RFC 8414 / RFC 9728 discovery documents
// under /.well-known/ and the /oauth/* endpoints. Registered individually so
// the SPA keeps its /oauth/consent route; every other /.well-known/* path
// falls through to handleSPA, which answers 404.
func (s *Server) MountOAuth(paths []string, handler http.Handler) {
	for _, p := range paths {
		s.mux.Handle(p, handler)
	}
}

// Mount wires a handler at a pattern of its own, outside /api and /mcp:
// the calendar links' /cal/ (IMP-240).
func (s *Server) Mount(pattern string, handler http.Handler) {
	s.mux.Handle(pattern, handler)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	rw := &statusRecorder{ResponseWriter: w, status: 200}
	defer func() {
		metrics.ObserveHTTP(methodLabel(r.Method), routeLabel(r.URL.Path), rw.status, started)
	}()
	w = rw
	s.mux.ServeHTTP(w, r)
}

// handleVaultFile serves attachments under attachments/ subpaths from
// the vault, and the files of the projects' IN folders (IMP-172).
// Restricted to those: the rest of the vault stays opaque from this
// endpoint to avoid accidental disclosure of arbitrary notes. Auth is the
// API's (ADR-022). The bytes are inert (ADR-021), and a link, under an
// attachments/ folder or in an IN folder, is not followed (BUG-118).
func (s *Server) handleVaultFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/vault-files/")
	if rel == "" {
		http.NotFound(w, r)
		return
	}
	clean, err := s.vault.Rel(rel)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	inFile := s.vault.InArea(clean)
	if !inFile && !strings.Contains("/"+clean, "/attachments/") {
		http.NotFound(w, r)
		return
	}
	// Attachments require the same authentication as the notes API
	// (ADR-022). Decided before any disk access; no authorizer = fail closed.
	status := http.StatusUnauthorized
	if s.vaultFileAuthz != nil {
		status = s.vaultFileAuthz(r, clean)
	}
	switch status {
	case 0:
	case http.StatusUnauthorized:
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	default:
		http.NotFound(w, r)
		return
	}
	if inFile {
		s.serveINFile(w, r, clean)
		return
	}
	f, info, _, err := s.vault.OpenAttachment(clean)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	// ?inline returns the file as an RFC 2397 data: URI (text/plain) so the
	// sandboxed HTML-note iframe (CSP img-src data:) can render it. The bytes
	// are content-addressed and immutable, so the data: URI is permanently
	// cacheable — the browser keeps it and never regenerates the base64.
	if r.URL.Query().Has("inline") {
		data, rerr := io.ReadAll(io.LimitReader(f, attach.MaxBytes()+1))
		if rerr != nil || int64(len(data)) > attach.MaxBytes() {
			http.NotFound(w, r)
			return
		}
		uri := attach.DataURI(data, filepath.Ext(clean))
		if uri == "" {
			// Extension outside the attachment allowlist: DataURI fails closed.
			http.NotFound(w, r)
			return
		}
		attach.SetInertHeaders(w.Header())
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		_, _ = w.Write([]byte(uri))
		return
	}
	setFileHeaders(w.Header(), clean)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, filepath.Base(clean), info.ModTime(), f)
}

// serveINFile serves a file of an IN folder (IMP-172): its name is its
// own, not its content's, so a browser revalidates it.
func (s *Server) serveINFile(w http.ResponseWriter, r *http.Request, clean string) {
	var f io.ReadSeekCloser
	var e vault.INEntry
	var err error
	if s.inOpen != nil {
		f, e, err = s.inOpen(r.Context(), clean)
	} else {
		f, e, err = s.vault.INOpen(clean)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	setFileHeaders(w.Header(), clean)
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, filepath.Base(clean), e.ModTime, f)
}

// setFileHeaders sets the inert headers of a file served from the vault
// (ADR-021), its type, and, but for an image, makes it a download.
func setFileHeaders(h http.Header, clean string) {
	ext := strings.ToLower(filepath.Ext(clean))
	ct := "application/octet-stream"
	isImage := false
	if info, ok := attach.AllowedExt[ext]; ok {
		ct = info.MIME
		isImage = info.IsImage
	}
	attach.SetInertHeaders(h)
	if !isImage {
		// Non-image attachments are downloads, never documents rendered in the
		// app origin. Images stay inline so <img> embedding keeps working.
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(clean)}))
	}
	h.Set("Content-Type", ct)
}

// statusRecorder lets the metrics middleware observe the final status
// code. It also forwards http.Flusher / Unwrap so handlers downstream
// (notably the MCP SSE transport, which type-asserts the writer to
// http.Flusher and returns 500 "Streaming unsupported" otherwise)
// keep working when wrapped. Without these, mounting the MCP handler
// on the web mux breaks SSE streaming because Go's interface
// promotion does not propagate methods through an embedded interface
// field — only the concrete *http.response provides Flush(), and the
// wrapper hides it.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

// apiRouteFamilies are the first path segments under /api/v1/ that get
// their own metrics label. Anything else collapses to "other": the label set
// must stay fixed no matter what paths clients — authenticated or not —
// choose to request. They are the router's, no more and no fewer
// (TestRouteFamilies_TheRoutersOwn).
var apiRouteFamilies = map[string]bool{
	"admin": true, "attach": true, "attachments": true, "auth-config": true, "calendar": true,
	"chat": true, "command-palette": true, "cut": true, "discussions": true, "events": true, "fleet": true,
	"folders": true, "fonts": true, "graph": true, "health": true, "i18n": true,
	"in": true, "insights": true, "layouts": true, "login": true, "logout": true,
	"marks": true, "me": true, "note-titles": true, "notes": true, "oauth": true,
	"pipeline-check": true, "pipeline-nodes": true, "pipelines": true, "plugins": true, "preview": true,
	"projects": true, "query": true, "refresh": true, "run-files": true, "runs": true,
	"search": true, "settings": true, "signup": true, "tags": true, "totp": true,
	"trash": true, "tree": true, "upload": true, "version": true,
}

var apiAdminFamilies = map[string]bool{
	"audit": true, "calendar-feeds": true, "export.zip": true, "fonts": true, "invites": true,
	"spa-tokens": true, "teams": true, "tokens": true, "users": true,
}

// methodLabel bounds the method label like routeLabel bounds the route:
// Go's server accepts any token as a method, so one outside the standard
// set counts as OTHER instead of minting a series per invented method
// (IMP-249).
func methodLabel(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return m
	}
	return "OTHER"
}

// routeLabel collapses URL paths into bounded label values so metrics
// cardinality stays manageable: per-note, per-project and per-user paths
// share one label per route family, and unknown paths never mint a series.
func routeLabel(p string) string {
	switch {
	case p == "/" || p == "/healthz" || p == "/metrics" || p == "/mcp":
		return p
	case strings.HasPrefix(p, "/api/v1/"):
		first, rest, more := strings.Cut(strings.TrimPrefix(p, "/api/v1/"), "/")
		if !apiRouteFamilies[first] {
			return "/api/v1/other"
		}
		label := "/api/v1/" + first
		if first == "admin" {
			second, _, deeper := strings.Cut(rest, "/")
			if !apiAdminFamilies[second] {
				return "/api/v1/admin/other"
			}
			label += "/" + second
			more = deeper
		}
		if more {
			label += "/*"
		}
		return label
	case strings.HasPrefix(p, "/mcp/"):
		return "/mcp/*"
	case strings.HasPrefix(p, "/oauth/"):
		return "/oauth/*"
	case strings.HasPrefix(p, "/.well-known/"):
		return "/.well-known/*"
	case strings.HasPrefix(p, "/static/"):
		return "/static/*"
	case strings.HasPrefix(p, "/vault-files/"):
		return "/vault-files/*"
	case strings.HasPrefix(p, "/cal/"):
		// The calendar links: the secret stays out of the label.
		return "/cal/*"
	}
	// Everything else is served by the SPA fallback.
	return "/*"
}
