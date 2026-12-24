package mcp

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// registerTableTools adds the CSV table-note tool (ADR-016). Called from
// registerTools() alongside registerMediaTools().
func (s *Server) registerTableTools() {
	s.impl.AddTool(mcp.NewTool("memory_create_table_note",
		mcp.WithDescription("Create a CSV table note: upload (or reference) a CSV AND create the markdown note that points to it, in one call. The note is a normal .md (frontmatter `type: table` + `media:`), indexed/linked like any note; the web UI renders the CSV as a paginated table. Use it for long tabular data (audit reports, exports) instead of bloating a markdown body. Column headers + row count are inlined into the body for search; cell VALUES are not indexed — write a caption. Requires table_notes (see bootstrap `capabilities`). Provide the CSV ONE way, cheapest first: `attachment` (already-uploaded path), `bridge_filename`, `source_path`, or base64 `data` (last resort)."),
		mcp.WithString("project", mcp.Required(), mcp.Description("Vault project for both the note and the CSV attachment.")),
		mcp.WithString("caption", mcp.Description("Markdown body describing the table — what it contains, where it comes from. Strongly recommended: together with the auto-inlined column headers it is the only searchable text (cell values are not indexed).")),
		mcp.WithString("title", mcp.Description("Note title. Defaults to the CSV filename (without extension) when omitted.")),
		mcp.WithString("path", mcp.Description("Explicit vault-relative note path (e.g. 'proj/audit-2026-07.md'). When omitted, derived as '<project>/<slug(title|filename)>.md'. A missing .md extension is appended.")),
		mcp.WithString("attachment", mcp.Description("PREFERRED: vault-relative path of a CSV you ALREADY uploaded — via the HTTP upload endpoint (your MCP base URL plus /upload) or memory_upload_resource. The note references it, no re-upload. Cheapest path: POST the bytes over HTTP, then pass the returned `path` here.")),
		mcp.WithString("bridge_filename", mcp.Description("The basename of a CSV you staged in the server's bridge dir (GOSIDIAN_MCP_BRIDGE_DIR). Read and consumed server-side — near-zero token cost (co-located deploys).")),
		mcp.WithString("data", mcp.Description("Base64-encoded CSV content. Costly for large files (~1 token/char) — prefer attachment/bridge_filename/source_path. Required only when none of those is used.")),
		mcp.WithString("source_path", mcp.Description("Absolute server-side filesystem path to the CSV. Use when gosidian and the agent share a filesystem; otherwise use data or bridge_filename. Must be inside the vault, the bridge dir, or an allowed upload root.")),
		mcp.WithString("filename", mcp.Description("Original CSV filename for extension validation. Required with data, optional with source_path/bridge_filename/attachment (defaults to basename).")),
	), s.handleCreateTableNote)
}

func (s *Server) handleCreateTableNote(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if !s.vault.TableNotesEnabled() {
		return mcp.NewToolResultError("table notes are disabled on this instance: " + formatTurnOn("table_notes") + ". Meanwhile the CSV can still be stored as a plain attachment (memory_ingest or memory_upload_attachment)"), nil
	}
	return s.createFileNote(ctx, req, fileNote{
		kind: "table",
		file: "csv",
		none: "provide a CSV via attachment (already-uploaded path), bridge_filename, source_path, or data (with filename)",
		check: func(ext string) error {
			if ext != ".csv" {
				return fmt.Errorf("table notes support .csv only; got %q", ext)
			}
			return nil
		},
		render:    s.renderTableNote,
		noCaption: "empty caption: only the column headers are searchable (cell values are not indexed). Add a caption describing the table so an agent can retrieve it.",
	})
}

// renderTableNote is the note of the CSV stored at media, whose headers and
// row count go in its body and in the result. A file that does not parse is
// refused: a table note never points at garbage.
func (s *Server) renderTableNote(title, media, project, caption string, out map[string]any) (string, *mcp.CallToolResult) {
	abs, err := s.vault.Abs(media)
	if err != nil {
		return "", mcp.NewToolResultErrorFromErr("resolve stored csv", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return "", mcp.NewToolResultErrorf("read stored csv %q: %v", media, err)
	}
	cols, rows, err := csvSummary(raw)
	if err != nil {
		return "", mcp.NewToolResultErrorf("invalid CSV (attachment stored at %q): %v", media, err)
	}
	out["columns"], out["rows"] = cols, rows
	return buildTableNote(title, media, project, caption, cols, rows), nil
}

// csvSummary parses raw CSV bytes and returns the header record plus the
// number of data rows (excluding the header). The delimiter is sniffed from
// the first line among comma / semicolon / tab, so European-locale exports
// work out of the box. Ragged rows are tolerated (FieldsPerRecord=-1); a
// structurally unparsable file is an error.
func csvSummary(raw []byte) (cols []string, rows int, err error) {
	firstLine := raw
	if i := bytes.IndexByte(raw, '\n'); i >= 0 {
		firstLine = raw[:i]
	}
	delim := ','
	best := bytes.Count(firstLine, []byte{','})
	if n := bytes.Count(firstLine, []byte{';'}); n > best {
		best, delim = n, ';'
	}
	if n := bytes.Count(firstLine, []byte{'\t'}); n > best {
		delim = '\t'
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return nil, 0, fmt.Errorf("no header row: %w", err)
	}
	for {
		if _, err := r.Read(); err != nil {
			if err == io.EOF {
				return header, rows, nil
			}
			return nil, 0, err
		}
		rows++
	}
}

// buildTableNote assembles the markdown source of a CSV table note: the
// frontmatter (title, type:table, media pointer, project + type:table tags)
// followed by the caption and the auto-generated summary line — column
// headers + row count — which is what lands in FTS for this note.
func buildTableNote(title, mediaPath, project, caption string, cols []string, rows int) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", yamlQuote(title))
	b.WriteString("type: table\n")
	fmt.Fprintf(&b, "media: %s\n", mediaPath)
	fmt.Fprintf(&b, "tags: [%s, type:table]\n", project)
	b.WriteString("---\n\n")
	if c := strings.TrimSpace(caption); c != "" {
		b.WriteString(c)
		b.WriteString("\n\n")
	}
	fmt.Fprintf(&b, "Columns: %s\n", strings.Join(cols, ", "))
	fmt.Fprintf(&b, "Rows: %d\n", rows)
	return b.String()
}
