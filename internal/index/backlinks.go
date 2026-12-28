package index

import (
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type Backlink struct {
	Path  string
	Title string
	// Fields are the frontmatter keys whose values link here (IMP-127
	// iteration 2), sorted; nil when the links are in the body only.
	Fields []string
}

// Backlinks returns the notes v reads that link to the given note path as v
// sees the links, from the body or from a frontmatter value. The fields come a row each: joined by
// GROUP_CONCAT and split on its comma, a key with a comma in it became two
// fields that are not there (IMP-162, S4-13).
func (i *Index) Backlinks(path string, v *View) ([]Backlink, error) {
	// Before the rows below, which hold a connection.
	moved, err := i.movedLinks(v.knows(), []string{path})
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Query(`
        SELECT DISTINCT n.path, n.title, COALESCE(l.field, '')
        FROM links l
        JOIN notes n ON n.id = l.src_id
        WHERE l.target_path = ?
        ORDER BY n.path
    `, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Backlink
	for rows.Next() {
		var p, title, field string
		if err := rows.Scan(&p, &title, &field); err != nil {
			return nil, err
		}
		if !v.reads(p) {
			continue
		}
		if len(out) == 0 || out[len(out)-1].Path != p {
			out = append(out, Backlink{Path: p, Title: title})
		}
		if field != "" {
			b := &out[len(out)-1]
			b.Fields = append(b.Fields, field)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, m := range moved {
		if !v.reads(m.src) {
			continue
		}
		k, found := slices.BinarySearchFunc(out, m.src, func(b Backlink, p string) int { return strings.Compare(b.Path, p) })
		if !found {
			out = slices.Insert(out, k, Backlink{Path: m.src, Title: m.title})
		}
		if m.field != "" && !slices.Contains(out[k].Fields, m.field) {
			out[k].Fields = append(out[k].Fields, m.field)
		}
	}
	for k := range out {
		sort.Strings(out[k].Fields)
	}
	return out, nil
}

// IsSelfLink reports whether a wikilink target points inside the linking
// note itself ([[#heading]], [[#^block]]). Obsidian resolves it on the
// current note, but there is no cross-note edge to record, so the index
// leaves it unresolved (TargetPath "") on purpose: broken-link checks must
// skip it rather than read the empty TargetPath as "does not resolve".
func IsSelfLink(target string) bool {
	return strings.HasPrefix(strings.TrimSpace(target), "#")
}

// IsPlaceholder reports a scaffold placeholder such as {{PROJECT}} in a
// wikilink target or a tag: template notes (global/templates/...) carry them
// on purpose until memory_project_scaffold fills them in, so health checks
// must not count them as broken links or unknown tags.
func IsPlaceholder(s string) bool {
	open := strings.Index(s, "{{")
	return open >= 0 && strings.Contains(s[open:], "}}")
}

// Outlink is a resolved outgoing link of a note.
type Outlink struct {
	Target     string
	TargetPath string // empty if unresolved
	Alias      string
	Field      string // the frontmatter key of the link, "" in the body
}

// Outlinks returns the note's links, resolved where they resolve, in the
// order written: the frontmatter's first, then the body's.
func (i *Index) Outlinks(path string) ([]Outlink, error) {
	rows, err := i.db.Query(`
        SELECT l.target, COALESCE(l.target_path, ''), COALESCE(l.alias, ''), COALESCE(l.field, '')
        FROM links l
        JOIN notes n ON n.id = l.src_id
        WHERE n.path = ?
        ORDER BY l.field IS NULL, l.rowid
    `, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Outlink
	for rows.Next() {
		var o Outlink
		if err := rows.Scan(&o.Target, &o.TargetPath, &o.Alias, &o.Field); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// OutlinksVisible is Outlinks for a reader who sees the notes visible lets
// through (nil, every one): a link that reaches another note is resolved as
// if that note were not there (BUG-179).
func (i *Index) OutlinksVisible(path string, visible func(path string) bool) ([]Outlink, error) {
	outs, err := i.Outlinks(path)
	if err != nil || visible == nil {
		return outs, err
	}
	for k, o := range outs {
		if o.TargetPath != "" && !visible(o.TargetPath) {
			outs[k].TargetPath = i.ResolveVisible(path, o.Target, visible)
		}
	}
	return outs, nil
}

// GraphNode is a note of the graph view (GraphData).
type GraphNode struct {
	Path    string
	Title   string
	Project string
	Degree  int
	// Mtime is the note's last-modified unix time; 0 on synthesized
	// cross-project foreign endpoints (unknown without a second query).
	Mtime int64
}

// GraphEdge is a link of the graph view, both directions in one.
type GraphEdge struct {
	From         string
	To           string
	Count        int
	CrossProject bool // at least one endpoint lies outside the selected project
}

func topLevel(path string) string {
	if idx := strings.Index(path, "/"); idx > 0 {
		return path[:idx]
	}
	return ""
}

// GraphData returns nodes + undirected aggregated edges for the graph view:
// the notes v reads, and the links between them as v sees them. When project == "" every note is included. When project != "":
//   - includeCross=false → behaviour pre-v1.6: only edges whose both
//     endpoints live under the project are returned.
//   - includeCross=true → edges with exactly one endpoint under the project
//     are also returned, and the "foreign" endpoint is synthesized as a node
//     so the UI can draw it. Such edges carry CrossProject=true.
//
// Edges are deduplicated as undirected: a wikilink A→B and a reverse B→A
// collapse to a single edge with Count = sum. Self-loops are dropped.
// Node.Degree is the number of unique undirected edges the node takes part in.
func (i *Index) GraphData(project string, includeCross bool, v *View) ([]GraphNode, []GraphEdge, error) {
	query, args := `SELECT path, title, mtime FROM notes ORDER BY path`, []any(nil)
	if project != "" {
		query, args = `SELECT path, title, mtime FROM notes WHERE path LIKE ? ESCAPE '\' ORDER BY path`, []any{likeUnder(project)}
	}
	nodeRows, err := i.db.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}

	// The position of each node in nodes, which grows with the nodes of
	// other projects below: a pointer into it would count a degree in a
	// copy it left behind.
	nodeByPath := make(map[string]int)
	var nodes []GraphNode
	for nodeRows.Next() {
		var n GraphNode
		if err := nodeRows.Scan(&n.Path, &n.Title, &n.Mtime); err != nil {
			nodeRows.Close()
			return nil, nil, err
		}
		if !v.reads(n.Path) {
			continue
		}
		n.Project = topLevel(n.Path)
		nodes = append(nodes, n)
	}
	nodeRows.Close()
	if err := nodeRows.Err(); err != nil {
		return nil, nil, err
	}

	// Index by path for quick membership + degree accumulation.
	for i := range nodes {
		nodeByPath[nodes[i].Path] = i
	}

	type edgeKey struct{ a, b string }
	type edgeAcc struct {
		count        int
		crossProject bool
	}
	agg := make(map[edgeKey]*edgeAcc)
	// Track foreign endpoints we decided to admit so we emit nodes for them.
	foreign := make(map[string]struct{})

	err = i.eachEdge(project, includeCross, v, func(from, to string) {
		if from == to {
			return
		}

		_, fromIn := nodeByPath[from]
		_, toIn := nodeByPath[to]
		switch {
		case fromIn && toIn:
			// standard intra-project edge
		case (fromIn || toIn) && project != "" && includeCross:
			// one endpoint outside the selected project — admitted, when v
			// reads it.
			if !v.reads(from) || !v.reads(to) {
				return
			}
			if !fromIn {
				foreign[from] = struct{}{}
			}
			if !toIn {
				foreign[to] = struct{}{}
			}
		default:
			return
		}

		a, b := from, to
		if a > b {
			a, b = b, a
		}
		k := edgeKey{a, b}
		cur := agg[k]
		if cur == nil {
			cur = &edgeAcc{}
			agg[k] = cur
		}
		cur.count++
		// The edge is cross-project if at least one endpoint is foreign.
		cur.crossProject = cur.crossProject || !fromIn || !toIn
	})
	if err != nil {
		return nil, nil, err
	}

	// Synthesize nodes for foreign endpoints + index them for degree bumping,
	// each with its note's title, or its path for none.
	for p := range foreign {
		n := GraphNode{Path: p, Project: topLevel(p)}
		if err := i.db.QueryRow(`SELECT title FROM notes WHERE path = ?`, p).Scan(&n.Title); err != nil && err != sql.ErrNoRows {
			return nil, nil, err
		}
		if n.Title == "" {
			n.Title = p
		}
		nodeByPath[p] = len(nodes)
		nodes = append(nodes, n)
	}

	edges := make([]GraphEdge, 0, len(agg))
	for k, acc := range agg {
		edges = append(edges, GraphEdge{
			From:         k.a,
			To:           k.b,
			Count:        acc.count,
			CrossProject: acc.crossProject,
		})
		if n, ok := nodeByPath[k.a]; ok {
			nodes[n].Degree++
		}
		if n, ok := nodeByPath[k.b]; ok {
			nodes[n].Degree++
		}
	}

	return nodes, edges, nil
}

// eachEdge gives yield the links edgeRows selects, then those that reach
// another note for v (movedLinks), whatever the project: the callers check
// the ends, as v may not read them either.
func (i *Index) eachEdge(project string, includeCross bool, v *View, yield func(from, to string)) error {
	moved, err := i.movedLinks(v.knows(), nil)
	if err != nil {
		return err
	}
	rows, err := i.edgeRows(project, includeCross)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			return err
		}
		yield(from, to)
	}
	for _, m := range moved {
		yield(m.src, m.to)
	}
	return rows.Err()
}

// edgeRows selects the resolved links as (source path, target path): all of
// them, or for a project those with both ends under it, or with
// includeCross one end. The callers check the ends again; the condition
// spares them reading the links of the rest of the vault.
func (i *Index) edgeRows(project string, includeCross bool) (*sql.Rows, error) {
	q := `SELECT s.path, l.target_path FROM links l JOIN notes s ON s.id = l.src_id
		WHERE l.target_path IS NOT NULL AND l.target_path <> ''`
	if project == "" {
		return i.db.Query(q)
	}
	under := likeUnder(project)
	if includeCross {
		return i.db.Query(q+` AND (s.path LIKE ? ESCAPE '\' OR l.target_path LIKE ? ESCAPE '\')`, under, under)
	}
	return i.db.Query(q+` AND s.path LIKE ? ESCAPE '\' AND l.target_path LIKE ? ESCAPE '\'`, under, under)
}

// Projects returns the sorted list of distinct top-level folders containing notes.
// It walks the path index a project at a time: one lookup finds the first
// note of a project and the next starts past its last, so a vault of many
// notes costs as many lookups as it has projects, not a read of every note.
func (i *Index) Projects() ([]string, error) {
	var out []string
	from := ""
	for {
		var path string
		err := i.db.QueryRow(`SELECT path FROM notes WHERE path >= ? AND instr(path, '/') > 0 ORDER BY path LIMIT 1`, from).Scan(&path)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return nil, err
		}
		project, _, _ := strings.Cut(path, "/")
		if project != "" {
			out = append(out, project)
		}
		// '0' comes right after '/': every path under project sorts below this.
		from = project + "0"
	}
	sort.Strings(out)
	return out, nil
}

// Hub is a most-connected note in the wikilink graph, ranked by undirected
// degree. Surfaced by the memory_hubs MCP tool — the "god nodes" of a vault,
// the inverse signal of orphan-note.
type Hub struct {
	Path   string
	Title  string
	Degree int
}

// Hubs returns the most-connected notes v reads, by the links between them,
// ranked by undirected degree desc
// (ties broken by path for determinism). project scopes to a top-level folder
// (empty = whole vault); degree then counts only intra-project edges, matching
// GraphData(project, includeCross=false). Notes with zero degree are omitted —
// a hub has links by definition. limit caps the result (<=0 → 20).
func (i *Index) Hubs(project string, limit int, v *View) ([]Hub, error) {
	if limit <= 0 {
		limit = 20
	}
	nodes, _, err := i.GraphData(project, false, v)
	if err != nil {
		return nil, err
	}
	out := make([]Hub, 0, len(nodes))
	for _, n := range nodes {
		if n.Degree == 0 {
			continue
		}
		out = append(out, Hub{Path: n.Path, Title: n.Title, Degree: n.Degree})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Degree != out[b].Degree {
			return out[a].Degree > out[b].Degree
		}
		return out[a].Path < out[b].Path
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// adjacency builds the undirected adjacency list of the resolved-wikilink
// graph as v sees it, vault-wide. Self-loops and duplicate edges collapse. Neighbour slices
// are sorted so BFS traversal — and therefore the returned shortest path — is
// deterministic when several shortest paths exist.
func (i *Index) adjacency(v *View) (map[string][]string, error) {
	set := make(map[string]map[string]struct{})
	add := func(a, b string) {
		m := set[a]
		if m == nil {
			m = make(map[string]struct{})
			set[a] = m
		}
		m[b] = struct{}{}
	}
	err := i.eachEdge("", false, v, func(from, to string) {
		if from == to || !v.reads(from) || !v.reads(to) {
			return
		}
		add(from, to)
		add(to, from)
	})
	if err != nil {
		return nil, err
	}
	adj := make(map[string][]string, len(set))
	for node, nbrs := range set {
		list := make([]string, 0, len(nbrs))
		for n := range nbrs {
			list = append(list, n)
		}
		sort.Strings(list)
		adj[node] = list
	}
	return adj, nil
}

// BFSPath returns the shortest path of note paths connecting from→to over the
// undirected wikilink graph (resolved links only), inclusive of both
// endpoints. Returns nil (and no error) when the two notes exist but are not
// connected within maxDepth. maxDepth <= 0 means unbounded. A missing endpoint
// is a typed error (so callers can distinguish "not found" from "no path").
// The path goes only through the notes v reads: cut off after it was found,
// one through another note hid a longer one the reader may see, which told
// that the other note is there (BUG-179).
func (i *Index) BFSPath(from, to string, maxDepth int, v *View) ([]string, error) {
	fn, err := i.Note(from)
	if err != nil {
		return nil, err
	}
	if fn == nil {
		return nil, fmt.Errorf("note %q not found", from)
	}
	tn, err := i.Note(to)
	if err != nil {
		return nil, err
	}
	if tn == nil {
		return nil, fmt.Errorf("note %q not found", to)
	}
	if !v.reads(from) || !v.reads(to) {
		return nil, nil
	}
	if from == to {
		return []string{from}, nil
	}
	adj, err := i.adjacency(v)
	if err != nil {
		return nil, err
	}
	prev := map[string]string{from: ""}
	depth := map[string]int{from: 0}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if maxDepth > 0 && depth[cur] >= maxDepth {
			continue
		}
		for _, nb := range adj[cur] {
			if _, seen := prev[nb]; seen {
				continue
			}
			prev[nb] = cur
			depth[nb] = depth[cur] + 1
			if nb == to {
				// Reconstruct from→to by walking parents back from `to`.
				rev := []string{to}
				for p := cur; p != ""; p = prev[p] {
					rev = append(rev, p)
				}
				for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
					rev[l], rev[r] = rev[r], rev[l]
				}
				return rev, nil
			}
			queue = append(queue, nb)
		}
	}
	return nil, nil
}
