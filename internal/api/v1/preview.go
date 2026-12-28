package v1

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/dbschema"
	"github.com/gosidian/gosidian/internal/diagram"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/vault"
	"github.com/gosidian/gosidian/internal/views"
)

// withNoteExts lists target with each recognised note extension appended.
func withNoteExts(target string) []string {
	exts := vault.NoteExtensions()
	out := make([]string, 0, len(exts))
	for _, e := range exts {
		out = append(out, target+e)
	}
	return out
}

// previewRequest carries raw markdown from the editor split-pane.
type previewRequest struct {
	Markdown string `json:"markdown"`
	// Path is the note being previewed, when there is one: its views
	// resolve this.<field> against it (IMP-127).
	Path string `json:"path,omitempty"`
	// Cut asks for the cut view of the note at Path instead (IMP-170).
	Cut *cutRequest `json:"cut,omitempty"`
}

// previewResponse returns the note rendered as HTML for the SPA's preview
// pane. It is NOT sanitized: goldmark runs with WithUnsafe, so a note's raw
// HTML (scripts and event handlers included) comes out as written. The SPA
// sanitizes it with DOMPurify (sanitizePreviewHtml, MarkdownPreview.vue),
// and any other consumer of this HTML must do the same (IMP-128).
type previewResponse struct {
	HTML string `json:"html"`
	// Views holds the note's views in the form the web UI's editors use,
	// in the order of the data-view index of their placeholder in HTML.
	Views []views.Data `json:"views,omitempty"`
	// DiagramLinks resolves the [[links]] of the note's diagrams, embeds
	// included, as its other links are: the target as written (heading
	// included, alias left out) → the note's path. The SPA draws the
	// diagrams and opens these; a target that resolves to no note the
	// reader may see is not there (IMP-169). The notes of the events of its
	// calendars are in it too (IMP-240).
	DiagramLinks map[string]string `json:"diagram_links,omitempty"`
	// Cut is the cut view, when asked: HTML is then empty.
	Cut *cutResponse `json:"cut,omitempty"`
}

// handlePreview renders markdown to HTML through the same parser
// stack as the MCP `memory_get` rendered-body output. Wikilinks are resolved against the live
// index so the preview shows resolved links and dangling-link
// indicators identically to the read view.
func (r *Router) handlePreview(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	if r.deps.Renderer == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeServerUnavailable, "renderer not configured")
		return
	}
	var body previewRequest
	if err := DecodeJSON(req, &body); err != nil {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
		return
	}

	p := principalFromContext(req)
	if body.Cut != nil {
		cut, err := r.previewCut(req.Context(), p, callerOf(req), body.Path, body.Markdown, body.Cut)
		var bad *cutRequestError
		switch {
		case errors.As(err, &bad):
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
			return
		case err != nil:
			slog.Default().Warn("api/v1: the cut view", "path", body.Path, "err", err)
			WriteError(w, http.StatusInternalServerError, CodeServerInternal, "the cut view failed: see the server log")
			return
		}
		WriteJSON(w, http.StatusOK, previewResponse{Cut: cut})
		return
	}
	md := []byte(body.Markdown)
	var data []views.Data
	if r.deps.Index != nil {
		// ```view blocks become their computed result before rendering
		// (IMP-127), queried with the reader's own scope.
		c := views.Context{
			This:     views.ThisOf(body.Path, md),
			Today:    time.Now(),
			Schema:   r.viewSchema(p),
			CanWrite: r.viewCanWrite(p),
			Resolve:  previewResolver{r: r, p: p}.resolveFrom,
			Load:     r.viewLoad(p),
		}
		md, data = views.RenderNoteData(md, c, r.viewQuery(p))
	}
	resolver := previewResolver{r: r, p: p, note: body.Path}
	html, err := r.deps.Renderer.Render(md, resolver)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, "render: "+err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, previewResponse{HTML: html, Views: data, DiagramLinks: diagramLinks(md, resolver)})
}

// diagramLinks resolves the [[links]] of the diagrams and the calendars in
// md; nil without any.
func diagramLinks(md []byte, resolver previewResolver) map[string]string {
	var out map[string]string
	links := diagram.LinksIn(md)
	// A note that never says the word pays no search for calendars (ADR-040).
	if bytes.Contains(md, []byte(calendar.Lang)) {
		links = append(links, calendar.LinksIn(md)...)
	}
	for _, l := range links {
		note, _, _ := strings.Cut(l.Target, "#")
		if note == "" {
			continue
		}
		if path := resolver.Resolve(note); path != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[l.Target] = path
		}
	}
	return out
}

// previewResolver resolves both `[[wiki-links]]` (Resolve) and `![[image]]`
// embeds (ResolveImage) for the preview renderer, consulting the live index and
// vault. It implements parser.Resolver and parser.ImageResolver.
type previewResolver struct {
	r *Router
	p authz.Principal
	// note is the path of the note being rendered, when known: its own
	// project's notes and attachments come first for a name. Only the
	// project counts: "p/" is enough.
	note string
}

// Resolve translates `[[Note Title]]` into a vault path the principal may see,
// or "" for unknown targets (rendered as a dangling link).
func (pr previewResolver) Resolve(target string) string { return pr.resolveFrom(pr.note, target) }

// resolveFrom is Resolve for a link of the note at from.
func (pr previewResolver) resolveFrom(from, target string) string {
	r := pr.r
	if r.deps.Index == nil {
		return ""
	}
	// Try by exact path first (allows wikilinks like [[folder/Note]]). The
	// extension-less form is tried against every note extension, not just .md,
	// so links to .html notes resolve like they do in the index (BUG-024).
	// NotesByPrefix below only finds notes inside a folder named target, so
	// the note itself is looked up by path here (BUG-086).
	for _, cand := range append([]string{target}, withNoteExts(target)...) {
		if n, err := r.deps.Index.Note(cand); err == nil && n != nil && r.canSee(pr.p, n.Path) {
			return n.Path
		}
	}
	// The index's own resolution, by title or by file name: [[IMP-124]] for
	// p/docs/improvements/IMP-124.md, whose title says more. Backlinks, graph
	// and lint count such a link, so the preview must not show it dangling
	// (BUG-090), nor show another note than theirs: from's project comes
	// first (BUG-169). A note the principal may not see is passed over as one
	// that is not there (BUG-179).
	if p := r.deps.Index.ResolveVisible(from, target, r.pathsFor(pr.p)); p != "" {
		return p
	}
	// What follows compares the title to the target as written, which the
	// index did too but where a "#" (or a space at an end) cuts it there:
	// a note titled "Photo #1", embedded or named in a field. Any other
	// target has no answer left, and a dangling link pays no search.
	if !strings.Contains(target, "#") && strings.TrimSpace(target) == target {
		return ""
	}
	// A note inside a folder named target, by its title (the paths were
	// tried above).
	if rows, err := r.deps.Index.NotesByPrefix(target); err == nil {
		for _, n := range rows {
			if n.Title == target && r.canSee(pr.p, n.Path) {
				return n.Path
			}
		}
	}
	// Fall back to a title scan via search — bounded result set, of the notes
	// the principal may see: the others would take its places, and a private
	// target renders as dangling, not as a live link.
	scope, err := r.searchScope(pr.p, "")
	if err != nil {
		return ""
	}
	if rows, err := r.deps.Index.SearchWith(target, index.SearchOptions{Limit: 5, Projects: scope, View: r.readerView(pr.p)}); err == nil {
		for _, h := range rows {
			if h.Title == target && r.canSee(pr.p, h.Path) {
				return h.Path
			}
		}
	}
	return ""
}

// ResolveImage maps an `![[target]]` embed to an image URL: first an attachment
// by name/path, then a media note (type:image) referenced by name → its image.
// The actual byte access stays gated by the /vault-files handler.
func (pr previewResolver) ResolveImage(target string) string {
	r := pr.r
	if r.deps.Vault == nil {
		return ""
	}
	prefer := ""
	if strings.Contains(pr.note, "/") {
		prefer = projectOf(pr.note)
	}
	visible := func(project string) bool { return r.canAccessProject(pr.p, project) }
	if rel, ok := r.deps.Vault.ResolveAttachment(target, prefer, visible); ok {
		return "/vault-files/" + rel
	}
	if path := pr.Resolve(target); path != "" {
		if note, err := r.deps.Vault.Load(path); err == nil {
			if ref, kind := r.deps.Vault.MediaRefForNote(note.Path, note.Content, r.pathsFor(pr.p)); kind == "image" && !ref.Broken {
				return ref.URL
			}
		}
	}
	return ""
}

// viewSchema resolves the schema a view's columns are typed with: the
// database whose rows are the notes of a folder, when the reader may see
// the database note. Each folder once for the request: a lookup reads every
// database note of the project.
func (r *Router) viewSchema(p authz.Principal) func(folder string) *dbschema.Schema {
	return views.Memo(func(folder string) *dbschema.Schema {
		s, err := dbschema.Covering(r.deps.Index, r.deps.Vault, folder+"/_")
		if err != nil || s == nil || !r.canSee(p, s.Path) {
			return nil
		}
		return s
	})
}

// viewCanWrite reports whether the reader may edit a row's fields from a
// view: a markdown note in a project it may write to.
func (r *Router) viewCanWrite(p authz.Principal) func(path string) bool {
	return func(path string) bool {
		return p.CanWrite() && strings.HasSuffix(strings.ToLower(path), ".md") && r.canWriteProject(p, projectOf(path))
	}
}

// viewLoad reads a note the reader may open, for the embeds of a note
// (![[note#Heading]]); false for any other.
func (r *Router) viewLoad(p authz.Principal) func(path string) ([]byte, bool) {
	return func(path string) ([]byte, bool) {
		if !r.canSee(p, path) {
			return nil, false
		}
		n, err := r.deps.Vault.Load(path)
		if err != nil {
			return nil, false
		}
		return n.Content, true
	}
}

// viewQuery runs the query of a view with the reader's scope, as
// POST /query does: a view never shows a note its reader cannot see. The
// scope and the access are worked out at the first query, for the request:
// the rollups of a table ask many queries.
func (r *Router) viewQuery(p authz.Principal) views.QueryFunc {
	var scope []string
	var visible func(string) bool
	var view *index.View
	return func(o index.QueryOptions) ([]index.QueryHit, int, error) {
		if visible == nil {
			s, err := r.searchScope(p, "")
			if err != nil {
				return nil, 0, err
			}
			scope, visible, view = s, r.visibleFn(p), r.readerView(p)
		}
		o.Projects, o.View = scope, view
		hits, total, err := r.deps.Index.Query(o)
		if err != nil {
			return nil, 0, err
		}
		out := hits[:0]
		for _, h := range hits {
			if !visible(h.Path) {
				total--
				continue
			}
			out = append(out, h)
		}
		return out, total, nil
	}
}
