package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/vault"
)

// apiTreeNode is the JSON projection of the sidebar tree shipped to
// the SPA; `kind` picks the node's component.
type apiTreeNode struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Title is a note's title where it is not its file name, so the row
	// can show it (IMP-219, F-19); the index has it already.
	Title         string `json:"title,omitempty"`
	IsDir         bool   `json:"is_dir"`
	IsProjectRoot bool   `json:"is_project_root,omitempty"`
	Kind          string `json:"kind"`
	NoteCount     int    `json:"note_count,omitempty"`
	InProgress    bool   `json:"in_progress,omitempty"`
	HiddenFromMCP bool   `json:"hidden_from_mcp,omitempty"`
	SkipGitSync   bool   `json:"skip_git_sync,omitempty"`
	// IN is what the project's IN folder holds, on its node (kind "in"):
	// the tree shows the folder, not its files (IMP-172).
	IN       *infolder.Counts `json:"in,omitempty"`
	Children []*apiTreeNode   `json:"children,omitempty"`
}

// handleTree returns the sidebar tree as JSON. Filters: ?project=X
// scopes to a top-level dir; the response is the corresponding
// subtree (still rooted on the project node so the SPA can render
// breadcrumbs cleanly).
//
// HiddenFromMCP is NOT filtered here — it's an MCP-listing concern,
// orthogonal to web visibility; the flag is surfaced on the node so the
// SPA can render an icon hint. Only the owner sees every project; anyone
// else sees the notes of the projects they may read (visibleFn), filtered
// while collecting paths below.
func (r *Router) handleTree(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	if r.deps.Index == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeServerUnavailable, "index not configured")
		return
	}
	project := strings.TrimSpace(req.URL.Query().Get("project"))

	// Source of truth: the index lists every note path. Building from
	// the index avoids a filesystem walk and respects deletions
	// already reflected there. A project's tree reads that project's
	// notes only.
	var rows []index.NoteRow
	var err error
	if project == "" {
		rows, err = r.deps.Index.AllNotes()
	} else {
		rows, err = r.deps.Index.NotesAtOrUnder(project)
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	visible := r.visibleFn(principalFromContext(req))
	paths := make([]string, 0, len(rows))
	titles := map[string]string{}
	for _, n := range rows {
		if project != "" && !strings.HasPrefix(n.Path, project+"/") && n.Path != project {
			continue
		}
		// Per-account visibility: only the owner sees every project.
		if !visible(n.Path) {
			continue
		}
		paths = append(paths, n.Path)
		if base := path.Base(n.Path); n.Title != "" && n.Title != strings.TrimSuffix(base, path.Ext(base)) {
			titles[n.Path] = n.Title
		}
	}
	// Obsidian bases and canvases are no notes, so the index does not hold
	// them: they are read off the vault, read-only (IMP-118, IMP-144).
	if r.deps.Vault != nil {
		files, _ := r.deps.Vault.ListBasesAndCanvases(project)
		for _, b := range files {
			if visible(b) {
				paths = append(paths, b)
			}
		}
	}

	// In-progress flag: notes tagged status:in-progress get a badge in
	// the UI. One round-trip to the tag index covers everything visible.
	inProgress := map[string]bool{}
	if rows, err := r.deps.Index.NotesByTag("status:in-progress"); err == nil {
		for _, n := range rows {
			inProgress[n.Path] = true
		}
	}

	root := buildAPITree(paths, titles, inProgress)
	r.annotateProjectFlags(root)
	computeAPINoteCount(root)
	body, err := json.Marshal(map[string]any{"root": root})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	// The web UI asks again at each write in the vault (IMP-225): a tree
	// that has not changed, as after an edit of a note's body, answers 304
	// without a body. Weak, as gzip may change the bytes; never stored,
	// since it says what the account may see.
	sum := sha256.Sum256(body)
	etag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	if req.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n'))
}

// buildAPITree assembles the tree from a flat list of slash-separated
// paths, with the titles of the notes not named by their file. A folder
// and a file may share a path; a path given twice is one node.
func buildAPITree(paths []string, titles map[string]string, inProgress map[string]bool) *apiTreeNode {
	root := &apiTreeNode{Name: "", Path: "", IsDir: true, Kind: "folder"}
	// The folders and the files made so far, by path: a folder of thousands
	// of notes is not scanned for each of them.
	dirs := map[string]*apiTreeNode{}
	files := map[string]bool{}
	for _, p := range paths {
		cur := root
		start := 0
		for i := 0; ; i++ {
			end := strings.IndexByte(p[start:], '/')
			if end < 0 {
				break
			}
			end += start
			dir := dirs[p[:end]]
			if dir == nil {
				dir = &apiTreeNode{Name: p[start:end], Path: p[:end], IsDir: true, IsProjectRoot: i == 0, Kind: "folder"}
				dirs[dir.Path] = dir
				cur.Children = append(cur.Children, dir)
			}
			cur, start = dir, end+1
		}
		if files[p] {
			continue
		}
		files[p] = true
		cur.Children = append(cur.Children, &apiTreeNode{
			Name:       p[start:],
			Path:       p,
			Kind:       classifyAPIKind(p),
			Title:      titles[p],
			InProgress: inProgress[p],
		})
	}
	sortAPITree(root)
	return root
}

// classifyAPIKind is the kind of a file of the tree: base, canvas, an
// index file, or a note by the folder it is in.
func classifyAPIKind(path string) string {
	if vault.IsBaseFile(path) {
		return "base"
	}
	if vault.IsCanvasFile(path) {
		return "canvas"
	}
	lower := strings.ToLower(path)
	base := path
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	baseLower := strings.ToLower(base)
	if baseLower == "readme.md" || baseLower == "hot.md" || baseLower == "log.md" {
		return "index"
	}
	parts := strings.Split(lower, "/")
	for _, seg := range parts[:len(parts)-1] {
		switch seg {
		case "plans":
			return "plan"
		case "skills":
			return "skill"
		case "memory":
			return "memory"
		case "agents":
			return "agent"
		case "docs":
			return "doc"
		}
	}
	return "note"
}

func sortAPITree(n *apiTreeNode) {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return a.Name < b.Name
	})
	for _, c := range n.Children {
		sortAPITree(c)
	}
}

func computeAPINoteCount(n *apiTreeNode) int {
	if !n.IsDir {
		return 1
	}
	total := 0
	for _, c := range n.Children {
		total += computeAPINoteCount(c)
	}
	n.NoteCount = total
	return total
}

// annotateProjectFlags sets HiddenFromMCP/SkipGitSync on the
// project-root nodes from the per-project flag store. The flags don't
// recurse into children — they're a project-level setting, and the
// SPA shows them as a single badge on the project header.
func (r *Router) annotateProjectFlags(root *apiTreeNode) {
	if r.deps.Projects == nil {
		return
	}
	for _, c := range root.Children {
		if !c.IsProjectRoot {
			continue
		}
		flags := r.deps.Projects.Get(c.Name)
		c.HiddenFromMCP = flags.HiddenFromMCP
		c.SkipGitSync = flags.SkipGitSync
		if flags.UseIN {
			n := &apiTreeNode{Name: vault.INFolder, Path: vault.INRoot(c.Name), IsDir: true, Kind: "in", IN: &infolder.Counts{}}
			if r.deps.IN != nil {
				if counts, err := r.deps.IN.Store().Counts(c.Name); err == nil {
					n.IN = &counts
				}
			}
			c.Children = append([]*apiTreeNode{n}, c.Children...)
		}
	}
}
