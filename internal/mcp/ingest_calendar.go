package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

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
	var data []byte
	var consume string
	var err error
	dataB64 := req.GetString("data", "")
	sourcePath := strings.TrimSpace(req.GetString("source_path", ""))
	bridgeFilename := strings.TrimSpace(req.GetString("bridge_filename", ""))
	attachment := strings.TrimSpace(req.GetString("attachment", ""))
	switch {
	case bridgeFilename != "":
		staged, pathErr := s.bridgePath(bridgeFilename)
		if pathErr != nil {
			return mcp.NewToolResultError(pathErr.Error()), nil
		}
		if data, err = os.ReadFile(staged); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return mcp.NewToolResultErrorf("bridge file %q not found in the bridge dir", filepath.Base(bridgeFilename)), nil
			}
			return mcp.NewToolResultErrorFromErr("read bridge file", err), nil
		}
		consume = staged
	case sourcePath != "":
		real, srcErr := s.checkSourceFile(ctx, sourcePath)
		if srcErr != nil {
			return mcp.NewToolResultError(srcErr.Error()), nil
		}
		if data, err = os.ReadFile(real); err != nil {
			return mcp.NewToolResultErrorFromErr("read source file", err), nil
		}
	case attachment != "":
		rel, relErr := s.vault.Rel(attachment)
		if relErr != nil {
			return mcp.NewToolResultErrorFromErr("invalid attachment path", relErr), nil
		}
		tok, errRes := s.authorizeRead(ctx)
		if errRes != nil {
			return errRes, nil
		}
		if !tok.AllowsPath(rel) {
			return mcp.NewToolResultErrorf("attachment %q is outside the token's scope", rel), nil
		}
		abs, absErr := s.vault.Abs(rel)
		if absErr != nil {
			return mcp.NewToolResultErrorFromErr("resolve attachment", absErr), nil
		}
		if data, err = os.ReadFile(abs); err != nil {
			return mcp.NewToolResultErrorf("attachment %q not found", rel), nil
		}
	case dataB64 != "":
		if data, err = base64.StdEncoding.DecodeString(dataB64); err != nil {
			return mcp.NewToolResultError("invalid base64: " + err.Error()), nil
		}
	default:
		return mcp.NewToolResultError("provide the .ics via bridge_filename, source_path, attachment or data (base64)"), nil
	}
	res, errOut := s.importCalendar(ctx, calendarIntentOf(project, fnForExt, req), data)
	if errOut == nil && res != nil && !res.IsError && consume != "" && !req.GetBool("dry_run", false) {
		_ = os.Remove(consume)
	}
	return res, errOut
}

// importCalendar adds the events of an .ics file to the note: to its first
// calendar, or to a calendar at its end; a note that does not exist is made,
// type: calendar.
func (s *Server) importCalendar(ctx context.Context, in calendarIntent, data []byte) (*mcp.CallToolResult, error) {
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
		return mcp.NewToolResultErrorf("note_path %q: a calendar goes into a .md note", notePath), nil
	}
	rel, err := s.vault.Rel(notePath)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("invalid note path", err), nil
	}
	tok, errRes := s.authorizeWrite(ctx, rel)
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
	var imp *calendar.NoteImport
	if in.DryRun {
		var existing *vault.Note
		if n, err := s.vault.Load(rel); err == nil {
			existing = n
		}
		if imp, err = build(existing); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultJSON(calendarImportOut(rel, imp, existing == nil, true, ""))
	}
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
