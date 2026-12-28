package v1

import (
	"net/http"
	"strings"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/metrics"
)

type searchHit struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	// Missing: the words of the query a partial hit's note lacks.
	Missing []string `json:"missing,omitempty"`
}

// handleSearch runs the FTS index against the query and returns
// `hits[]`. Filters: `?project=` scopes to a top-level dir; `?limit=`
// caps results (default 20, max 200). Snippets are stripped of the
// `<mark>` highlight tags the index returns — the SPA emphasizes
// matches client-side via the same query terms, so the wire payload
// stays plain text.
func (r *Router) handleSearch(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	if r.deps.Index == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeServerUnavailable, "index not configured")
		return
	}
	q := strings.TrimSpace(req.URL.Query().Get("q"))
	if q == "" {
		WriteError(w, http.StatusBadRequest, CodeValidationRequired, "q is required")
		return
	}
	limit := limitParam(req, 20, 200)
	project := strings.TrimSpace(req.URL.Query().Get("project"))
	p := principalFromContext(req)

	scope, err := r.searchScope(p, project)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	hits, err := r.deps.Index.SearchWith(q, index.SearchOptions{Limit: limit, Projects: scope, View: r.readerView(p)})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}

	// canSee repeats the query's filter as defence in depth.
	out := make([]searchHit, 0, len(hits))
	partial := 0
	visible := r.visibleFn(p)
	for _, h := range hits {
		if !visible(h.Path) {
			continue
		}
		out = append(out, searchHit{
			Path:    h.Path,
			Title:   h.Title,
			Snippet: stripMarkAPI(h.Snippet),
			Missing: h.Missing,
		})
		if len(h.Missing) > 0 {
			partial++
		}
	}
	metrics.CountSearch("web", len(out), partial)
	WriteJSON(w, http.StatusOK, map[string]any{"hits": out})
}

// stripMarkAPI mirrors mcp.stripMarkTags but lives in this package to
// avoid the api/v1 → mcp dependency. The two implementations are
// trivial duplications; if a third audience needs the same stripping
// it should be lifted into internal/index alongside the Search call.
func stripMarkAPI(s string) string {
	s = strings.ReplaceAll(s, "<mark>", "")
	s = strings.ReplaceAll(s, "</mark>", "")
	return s
}
