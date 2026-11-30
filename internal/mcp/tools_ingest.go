package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/gosidian/gosidian/internal/pkgimport"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/audit"
	"github.com/mark3labs/mcp-go/mcp"
)

// registerIngestTool adds memory_ingest, the single front door for saving
// files into the vault (ADR-018). It routes by extension to the existing
// table/media/attachment paths and adds the missing one: ingesting .md/.html
// note bodies from a server-side file instead of through the context.
// Called from registerTools().
func (s *Server) registerIngestTool() {
	s.impl.AddTool(mcp.NewTool("memory_ingest",
		mcp.WithDescription("Save a file into the vault with automatic routing: the ONE tool for \"store this file/report\". Give the file ONE way, cheapest first: `bridge_filename` (staged in the server's bridge dir), `source_path` (a server-side path inside an allowed upload root), `url` (the server fetches it, allowlisted prefixes only), `attachment` (vault path of a file already uploaded), or base64 `data` (small files only). A remote agent with a shell: pass `transfer:\"http\"` instead of a source to mint a single-use upload URL, then POST the bytes there (no bearer needed). Routing by extension: .csv → table note and image → media note where those formats are on, else a plain attachment; .md → the note itself (body read server-side, no tokens through the context), and .html too where html notes are on (else refused); .ics → events into a calendar note, new or existing; anything else → plain attachment. `as` forces a kind. "+
			"`as: \"package\"` imports a whole folder or .zip in one call (staged in the bridge dir, a server folder or .zip in source_path, base64 zip data, or transfer:\"http\" for a .zip) under `dest`: .md/.html become notes keeping their paths inside the package (.html only where html notes are on, else left out), other accepted files attachments; relative links between its files become wikilinks, a note without frontmatter gets a title and the project's tag. All or nothing: a note already there stops it unless overwrite:true; dry_run:true shows the plan without writing. One write of the rate limit."),
		mcp.WithString("project", mcp.Required(), mcp.Description("Vault project to store into.")),
		mcp.WithString("bridge_filename", mcp.Description("Basename of a file you staged in the server's bridge dir (GOSIDIAN_MCP_BRIDGE_DIR), read and consumed server-side: near-zero tokens (co-located deploys).")),
		mcp.WithString("source_path", mcp.Description("Absolute server-side path. Must be inside the vault, the bridge dir or an allowed upload root (GOSIDIAN_MCP_ALLOWED_UPLOAD_ROOTS).")),
		mcp.WithString("url", mcp.Description("http(s) URL the SERVER fetches the file from (CI artifacts, internal screenshot services), within the GOSIDIAN_INGEST_URL_ALLOWLIST prefixes; off when that is unset.")),
		mcp.WithString("attachment", mcp.Description("Vault path of an attachment already uploaded, to promote into a table/media note without uploading it again.")),
		mcp.WithString("data", mcp.Description("Base64 content, ~1 token/char: for large files prefer bridge_filename/source_path. Requires filename.")),
		mcp.WithString("transfer", mcp.Description("\"http\" (with NO source) mints a single-use upload ticket: the response carries the endpoint to POST the file to (multipart, field 'file', no Authorization header: the ticket is the credential, TTL ~5 min). On receipt the server runs this call's intent (as/note_path/title/caption/overwrite).")),
		mcp.WithString("filename", mcp.Description("Original filename, whose extension routes and validates the file. Required with data; otherwise defaults to the source basename or the uploaded file's name.")),
		mcp.WithString("as", mcp.Description("Force the kind instead of routing by extension: auto (default) | table | media | note | calendar | attachment | package (a folder or .zip imported whole under dest).")),
		mcp.WithString("dest", mcp.Description("as: package only: the vault folder it goes into, inside project (e.g. 'proj/docs/guide').")),
		mcp.WithBoolean("dry_run", mcp.Description("A package or .ics: the plan (notes, attachments, files left out, notes that would need overwrite, unresolved links) without writing.")),
		mcp.WithString("note_path", mcp.Description("Vault path of the table/media/note result (e.g. 'proj/report-2026-07.md'); derived from the filename/title when omitted.")),
		mcp.WithString("title", mcp.Description("Table/media notes: the title, default the filename stem.")),
		mcp.WithString("caption", mcp.Description("Table/media notes: markdown body describing the content, the searchable text. Strongly recommended.")),
		mcp.WithBoolean("overwrite", mcp.Description("Note kind and package: replace notes that already exist. Default false (fail on existing).")),
		mcp.WithString("if_match", mcp.Description("Note kind only, with overwrite: etag from a previous memory_get; the replace fails if the note changed since you read it.")),
		mcp.WithBoolean("allow_shrink", mcp.Description("With overwrite, for a note or a package's notes: confirm a content much shorter than the note it replaces. Default false: as for memory_update, the shrink guard refuses a content that would empty the note (a package is then not imported at all).")),
	), s.handleIngest)
}

// ingestKind is the routing outcome of resolveIngestKind.
type ingestKind string

const (
	ingestTable      ingestKind = "table"
	ingestMedia      ingestKind = "media"
	ingestNote       ingestKind = "note"
	ingestAttachment ingestKind = "attachment"
)

// formatTurnOn says how a note format off comes on: it is the instance's
// configuration, read at start, not a switch of a project (BUG-141).
func formatTurnOn(key string) string {
	return "an admin turns them on in the instance's configuration, [vault] " + key +
		" or GOSIDIAN_VAULT_" + strings.ToUpper(key) + ", and restarts it"
}

// resolveIngestKind maps (as, ext) to the ingestion kind. In auto mode a
// table/media route whose vault flag is off degrades to a plain attachment
// (the extension is still attachable) and returns a warning explaining the
// degradation; an explicit `as` never degrades — the delegated handler
// rejects with its own teaching error.
func (s *Server) resolveIngestKind(as, ext string) (ingestKind, string, *mcp.CallToolResult) {
	isImage := false
	if info, ok := attach.AllowedExt[ext]; ok {
		isImage = info.IsImage
	}
	isNoteExt := ext == ".md" || ext == ".html"

	switch as {
	case "", "auto":
		switch {
		case ext == ".csv":
			if s.vault.TableNotesEnabled() {
				return ingestTable, "", nil
			}
			return ingestAttachment, "table_notes is disabled on this instance, so the CSV was stored as a plain attachment. For paginated table notes, " + formatTurnOn("table_notes") + ".", nil
		case isImage:
			if s.vault.MediaNotesEnabled() {
				return ingestMedia, "", nil
			}
			return ingestAttachment, "media_notes is disabled on this instance, so the image was stored as a plain attachment. For first-class media notes, " + formatTurnOn("media_notes") + ".", nil
		case isNoteExt:
			return ingestNote, "", nil
		case ext == ".ics":
			return ingestCalendar, "", nil
		case ext == "":
			return "", "", mcp.NewToolResultError("cannot route: the source has no file extension (pass filename with an extension, or force a kind with as)")
		default:
			return ingestAttachment, "", nil
		}
	case "table":
		if ext != ".csv" {
			return "", "", mcp.NewToolResultErrorf("as:table requires a .csv source; got %q", ext)
		}
		return ingestTable, "", nil
	case "media":
		if !isImage {
			return "", "", mcp.NewToolResultErrorf("as:media requires an image source (png/jpg/jpeg/gif/webp/svg); got %q", ext)
		}
		return ingestMedia, "", nil
	case "note":
		if !isNoteExt {
			return "", "", mcp.NewToolResultErrorf("as:note requires a .md or .html source; got %q", ext)
		}
		return ingestNote, "", nil
	case "calendar":
		if ext != ".ics" {
			return "", "", mcp.NewToolResultErrorf("as:calendar requires an .ics source; got %q", ext)
		}
		return ingestCalendar, "", nil
	case "attachment":
		if isNoteExt {
			return "", "", mcp.NewToolResultErrorf("%q cannot be stored as a plain attachment; use as:note (or omit as)", ext)
		}
		return ingestAttachment, "", nil
	default:
		return "", "", mcp.NewToolResultError("as must be one of: auto, table, media, note, calendar, attachment")
	}
}

func (s *Server) handleIngest(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// One place in the write rate for the whole ingestion.
	ctx = withWriteCharge(ctx, false)
	project, err := req.RequireString("project")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return mcp.NewToolResultError("project must not be empty"), nil
	}

	dataB64 := req.GetString("data", "")
	sourcePath := strings.TrimSpace(req.GetString("source_path", ""))
	bridgeFilename := strings.TrimSpace(req.GetString("bridge_filename", ""))
	attachment := strings.TrimSpace(req.GetString("attachment", ""))
	filename := strings.TrimSpace(req.GetString("filename", ""))
	as := strings.ToLower(strings.TrimSpace(req.GetString("as", "auto")))
	urlSrc := strings.TrimSpace(req.GetString("url", ""))

	switch transfer := strings.ToLower(strings.TrimSpace(req.GetString("transfer", ""))); transfer {
	case "":
		if as == "package" {
			if attachment != "" || urlSrc != "" {
				return mcp.NewToolResultError("a package comes from bridge_filename, source_path, data or transfer:\"http\", not from attachment or url"), nil
			}
			return s.ingestPackage(ctx, project, req)
		}
	case "http":
		if dataB64 != "" || sourcePath != "" || bridgeFilename != "" || attachment != "" || urlSrc != "" {
			return mcp.NewToolResultError("transfer:http mints a ticket for bytes POSTed later — do not pass a source in the same call"), nil
		}
		return s.mintIngestTicket(ctx, project, as, req)
	default:
		return mcp.NewToolResultError("transfer must be \"http\" (mint a single-use upload ticket) or omitted"), nil
	}

	if urlSrc != "" {
		if dataB64 != "" || sourcePath != "" || bridgeFilename != "" || attachment != "" {
			return mcp.NewToolResultError("provide ONE source: url cannot be combined with data/source_path/bridge_filename/attachment"), nil
		}
		// Cheap authorization before the server spends a fetch on it.
		if _, errRes := s.authorizeWrite(ctx, project+"/ingest-probe.md"); errRes != nil {
			return errRes, nil
		}
		data, fetchedName, err := s.fetchIngestURL(urlSrc)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		name := filename
		if name == "" {
			name = fetchedName
		}
		if name == "" {
			return mcp.NewToolResultError("cannot determine a filename from the URL; pass filename with an extension"), nil
		}
		return s.ingestRaw(ctx, ingestIntent{
			Project:     project,
			As:          as,
			NotePath:    strings.TrimSpace(req.GetString("note_path", "")),
			Title:       strings.TrimSpace(req.GetString("title", "")),
			Caption:     req.GetString("caption", ""),
			Filename:    name,
			Overwrite:   req.GetBool("overwrite", false),
			AllowShrink: req.GetBool("allow_shrink", false),
			IfMatch:     req.GetString("if_match", ""),
		}, data)
	}

	// Extension resolution mirrors the media/table handlers: explicit filename
	// first, then the basename of whichever source is present.
	fnForExt := filename
	for _, cand := range []string{sourcePath, bridgeFilename, attachment} {
		if fnForExt == "" && cand != "" {
			fnForExt = filepath.Base(cand)
		}
	}
	if fnForExt == "" {
		return mcp.NewToolResultError("provide the file ONE way: bridge_filename (staged in the bridge dir), source_path (server path), attachment (already-uploaded vault path), or data (base64, with filename)"), nil
	}
	ext := strings.ToLower(filepath.Ext(fnForExt))

	kind, warning, errRes := s.resolveIngestKind(as, ext)
	if errRes != nil {
		return errRes, nil
	}

	switch kind {
	case ingestTable, ingestMedia:
		// Delegate to the existing one-call creators: same validation, same
		// flags, same audit — memory_ingest is a router, not a rewrite.
		args := map[string]any{"project": project}
		for k, v := range map[string]string{
			"data":            dataB64,
			"source_path":     sourcePath,
			"bridge_filename": bridgeFilename,
			"attachment":      attachment,
			"filename":        filename,
			"title":           strings.TrimSpace(req.GetString("title", "")),
			"caption":         req.GetString("caption", ""),
			"path":            strings.TrimSpace(req.GetString("note_path", "")),
		} {
			if v != "" {
				args[k] = v
			}
		}
		delegated := mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}
		if kind == ingestTable {
			return s.handleCreateTableNote(ctx, delegated)
		}
		return s.handleCreateMediaNote(ctx, delegated)

	case ingestNote:
		return s.ingestNoteFromSource(ctx, project, ext, fnForExt, req)

	case ingestCalendar:
		return s.ingestCalendarFromSource(ctx, project, fnForExt, req)

	default: // ingestAttachment
		if attachment != "" {
			return mcp.NewToolResultError("the source is already an attachment; nothing to ingest (pass attachment only to promote it into a table/media note)"), nil
		}
		res, size, errRes := s.storeAttachmentFromRequest(ctx, project, filename, dataB64, sourcePath, bridgeFilename)
		if errRes != nil {
			return errRes, nil
		}
		s.arrived(ctx, res.Path, uploadName(filename, sourcePath, bridgeFilename), "")
		out := map[string]any{
			"path":     res.Path,
			"kind":     string(ingestAttachment),
			"markdown": res.Markdown,
			"size":     size,
		}
		if warning != "" {
			out["warning"] = warning
		}
		if h := s.bridgeHint(dataB64); h != "" {
			out["hint"] = h
		}
		return mcp.NewToolResultJSON(out)
	}
}

// ingestNoteFromSource writes a .md/.html note whose body comes from a
// server-side file (bridge dir or allowed source_path) or base64 data — the
// write-side twin of the memory_get read guard: large bodies no longer need
// to travel through the model context (IMP-072, absorbed by ADR-018).
func (s *Server) ingestNoteFromSource(ctx context.Context, project, ext, fnForExt string, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if strings.TrimSpace(req.GetString("attachment", "")) != "" {
		return mcp.NewToolResultError("a note cannot be created from an attachment path (.md/.html are not attachable); provide bridge_filename, source_path, or data"), nil
	}

	// Acquire the body server-side.
	var content []byte
	var consumeStaged string
	var err error
	dataB64 := req.GetString("data", "")
	sourcePath := strings.TrimSpace(req.GetString("source_path", ""))
	bridgeFilename := strings.TrimSpace(req.GetString("bridge_filename", ""))
	switch {
	case bridgeFilename != "":
		staged, pathErr := s.bridgePath(bridgeFilename)
		if pathErr != nil {
			return mcp.NewToolResultError(pathErr.Error()), nil
		}
		content, err = os.ReadFile(staged)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return mcp.NewToolResultErrorf("bridge file %q not found in the bridge dir", filepath.Base(bridgeFilename)), nil
			}
			return mcp.NewToolResultErrorFromErr("read bridge file", err), nil
		}
		consumeStaged = staged
	case sourcePath != "":
		real, srcErr := s.checkSourceFile(ctx, sourcePath)
		if srcErr != nil {
			return mcp.NewToolResultError(srcErr.Error()), nil
		}
		content, err = os.ReadFile(real)
		if err != nil {
			return mcp.NewToolResultErrorFromErr("read source file", err), nil
		}
	case dataB64 != "":
		content, err = base64.StdEncoding.DecodeString(dataB64)
		if err != nil {
			return mcp.NewToolResultError("invalid base64: " + err.Error()), nil
		}
	default:
		return mcp.NewToolResultError("provide the note body via bridge_filename, source_path, or data (base64)"), nil
	}

	hint := ""
	if dataB64 != "" && len(content) > getBodySoftCap {
		hint = fmt.Sprintf("this note body traveled base64 through the context (~%d KiB ≈ that many tokens). Cheaper next time: write the file to disk and stage it in the bridge dir (bridge_filename), or use source_path inside an allowed upload root.", len(content)>>10)
	}

	res, errOut := s.writeIngestedNote(ctx, project, ext, fnForExt,
		strings.TrimSpace(req.GetString("note_path", "")), content,
		req.GetBool("overwrite", false), req.GetBool("allow_shrink", false), req.GetString("if_match", ""), hint)
	if errOut == nil && res != nil && !res.IsError && consumeStaged != "" {
		_ = os.Remove(consumeStaged) // consume the staging copy (best-effort)
	}
	return res, errOut
}

// writeIngestedNote is the note-kind write core shared by the MCP sources
// (ingestNoteFromSource) and the raw-bytes entrypoints (url fetch, ticket
// redemption): path resolution, flag/authz/limit checks, create-vs-overwrite
// with CAS, synchronous index, audit and event publish.
func (s *Server) writeIngestedNote(ctx context.Context, project, ext, fnForExt, notePath string, content []byte, overwrite, allowShrink bool, ifMatch, hint string) (*mcp.CallToolResult, error) {
	if ext == ".html" && !s.vault.HTMLNotesEnabled() {
		return mcp.NewToolResultError("html notes are disabled on this instance: " + formatTurnOn("html_notes")), nil
	}
	if notePath == "" {
		notePath = project + "/" + filepath.Base(fnForExt)
	}
	switch destExt := strings.ToLower(filepath.Ext(notePath)); destExt {
	case ext:
		// already consistent
	case ".md", ".html":
		return mcp.NewToolResultErrorf("note_path extension %q does not match the source extension %q", destExt, ext), nil
	default:
		notePath += ext
	}
	rel, err := s.vault.Rel(notePath)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("invalid note path", err), nil
	}
	tok, errRes := s.authorizeWrite(ctx, rel)
	if errRes != nil {
		return errRes, nil
	}
	mode := writeCreate
	if overwrite {
		mode = writeUpsert
	}
	res, werr := s.writeNote(ctx, tok, noteWrite{
		rel: rel, mode: mode, ifMatch: ifMatch, content: fixedContent(content), schemaCheck: true,
		shrinkGuard: !allowShrink,
	})
	if werr != nil {
		if werr.kind == writeExists {
			return mcp.NewToolResultErrorf("note %q already exists; pass overwrite:true to replace it (optionally with if_match for a safe concurrent replace)", rel), nil
		}
		return werr.result(), nil
	}
	out := map[string]any{
		"path":    rel,
		"kind":    string(ingestNote),
		"size":    len(content),
		"created": res.Created,
	}
	if res.ETag != "" {
		out["etag"] = res.ETag
	}
	if hint != "" {
		out["hint"] = hint
	}
	return mcp.NewToolResultJSON(out)
}

// ingestIntent is a routed ingestion request whose bytes arrive out of band
// (url fetch, ticket redemption) instead of through an MCP source parameter.
type ingestIntent struct {
	Project string
	As      string
	// Dest and DryRun are those of a package (as: package).
	Dest      string
	DryRun    bool
	NotePath  string
	Title     string
	Caption   string
	Filename  string
	Overwrite bool
	// AllowShrink lets an overwrite empty the note (IMP-147).
	AllowShrink bool
	IfMatch     string
}

// ingestRaw executes an ingestion whose bytes are already in hand server-side:
// the same extension routing as handleIngest, minus the transport. Table/media
// results store the bytes as an attachment first and then delegate note
// creation with `attachment`, so validation, flags, and audit stay identical
// to the MCP path.
func (s *Server) ingestRaw(ctx context.Context, in ingestIntent, data []byte) (*mcp.CallToolResult, error) {
	if in.As == "package" {
		// The bytes are a .zip.
		entries, skipped, err := pkgimport.ReadZip(data, pkgimport.Limits{MaxFiles: s.packageMaxFiles, MaxBytes: s.packageMaxBytes})
		if err != nil {
			return mcp.NewToolResultError("package: " + err.Error()), nil
		}
		return s.importPackage(ctx, packageIntent{Project: in.Project, Dest: in.Dest, DryRun: in.DryRun, Overwrite: in.Overwrite, AllowShrink: in.AllowShrink}, entries, skipped)
	}
	if strings.TrimSpace(in.Filename) == "" {
		return mcp.NewToolResultError("cannot route: missing filename (pass filename with an extension)"), nil
	}
	ext := strings.ToLower(filepath.Ext(in.Filename))
	kind, warning, errRes := s.resolveIngestKind(in.As, ext)
	if errRes != nil {
		return errRes, nil
	}

	if kind == ingestNote {
		return s.writeIngestedNote(ctx, in.Project, ext, in.Filename, in.NotePath, data, in.Overwrite, in.AllowShrink, in.IfMatch, "")
	}
	if kind == ingestCalendar {
		return s.importCalendar(ctx, calendarIntent{Project: in.Project, NotePath: in.NotePath, Filename: in.Filename, Title: in.Title, DryRun: in.DryRun, IfMatch: in.IfMatch}, data)
	}

	// Every other kind starts with the bytes stored as an attachment
	// (extension allowlist, magic-bytes MIME check, 10 MiB cap).
	tok, errRes := s.authorizeWrite(ctx, attach.RelPath(in.Project, "probe"+ext))
	if errRes != nil {
		return errRes, nil
	}
	// The write rate, not the note size limit (BUG-104): attach.Store caps
	// the bytes.
	if errRes := s.checkWriteLimits(ctx, tok, 0); errRes != nil {
		return errRes, nil
	}
	refund, refusal := s.reserveUpload(tok, int64(len(data)))
	if refusal != nil {
		return mcp.NewToolResultError(refusal.Error()), nil
	}
	// Locked until the record: git sync leaves the file for the commit
	// after it (BUG-148).
	held := attach.Hold(s.vault, s.vault)
	res, err := attach.Store(held, data, in.Filename, in.Project)
	if err != nil {
		held.Release()
		refund()
		return mcp.NewToolResultError(err.Error()), nil
	}
	s.auditWrite(ctx, audit.ActionUploadAttachment, res.Path, "", int64(len(data)))
	held.Release()

	switch kind {
	case ingestTable, ingestMedia:
		args := map[string]any{"project": in.Project, "attachment": res.Path, "filename": in.Filename}
		for k, v := range map[string]string{
			"title":   in.Title,
			"caption": in.Caption,
			"path":    in.NotePath,
		} {
			if v != "" {
				args[k] = v
			}
		}
		delegated := mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}
		if kind == ingestTable {
			return s.handleCreateTableNote(ctx, delegated)
		}
		return s.handleCreateMediaNote(ctx, delegated)
	default: // ingestAttachment
		s.arrived(ctx, res.Path, in.Filename, "")
		out := map[string]any{
			"path":     res.Path,
			"kind":     string(ingestAttachment),
			"markdown": res.Markdown,
			"size":     len(data),
		}
		if warning != "" {
			out["warning"] = warning
		}
		return mcp.NewToolResultJSON(out)
	}
}

// ingestFetchTimeout bounds a server-side url fetch end to end.
const ingestFetchTimeout = 20 * time.Second

// ingestPrefix is one parsed allowlist entry. Scheme, host and effective
// port are compared exactly; the path is compared on a segment boundary.
type ingestPrefix struct {
	scheme string
	host   string // lowercase hostname
	port   string // "" when it is the scheme default
	path   string // cleaned; "/" covers the whole host
}

// parseIngestPrefix validates one allowlist entry. Entries must be absolute
// http(s) URLs with a host and without userinfo, query or fragment.
func parseIngestPrefix(raw string) (ingestPrefix, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ingestPrefix{}, err
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case scheme != "http" && scheme != "https":
		return ingestPrefix{}, fmt.Errorf("%q: scheme must be http or https", raw)
	case u.Hostname() == "":
		return ingestPrefix{}, fmt.Errorf("%q: missing host", raw)
	case u.User != nil:
		return ingestPrefix{}, fmt.Errorf("%q: userinfo is not allowed", raw)
	case u.RawQuery != "" || u.Fragment != "":
		return ingestPrefix{}, fmt.Errorf("%q: query and fragment are not allowed", raw)
	}
	return ingestPrefix{scheme: scheme, host: strings.ToLower(u.Hostname()), port: effectivePort(scheme, u.Port()), path: cleanURLPath(u.Path)}, nil
}

func effectivePort(scheme, port string) string {
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		return ""
	}
	return port
}

func cleanURLPath(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean("/" + p)
}

// ingestURLAllowed reports whether u is covered by the allowlist. The match
// is structural — parsed scheme, host, port and path — never a string
// prefix: "https://api.example.com@evil/x" and "https://api.example.com.evil/x"
// both start with the literal text "https://api.example.com" and both must
// be rejected. The request path is cleaned first so "/pub/../secret" cannot
// ride on a "/pub" entry.
func (s *Server) ingestURLAllowed(u string) bool {
	pu, err := url.Parse(u)
	if err != nil || pu.User != nil {
		return false
	}
	scheme := strings.ToLower(pu.Scheme)
	host := strings.ToLower(pu.Hostname())
	port := effectivePort(scheme, pu.Port())
	reqPath := cleanURLPath(pu.Path)
	for _, p := range s.ingestURLAllow {
		if p.scheme != scheme || p.host != host || p.port != port {
			continue
		}
		if p.path == "/" || reqPath == p.path || strings.HasPrefix(reqPath, p.path+"/") {
			return true
		}
	}
	return false
}

// fetchIngestURL downloads the memory_ingest `url` source. The prefix
// allowlist is the SSRF boundary: it gates the initial URL and every redirect
// hop, and there is no implicit default. Returns the bytes plus a filename
// suggestion taken from the final URL path.
func (s *Server) fetchIngestURL(rawURL string) ([]byte, string, error) {
	if len(s.ingestURLAllow) == 0 {
		return nil, "", errors.New("url ingestion is disabled; set GOSIDIAN_INGEST_URL_ALLOWLIST (comma-separated URL prefixes) to enable it")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", fmt.Errorf("url must be absolute http(s): %q", rawURL)
	}
	if !s.ingestURLAllowed(rawURL) {
		return nil, "", fmt.Errorf("url %q is not inside the ingest URL allowlist", rawURL)
	}
	client := &http.Client{
		Timeout: ingestFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !s.ingestURLAllowed(req.URL.String()) {
				return fmt.Errorf("redirect to %q is outside the ingest URL allowlist", req.URL)
			}
			return nil
		},
	}
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, "", fmt.Errorf("fetch %q: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetch %q: HTTP %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, attach.MaxBytes()+1))
	if err != nil {
		return nil, "", fmt.Errorf("fetch %q: read body: %w", rawURL, err)
	}
	if int64(len(data)) > attach.MaxBytes() {
		return nil, "", errors.New(attach.TooLarge())
	}
	name := path.Base(resp.Request.URL.Path)
	if name == "." || name == "/" {
		name = ""
	}
	return data, name, nil
}
