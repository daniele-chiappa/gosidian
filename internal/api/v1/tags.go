package v1

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/index"
)

type tagView struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// handleTags returns the tag set with counts. Filter by `?project=`
// (top-level dir) to scope results to a single project's notes.
func (r *Router) handleTags(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	if r.deps.Index == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeServerUnavailable, "index not configured")
		return
	}
	project := strings.TrimSpace(req.URL.Query().Get("project"))
	p := principalFromContext(req)
	var out []tagView
	var err error
	switch {
	case project != "":
		if !r.canAccessProject(p, project) {
			WriteJSON(w, http.StatusOK, map[string]any{"items": []tagView{}, "total": 0})
			return
		}
		raw, e := r.deps.Index.TagsByProject(project)
		out, err = tagViews(raw), e
	default:
		// The owner: the vault's tags; anyone else: the projects they read.
		out, err = r.visibleTags(p)
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

// handleTagByName lists notes carrying a specific tag. The tag name
// is everything after `/api/v1/tags/`. Trailing slashes are tolerated.
// Filter by `?project=` to intersect with a project; useful for
// "show me all status:in-progress notes in this project" queries.
func (r *Router) handleTagByName(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	if r.deps.Index == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeServerUnavailable, "index not configured")
		return
	}
	tag := strings.TrimSuffix(strings.TrimPrefix(req.URL.Path, "/api/v1/tags/"), "/")
	if tag == "" {
		WriteError(w, http.StatusBadRequest, CodeValidationRequired, "tag name required")
		return
	}
	project := strings.TrimSpace(req.URL.Query().Get("project"))

	rows, err := r.deps.Index.NotesByTag(tag)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	visible := r.visibleFn(principalFromContext(req))
	out := make([]noteSummary, 0, len(rows))
	for _, n := range rows {
		if project != "" && !strings.HasPrefix(n.Path, project+"/") && n.Path != project {
			continue
		}
		if !visible(n.Path) {
			continue
		}
		out = append(out, noteSummary{Path: n.Path, Title: n.Title})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

// tagViews is the wire shape of the index's tag counts, never nil.
func tagViews(raw []index.TagCount) []tagView {
	out := make([]tagView, 0, len(raw))
	for _, t := range raw {
		out = append(out, tagView{Tag: t.Tag, Count: t.Count})
	}
	return out
}

// visibleTags returns the tag counts the principal may see. The owner gets
// the full vault tag set; everyone else gets tags aggregated over the
// projects they may read, so private tags never leak through the tag list.
func (r *Router) visibleTags(p authz.Principal) ([]tagView, error) {
	if r.seesAllProjects(p) {
		raw, err := r.deps.Index.Tags()
		if err != nil {
			return nil, err
		}
		return tagViews(raw), nil
	}
	merged := map[string]int{}
	names, err := r.deps.Vault.ProjectNames()
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if !r.canAccessProject(p, name) {
			continue
		}
		raw, err := r.deps.Index.TagsByProject(name)
		if err != nil {
			return nil, err
		}
		for _, t := range raw {
			merged[t.Tag] += t.Count
		}
	}
	out := make([]tagView, 0, len(merged))
	for tag, c := range merged {
		out = append(out, tagView{Tag: tag, Count: c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tag < out[j].Tag })
	return out, nil
}
