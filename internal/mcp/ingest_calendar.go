package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/vault"
)

// ingestCalendar is the kind of an .ics file (IMP-240, F3): its events go
// into a calendar note.
const ingestCalendar ingestKind = "calendar"

// calendarIntent is an .ics import: into note_path, a new note or one that
// exists, or only shown with dry_run.
type calendarIntent struct {
	Project  string
	NotePath string
	Filename string
	Title    string
	DryRun   bool
	IfMatch  string
}

func calendarIntentOf(project, filename string, req mcp.CallToolRequest) calendarIntent {
	return calendarIntent{
		Project:  project,
		NotePath: strings.TrimSpace(req.GetString("note_path", "")),
		Filename: filename,
		Title:    strings.TrimSpace(req.GetString("title", "")),
		DryRun:   req.GetBool("dry_run", false),
		IfMatch:  req.GetString("if_match", ""),
	}
}

// ingestCalendarFromSource reads the .ics of a memory_ingest source and
// imports it.
func (s *Server) ingestCalendarFromSource(ctx context.Context, project, fnForExt string, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	in := calendarIntentOf(project, fnForExt, req)
	tooBig := func(size int64) *mcp.CallToolResult {
		err := calendar.CheckICSSize(size)
		if err == nil {
			return nil
		}
		if _, _, errRes := s.calendarNotePath(ctx, in); errRes != nil {
			return errRes
		}
		return mcp.NewToolResultError(err.Error())
	}
	var data []byte
	var staged string
	var errRes *mcp.CallToolResult
	attachment := strings.TrimSpace(req.GetString("attachment", ""))
	if attachment != "" && !namesServerFile(req) {
		data, errRes = s.readAttachment(ctx, attachment, tooBig)
	} else {
		data, staged, errRes = s.ingestFile(ctx, req, "provide the .ics via bridge_filename, source_path, attachment or data (base64)", tooBig)
	}
	if errRes != nil {
		return errRes, nil
	}
	res, errOut := s.importCalendar(ctx, in, data)
	if errOut == nil && res != nil && !res.IsError && staged != "" && !in.DryRun {
		_ = os.Remove(staged)
	}
	return res, errOut
}

// readAttachment reads an attachment already in the vault, unless tooBig
// refuses it (ingestFile).
func (s *Server) readAttachment(ctx context.Context, attachment string, tooBig func(size int64) *mcp.CallToolResult) ([]byte, *mcp.CallToolResult) {
	tok, errRes := s.authorizeRead(ctx)
	if errRes != nil {
		return nil, errRes
	}
	rel, abs, errRes := s.attachmentFile(tok, attachment)
	if errRes != nil {
		return nil, errRes
	}
	if errRes := refuseBig(abs, tooBig); errRes != nil {
		return nil, errRes
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, mcp.NewToolResultErrorf("attachment %q not found", rel)
	}
	return data, nil
}

// calendarNotePath is where an .ics import goes, note_path or the file's
// name in the project, with the token that may write there.
func (s *Server) calendarNotePath(ctx context.Context, in calendarIntent) (string, *auth.Token, *mcp.CallToolResult) {
	notePath := in.NotePath
	if notePath == "" {
		stem := strings.TrimSuffix(filepath.Base(in.Filename), filepath.Ext(in.Filename))
		if stem == "" || stem == "." {
			stem = "calendar"
		}
		notePath = in.Project + "/" + stem + ".md"
	}
	switch ext := strings.ToLower(filepath.Ext(notePath)); ext {
	case ".md":
	case "":
		notePath += ".md"
	default:
		return "", nil, mcp.NewToolResultErrorf("note_path %q: a calendar goes into a .md note", notePath)
	}
	rel, err := s.vault.Rel(notePath)
	if err != nil {
		return "", nil, mcp.NewToolResultErrorFromErr("invalid note path", err)
	}
	tok, errRes := s.authorizeWrite(ctx, rel)
	return rel, tok, errRes
}

// importCalendar adds the events of an .ics file to the note: to its first
// calendar, or to a calendar at its end; a note that does not exist is made,
// type: calendar.
func (s *Server) importCalendar(ctx context.Context, in calendarIntent, data []byte) (*mcp.CallToolResult, error) {
	rel, tok, errRes := s.calendarNotePath(ctx, in)
	if errRes != nil {
		return errRes, nil
	}
	// The import of the note as it is now: what the result says, and, with
	// dry_run, all of it.
	build := func(existing *vault.Note) (*calendar.NoteImport, error) {
		if existing != nil {
			return calendar.ImportIntoNote(existing.Content, data)
		}
		imp, err := calendar.ImportIntoNote(nil, data)
		if err != nil {
			return nil, err
		}
		title := in.Title
		if title == "" {
			title = imp.Calendar.Title
		}
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(rel), ".md")
		}
		head := "---\ntitle: " + yamlQuote(title) + "\ntype: " + calendar.NoteType + "\ntags: [" + in.Project + "]\n---\n\n"
		imp.Content = append([]byte(head), imp.Content...)
		imp.Block += strings.Count(head, "\n")
		return imp, nil
	}
	if in.DryRun {
		var existing *vault.Note
		if n, err := s.vault.Load(rel); err == nil {
			existing = n
		}
		imp, err := build(existing)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultJSON(calendarImportOut(rel, imp, existing == nil, true, ""))
	}
	var imp *calendar.NoteImport
	created := false
	res, werr := s.writeNote(ctx, tok, noteWrite{
		rel: rel, mode: writeUpsert, ifMatch: in.IfMatch, schemaCheck: true,
		content: func(existing *vault.Note) ([]byte, error) {
			var err error
			created = existing == nil
			if imp, err = build(existing); err != nil {
				return nil, contentError("%s", err.Error())
			}
			return imp.Content, nil
		},
	})
	if werr != nil {
		return werr.result(), nil
	}
	return mcp.NewToolResultJSON(calendarImportOut(rel, imp, created, false, res.ETag))
}

func calendarImportOut(rel string, imp *calendar.NoteImport, created, dryRun bool, etag string) map[string]any {
	out := map[string]any{
		"path":    rel,
		"kind":    string(ingestCalendar),
		"created": created,
		"import":  imp,
	}
	if dryRun {
		out["dry_run"] = true
	}
	if etag != "" {
		out["etag"] = etag
	}
	return out
}
