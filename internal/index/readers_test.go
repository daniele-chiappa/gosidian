package index

import (
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// edgesOf is what the links are for a reader, worked out link by link from
// the notes: the check of what the index gives from links and link_alts.
type edgesOf struct {
	back  map[string]map[string][]string // by note, the notes that link to it, with their fields
	count map[[2]string]int              // links between two notes, either way
}

func plainEdges(t *testing.T, idx *Index, paths []string, v *View) edgesOf {
	t.Helper()
	e := edgesOf{back: map[string]map[string][]string{}, count: map[[2]string]int{}}
	for _, p := range paths {
		if !v.reads(p) {
			continue
		}
		outs, err := idx.Outlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outs {
			to := idx.ResolveVisible(p, o.Target, v.knows())
			if want := idx.Resolve(p, o.Target); o.TargetPath != want {
				// A link that reaches its own project waits for the next
				// boot to go to a better answer written later.
				if own := ownFolder(p); own == "" || !strings.HasPrefix(o.TargetPath, own) {
					t.Fatalf("%s: [[%s]] is stored as %q, resolves to %q", p, o.Target, o.TargetPath, want)
				}
				to = o.TargetPath
			}
			if to == "" {
				continue
			}
			if e.back[to] == nil {
				e.back[to] = map[string][]string{}
			}
			fields := e.back[to][p]
			if o.Field != "" && !slices.Contains(fields, o.Field) {
				fields = append(fields, o.Field)
				sort.Strings(fields)
			}
			e.back[to][p] = fields
			if to != p && v.reads(to) {
				a, b := min(p, to), max(p, to)
				e.count[[2]string{a, b}]++
			}
		}
	}
	return e
}

// checkView compares every reader of the links with plainEdges.
func checkView(t *testing.T, idx *Index, paths []string, v *View) {
	t.Helper()
	want := plainEdges(t, idx, paths, v)
	counts, err := idx.backlinkCounts(paths, jsonList(paths), v)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if v != nil && !v.Knows(p) {
			continue // nobody asks for the links to a note it does not know of
		}
		bl, err := idx.Backlinks(p, v)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]string{}
		for _, b := range bl {
			got[b.Path] = b.Fields
		}
		w := want.back[p]
		if w == nil {
			w = map[string][]string{}
		}
		if !reflect.DeepEqual(got, w) {
			t.Fatalf("backlinks of %s = %v, want %v", p, got, w)
		}
		if !slices.IsSortedFunc(bl, func(a, b Backlink) int { return strings.Compare(a.Path, b.Path) }) {
			t.Fatalf("backlinks of %s are not in order: %v", p, bl)
		}
		n := len(w)
		if _, self := w[p]; self {
			n--
		}
		if counts[p] != n {
			t.Fatalf("%s: %d backlinks counted, want %d", p, counts[p], n)
		}
		for _, op := range []string{OpContains, OpNe} {
			for _, field := range []string{LinksField, "related"} {
				hits, _, err := idx.Query(QueryOptions{Where: []FieldCond{{Field: field, Op: op, Values: []string{p}, Link: true}},
					Sort: "path", Limit: 1000, View: v})
				if err != nil {
					t.Fatal(err)
				}
				for _, src := range paths {
					fields, links := w[src]
					if field != LinksField {
						links = slices.Contains(fields, field)
					}
					found := slices.ContainsFunc(hits, func(h QueryHit) bool { return h.Path == src })
					if v.reads(src) && found != (links == (op == OpContains)) {
						t.Fatalf("%s %s %s: found %s: %v", field, op, p, src, found)
					}
				}
			}
		}
	}
	for _, project := range []string{"", "b"} {
		for _, cross := range []bool{false, true} {
			nodes, edges, err := idx.GraphData(project, cross, v)
			if err != nil {
				t.Fatal(err)
			}
			in := func(p string) bool { return project == "" || strings.HasPrefix(p, project+"/") }
			got, w := map[[2]string]int{}, map[[2]string]int{}
			for _, e := range edges {
				got[[2]string{e.From, e.To}] = e.Count
			}
			for k, n := range want.count {
				if a, b := in(k[0]), in(k[1]); a && b || cross && (a || b) {
					w[k] = n
				}
			}
			if !reflect.DeepEqual(got, w) {
				t.Fatalf("graph of %q, cross %v: %v, want %v", project, cross, got, w)
			}
			for _, n := range nodes {
				if !v.reads(n.Path) {
					t.Fatalf("the graph shows %s", n.Path)
				}
			}
		}
	}
	adj, err := idx.adjacency(v)
	if err != nil {
		t.Fatal(err)
	}
	pairs := 0
	for _, l := range adj {
		pairs += len(l)
	}
	if pairs != 2*len(want.count) {
		t.Fatalf("%d neighbours, want %d", pairs, 2*len(want.count))
	}
}

func jsonList(paths []string) string {
	return `["` + strings.Join(paths, `","`) + `"]`
}

// altsInUse is the rows of link_alts that a link has.
func altsInUse(t *testing.T, idx *Index) []string {
	t.Helper()
	rows, err := idx.db.Query(`SELECT DISTINCT a.target, a.folder, a.rank, a.target_path FROM link_alts a
		JOIN links l ON l.target_key = a.target_key AND l.target = a.target
		JOIN notes n ON n.id = l.src_id
		WHERE substr(n.path, 1, instr(n.path, '/')) = a.folder AND l.target_path IS NOT NULL
		AND (a.folder = '' OR substr(l.target_path, 1, length(a.folder)) <> a.folder) ORDER BY 1, 2, 3`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var target, folder, path string
		var rank int
		if err := rows.Scan(&target, &folder, &rank, &path); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s|%s|%d|%s", target, folder, rank, path))
	}
	return out
}

// What each reader sees of the links is what they reach without the notes it
// does not know of (BUG-183), after any run of writes, title changes and
// deletions, in a vault where most names are ambiguous; and the writes keep
// link_alts as a boot would fill it.
func TestViews_AsIfTheNotesWereNotThere(t *testing.T) {
	idx := openTest(t)
	r := rand.New(rand.NewSource(183))
	projects := []string{"a", "b", "c", "sub", "z"}
	pick := func(list ...string) string { return list[r.Intn(len(list))] }
	path := func() string {
		if r.Intn(12) == 0 {
			return pick("x", "y") + ".md"
		}
		return pick(projects...) + "/" + pick("", "", "sub/", "sub/sub/") + pick("x", "y") + pick(".md", ".md", ".html")
	}
	target := func() string {
		return pick("x", "y", "X#Part", "One", "two", "sub/x", "sub/y", "sub/sub/x", "a/x", "b/sub/y.md", "c/y", "z/x", "nowhere")
	}
	write := func() {
		p := path()
		fm := "title: " + pick("One", "Two", "x", "Other "+p)
		if r.Intn(2) == 0 {
			fm += fmt.Sprintf("\nrelated: [\"[[%s]]\"]", target())
		}
		body := fmt.Sprintf("---\n%s\n---\n\n[[%s]] [[%s]]\n", fm, target(), target())
		if strings.HasSuffix(p, ".html") {
			body = fmt.Sprintf("<!--\n---\n%s\n---\n-->\n<p>x</p>", fm)
		}
		upsert(t, idx, p, "t", body)
	}
	all := func() []string {
		stamps, err := idx.Stamps()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for p := range stamps {
			out = append(out, p)
		}
		sort.Strings(out)
		return out
	}
	moved := 0
	for step := 0; step < 240; step++ {
		if paths := all(); len(paths) > 25 || len(paths) > 8 && r.Intn(3) == 0 {
			if err := idx.Delete(paths[r.Intn(len(paths))]); err != nil {
				t.Fatal(err)
			}
		} else {
			write()
		}
		if step%4 != 0 {
			continue
		}
		paths := all()
		checkView(t, idx, paths, nil)
		reads, knows := map[string]bool{}, map[string]bool{}
		for _, p := range append(projects, "") {
			reads[p] = r.Intn(2) == 0
			knows[p] = reads[p] || r.Intn(4) == 0
		}
		v := &View{Reads: func(p string) bool { return reads[topLevel(p)] }, Knows: func(p string) bool { return knows[topLevel(p)] }}
		checkView(t, idx, paths, v)
		links, err := idx.movedLinks(v.knows(), nil)
		if err != nil {
			t.Fatal(err)
		}
		moved += len(links)
		if step%40 == 0 {
			was := altsInUse(t, idx)
			if err := idx.ResolveAll(); err != nil {
				t.Fatal(err)
			}
			// The boot may move a link out of its project (plainEdges), and
			// that one gains rows; the others keep theirs.
			boot := altsInUse(t, idx)
			for _, row := range was {
				if !slices.Contains(boot, row) {
					t.Fatalf("step %d: the boot drops %s", step, row)
				}
			}
			// An index from before the table, once started.
			if _, err := idx.db.Exec(`DELETE FROM link_alts`); err != nil {
				t.Fatal(err)
			}
			if err := idx.ResolveAll(); err != nil {
				t.Fatal(err)
			}
			if got := altsInUse(t, idx); !slices.Equal(got, boot) {
				t.Fatalf("step %d: filled from nothing: %v, want %v", step, got, boot)
			}
		}
	}
	if moved < 100 {
		t.Errorf("only %d links moved for a reader: the vault is not ambiguous enough", moved)
	}
}

// A link by the title a note no longer has leaves it at once, not at the
// next boot, and one it was another answer of forgets it.
func TestUpsert_TitleChangeFreesItsLinks(t *testing.T) {
	idx := openTest(t)
	upsert(t, idx, "a/one.md", "one", "---\ntitle: Report\n---\n")
	upsert(t, idx, "b/two.md", "two", "---\ntitle: Report\n---\n")
	upsert(t, idx, "p/links.md", "links", "[[Report]]")
	upsert(t, idx, "a/one.md", "one", "---\ntitle: Draft\n---\n")
	wantTargets(t, idx, "p/links.md", map[string]string{"Report": "b/two.md"})
	upsert(t, idx, "a/one.md", "one", "---\ntitle: Report\n---\n")
	upsert(t, idx, "b/two.md", "two", "---\ntitle: Draft\n---\n")
	wantTargets(t, idx, "p/links.md", map[string]string{"Report": "a/one.md"})
	notA := &View{Knows: func(p string) bool { return !strings.HasPrefix(p, "a/") }}
	if bl, err := idx.Backlinks("b/two.md", notA); err != nil || len(bl) != 0 {
		t.Errorf("backlinks of the note that lost the title: %v, %v", bl, err)
	}
}
