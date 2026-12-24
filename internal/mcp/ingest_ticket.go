package mcp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// mintIngestTicket handles memory_ingest transfer:"http": it validates the
// intent as far as possible without the bytes (project scope, `as` value),
// then parks it under an unguessable single-use id. The response tells the
// agent where to POST the file.
func (s *Server) mintIngestTicket(ctx context.Context, project, as string, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	switch as {
	case "", "auto", "table", "media", "note", "calendar", "attachment":
	case "package":
		if _, errRes := s.packageDest(ctx, packageIntentOf(project, req)); errRes != nil {
			return errRes, nil
		}
	default:
		return mcp.NewToolResultError("as must be one of: auto, table, media, note, calendar, attachment, package"), nil
	}
	tok, errRes := s.authorizeWrite(ctx, project+"/ingest-probe.md")
	if errRes != nil {
		return errRes, nil
	}
	if errRes := s.checkWriteLimits(ctx, tok, 0); errRes != nil {
		return errRes, nil
	}

	ttl := s.ingestTicketTTL
	if ttl <= 0 {
		ttl = ticketTTL
	}
	id, expires, ok := s.ingestTickets.mint(tok.ID, ttl, ingestIntent{
		Project:   project,
		As:        as,
		NotePath:  strings.TrimSpace(req.GetString("note_path", "")),
		Title:     strings.TrimSpace(req.GetString("title", "")),
		Caption:   req.GetString("caption", ""),
		Filename:  strings.TrimSpace(req.GetString("filename", "")),
		Overwrite: req.GetBool("overwrite", false),
		// AllowShrink is decided when the ticket is minted, like
		// overwrite: the upload carries only the bytes.
		AllowShrink: req.GetBool("allow_shrink", false),
		IfMatch:     req.GetString("if_match", ""),
		Dest:        strings.TrimSpace(req.GetString("dest", "")),
		DryRun:      req.GetBool("dry_run", false),
	})
	if !ok {
		return mcp.NewToolResultErrorf("too many pending ingest tickets for this token (max %d): redeem them or let them expire", maxTicketsPerToken), nil
	}

	endpoint := basePathFromContext(ctx) + "/ingest/" + id
	return mcp.NewToolResultJSON(map[string]any{
		"ticket":     id,
		"endpoint":   endpoint,
		"expires":    expires.UTC().Format(time.RFC3339),
		"method":     "POST",
		"field":      "file",
		"single_use": true,
		"hint":       "POST the file as multipart field 'file' to this endpoint on the SAME host as your MCP URL — no Authorization header needed, the ticket is the credential. Single-use: any attempt consumes it; on failure mint a new one. Example: curl -sf -F file=@report.html <mcp-host>" + endpoint,
	})
}

// handleIngestTicketRedeem is the HTTP side of transfer:http, mounted at
// <basePath>/ingest/<ticket>. It authenticates by ticket (no bearer), rebinds
// the minting token, and executes the parked intent against the uploaded
// bytes via the same ingestRaw core as the url source.
func (s *Server) handleIngestTicketRedeem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed: POST a multipart file in the 'file' field")
		return
	}
	id := ticketID(r.URL.Path, "/ingest/")
	if id == "" {
		writeJSONError(w, http.StatusNotFound, "unknown ingest endpoint")
		return
	}

	tk, existed := s.ingestTickets.take(id)
	if !existed {
		writeJSONError(w, http.StatusNotFound, "unknown or already-consumed ingest ticket (single-use: mint a new one with memory_ingest transfer:\"http\")")
		return
	}
	if tk == nil {
		writeJSONError(w, http.StatusGone, "ingest ticket expired; mint a new one with memory_ingest transfer:\"http\"")
		return
	}

	// Rebind the minting token so scope, audit, and rate limits apply as if
	// the bytes had arrived through the MCP call itself.
	tok := s.tokenByID(tk.tokenID)
	if tok == nil {
		writeJSONError(w, http.StatusForbidden, "the token that minted this ticket no longer exists")
		return
	}

	data, filename, ok := uploadedForm(w, r)
	if !ok {
		return
	}
	// No size limit on the upload itself: a note is checked against the
	// note size limit when it is written, the notes of a package one by
	// one, and an attachment has its own 10 MiB cap, which the note limit
	// used to replace (BUG-104). Nor a place in the write rate: the
	// memory_ingest call that minted the ticket took it (IMP-161, S3-7).
	intent := tk.what
	if intent.Filename == "" {
		intent.Filename = filename
	}

	ctx := withWriteCharge(context.WithValue(r.Context(), tokenCtxKey, tok), true)
	res, _ := s.ingestRaw(ctx, intent, data)
	if res == nil {
		writeJSONError(w, http.StatusInternalServerError, "ingest produced no result")
		return
	}
	body := callToolResultText(res)
	if res.IsError {
		writeJSONError(w, http.StatusUnprocessableEntity, body)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

// callToolResultText flattens a CallToolResult's text content — for JSON
// results (NewToolResultJSON) this is the JSON payload itself.
func callToolResultText(res *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}
