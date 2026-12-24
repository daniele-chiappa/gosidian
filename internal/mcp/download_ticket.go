package mcp

import (
	"context"
	"net/http"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/mark3labs/mcp-go/mcp"
)

// mintDownloadTicket handles memory_get transfer:"http". The note has been
// loaded and scope-checked by the caller; the agent gets a single-use URL it
// can GET with no Authorization header, so it never has to read its own
// bearer from the client's configuration (which a cautious client refuses)
// and the body never crosses the model context.
func (s *Server) mintDownloadTicket(ctx context.Context, tok *auth.Token, path, etag string, size int) *mcp.CallToolResult {
	// Same fail-closed shape as /download: a project hidden from MCP is
	// not found.
	if s.pathInHiddenProject(path) {
		return mcp.NewToolResultErrorf("note %q not found", path)
	}
	id, expires, ok := s.downloadTickets.mint(tok.ID, ticketTTL, path)
	if !ok {
		return mcp.NewToolResultErrorf("too many pending download tickets for this token (max %d): redeem them or let them expire", maxTicketsPerToken)
	}

	endpoint := basePathFromContext(ctx) + "/download/" + id
	res, _ := mcp.NewToolResultJSON(map[string]any{
		"path":       path,
		"etag":       etag,
		"size":       size,
		"ticket":     id,
		"endpoint":   endpoint,
		"expires":    expires.UTC().Format(time.RFC3339),
		"method":     "GET",
		"single_use": true,
		"hint":       "GET this endpoint on the SAME host as your MCP URL — no Authorization header needed, the ticket is the credential. Single-use: any attempt consumes it; on failure call memory_get with transfer:\"http\" again. The response carries the note's ETag, to pass as if_match on the write that follows. Example: curl -sf -o note.md <mcp-host>" + endpoint,
	})
	return res
}

// handleDownloadTicketRedeem is the HTTP side of memory_get transfer:"http",
// mounted at <basePath>/download/<ticket>. It authenticates by ticket (no
// bearer), rebinds the minting token, and serves the note through the same
// checks as /download, so a token narrowed or revoked since the mint reads
// nothing more than it may now.
func (s *Server) handleDownloadTicketRedeem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed: GET the ticket endpoint")
		return
	}
	id := ticketID(r.URL.Path, "/download/")
	if id == "" {
		writeJSONError(w, http.StatusNotFound, "unknown download endpoint")
		return
	}
	tk, existed := s.downloadTickets.take(id)
	if !existed {
		writeJSONError(w, http.StatusNotFound, "unknown or already-consumed download ticket (single-use: mint a new one with memory_get transfer:\"http\")")
		return
	}
	if tk == nil {
		writeJSONError(w, http.StatusGone, "download ticket expired; mint a new one with memory_get transfer:\"http\"")
		return
	}
	tok := s.tokenByID(tk.tokenID)
	if tok == nil {
		writeJSONError(w, http.StatusForbidden, "the token that minted this ticket no longer exists")
		return
	}
	if !tok.HasScope(auth.ScopeRead) {
		writeJSONError(w, http.StatusForbidden, "token lacks read scope")
		return
	}
	s.serveNoteBytes(w, tok, tk.what)
}

// tokenByID finds the token a ticket was minted with: the admin token in
// open mode (see openMode), nil when it no longer exists or expired since
// the mint. It is narrowed to its owner's access now, as every MCP call
// is: within the ticket's minutes a disabled account, or one taken off the
// project, still read or wrote the note (BUG-113, S3-4).
func (s *Server) tokenByID(id string) *auth.Token {
	if s.openMode() {
		return auth.AdminToken()
	}
	t, ok := s.tokens.ByID(id)
	if !ok || t.Expired() {
		return nil
	}
	return s.effectiveToken(t)
}
