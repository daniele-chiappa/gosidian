package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/mark3labs/mcp-go/mcp"
)

// registerMediaTools adds the image media-note tools (ADR-013). Called from
// registerTools() alongside registerAttachmentTools().
func (s *Server) registerMediaTools() {
	s.impl.AddTool(mcp.NewTool("memory_create_media_note",
		mcp.WithDescription("Create an image media note: upload (or reference) an image AND create the markdown note that points to it, in one call. The note is a normal .md (frontmatter `type: image` + `media:`), indexed/linked like any note. The body is the caption — WRITE A DESCRIPTIVE ONE: it is the only searchable text (image bytes are not indexed). Images only (png/jpg/jpeg/gif/webp/svg). Requires media_notes (see bootstrap `capabilities`). Provide the image ONE way, cheapest first: `attachment` (already-uploaded path), `bridge_filename`, `source_path`, or base64 `data` (last resort)."),
		mcp.WithString("project", mcp.Required(), mcp.Description("Vault project for both the note and the image attachment.")),
		mcp.WithString("caption", mcp.Description("Markdown body describing the image — the searchable transcript that lands in FTS. Strongly recommended: an empty caption yields a media note with no retrievable text.")),
		mcp.WithString("title", mcp.Description("Note title. Defaults to the image filename (without extension) when omitted.")),
		mcp.WithString("path", mcp.Description("Explicit vault-relative note path (e.g. 'proj/diagram.md'). When omitted, derived as '<project>/<slug(title|filename)>.md'. A missing .md extension is appended.")),
		mcp.WithString("attachment", mcp.Description("PREFERRED: vault-relative path of an image you ALREADY uploaded — via the HTTP upload endpoint (your MCP base URL plus /upload, e.g. .../mcp -> .../mcp/upload) or memory_upload_resource. The note references it, no re-upload. Cheapest path: POST the bytes over HTTP, then pass the returned `path` here.")),
		mcp.WithString("bridge_filename", mcp.Description("The basename of an image you staged in the server's bridge dir (GOSIDIAN_MCP_BRIDGE_DIR). Read and consumed server-side — near-zero token cost (co-located deploys).")),
		mcp.WithString("data", mcp.Description("Base64-encoded image content. Costly for large images (~1 token/char) — prefer bridge_filename/source_path. Required only when neither of those is used.")),
		mcp.WithString("source_path", mcp.Description("Absolute server-side filesystem path to the image. Use when gosidian and the agent share a filesystem; otherwise use data or bridge_filename. Must be inside the vault, the bridge dir, or an allowed upload root.")),
		mcp.WithString("filename", mcp.Description("Original image filename for extension validation. Required with data, optional with source_path/bridge_filename (defaults to basename).")),
	), s.handleCreateMediaNote)
}

func (s *Server) handleCreateMediaNote(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if !s.vault.MediaNotesEnabled() {
		return mcp.NewToolResultError("media notes are disabled on this instance: " + formatTurnOn("media_notes") + ". Meanwhile the image can still be stored as a plain attachment (memory_ingest or memory_upload_attachment)"), nil
	}
	return s.createFileNote(ctx, req, fileNote{
		kind: "image",
		file: "image",
		none: "provide an image via attachment (already-uploaded path), bridge_filename, source_path, or data (with filename)",
		check: func(ext string) error {
			_, isImage, err := attach.ValidateExt(ext)
			if err == nil && !isImage {
				err = fmt.Errorf("media notes support images only; %q is not an image type", ext)
			}
			return err
		},
		render: func(title, media, project, caption string, _ map[string]any) (string, *mcp.CallToolResult) {
			return buildMediaNote(title, media, project, caption), nil
		},
		noCaption: "empty caption: this media note has no searchable text (FTS). Add a caption describing the image so an agent can retrieve it.",
	})
}

// fileNote is a note made with the file it shows: an image, or a CSV table.
type fileNote struct {
	kind string // the note's type
	file string // what the file is, in an error
	none string // the refusal of a call without a file
	// check refuses a file by its extension, before anything is stored.
	check func(ext string) error
	// render is the note for the stored file; it may add to the result.
	render    func(title, media, project, caption string, out map[string]any) (string, *mcp.CallToolResult)
	noCaption string // the warning of a note without one
}

// createFileNote stores the file of the call, or takes one stored already
// (attachment), and creates the note that shows it.
func (s *Server) createFileNote(ctx context.Context, req mcp.CallToolRequest, kind fileNote) (*mcp.CallToolResult, error) {
	project, err := req.RequireString("project")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return mcp.NewToolResultError("project must not be empty"), nil
	}

	dataB64 := req.GetString("data", "")
	sourcePath := req.GetString("source_path", "")
	filename := req.GetString("filename", "")
	caption := req.GetString("caption", "")
	bridgeFilename := strings.TrimSpace(req.GetString("bridge_filename", ""))
	attachment := strings.TrimSpace(req.GetString("attachment", ""))

	// The file's name, from whichever source is there: its extension is
	// checked before anything is stored.
	name := filename
	for _, from := range []string{sourcePath, bridgeFilename, attachment} {
		if name == "" && from != "" {
			name = filepath.Base(from)
		}
	}
	if name == "" {
		return mcp.NewToolResultError(kind.none), nil
	}
	if err := kind.check(strings.ToLower(filepath.Ext(name))); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	title := strings.TrimSpace(req.GetString("title", ""))
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	}

	notePath := strings.TrimSpace(req.GetString("path", ""))
	if notePath == "" {
		notePath = project + "/" + slugifyFilename(title) + ".md"
	}
	if !strings.HasSuffix(strings.ToLower(notePath), ".md") {
		notePath += ".md"
	}
	rel, err := s.vault.Rel(notePath)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("invalid note path", err), nil
	}
	tok, errRes := s.authorizeWrite(ctx, rel)
	if errRes != nil {
		return errRes, nil
	}
	// The exists-probe and the write below share the per-path lock, like
	// every other create path: without it two concurrent creates both pass
	// the probe and the second silently overwrites the first.
	unlock := s.vault.LockPath(rel)
	defer unlock()
	if _, err := s.vault.Load(rel); err == nil {
		return mcp.NewToolResultErrorf("note %q already exists", rel), nil
	}

	var res *attach.Result
	if attachment != "" {
		res, errRes = s.storedAttachment(tok, attachment)
	} else {
		res, errRes = s.storeAttachmentFromRequest(ctx, project, filename, dataB64, sourcePath, bridgeFilename)
	}
	if errRes != nil {
		return errRes, nil
	}

	out := map[string]any{
		"path": rel,
		"kind": kind.kind,
		"media": map[string]any{
			"path": res.Path,
			"url":  attach.FileURL(res.Path),
			"mime": attach.InfoOf(name).MIME,
			"size": res.Size,
		},
	}
	content, errRes := kind.render(title, res.Path, project, caption, out)
	if errRes != nil {
		return errRes, nil
	}
	if _, werr := s.writeNote(ctx, tok, noteWrite{
		rel: rel, mode: writeCreate, content: fixedContent([]byte(content)), action: audit.ActionCreate,
		locked: true, // held since the exists-probe above
	}); werr != nil {
		if werr.kind == writeFailed {
			// The attachment is content-addressed and has its own orphan
			// collector (IMP-033): it stays, and a retry can name it
			// instead of uploading again.
			return mcp.NewToolResultErrorf("note %s (%s stored at %q)", werr.msg, kind.file, res.Path), nil
		}
		return werr.result(), nil
	}
	s.arrived(ctx, res.Path, name, rel)

	if strings.TrimSpace(caption) == "" {
		out["warning"] = kind.noCaption
	}
	if h := s.bridgeHint(dataB64); h != "" {
		out["hint"] = h
	}
	return mcp.NewToolResultJSON(out)
}

// storedAttachment is the file at p, already in the vault, as storing it
// would give it.
func (s *Server) storedAttachment(tok *auth.Token, p string) (*attach.Result, *mcp.CallToolResult) {
	rel, abs, errRes := s.attachmentFile(tok, p)
	if errRes != nil {
		return nil, errRes
	}
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		return nil, mcp.NewToolResultErrorf("attachment %q not found", rel)
	}
	return &attach.Result{Path: rel, Size: fi.Size()}, nil
}

// attachmentFile is the clean path of the attachment p of a call, in the
// token's scope, and its file.
func (s *Server) attachmentFile(tok *auth.Token, p string) (rel, abs string, errRes *mcp.CallToolResult) {
	rel, err := s.vault.Rel(p)
	if err != nil {
		return "", "", mcp.NewToolResultErrorFromErr("invalid attachment path", err)
	}
	if !tok.AllowsPath(rel) {
		return "", "", mcp.NewToolResultErrorf("attachment %q is outside the token's scope", rel)
	}
	if abs, err = s.vault.Abs(rel); err != nil {
		return "", "", mcp.NewToolResultErrorFromErr("resolve attachment", err)
	}
	return rel, abs, nil
}

// slugifyFilename turns a title into a safe, lowercase note-file stem: runs of
// non-alphanumeric characters collapse to a single dash, leading/trailing
// dashes are trimmed. Falls back to "image" when nothing survives.
func slugifyFilename(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "image"
	}
	return out
}

// buildMediaNote assembles the markdown source of an image media note: the
// frontmatter (title, type:image, media pointer, project + type:image tags)
// followed by the caption as the body.
func buildMediaNote(title, mediaPath, project, caption string) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", yamlQuote(title))
	b.WriteString("type: image\n")
	fmt.Fprintf(&b, "media: %s\n", mediaPath)
	fmt.Fprintf(&b, "tags: [%s, type:image]\n", project)
	b.WriteString("---\n\n")
	if c := strings.TrimSpace(caption); c != "" {
		b.WriteString(c)
		b.WriteString("\n")
	}
	return b.String()
}
