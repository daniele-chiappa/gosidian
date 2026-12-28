package index

import (
	"fmt"
	"path/filepath"
	"testing"
)

// The bootstrap's count of broken links: the unresolved links of the notes
// under the project's folder, as LIKE matches it (without regard to ASCII
// case), less the links to a heading of the same note, the scaffold
// placeholders, and the targets that end with one of the suffixes, in any
// case. P/ counts for p: LIKE folds ASCII case.
func TestMaintenanceCounts_BrokenLinks(t *testing.T) {
	idx := openTest(t)
	for path, body := range map[string]string{
		"p/a.md": "# A\n\n[[p/b]] [[missing]] [[Missing Two]] ![[IMG.PNG]] ![[photo.jpeg]] [[doc.pdf#page=2]] [[#heading]]\n" +
			"[[{{PROJECT}}/x]] [[a_b%c]] [[notes.txt]] [[archive.ZIP]] [[table.xlsx]] [[jpg]] [[x.png.md]] [[città.PDF]]\n",
		"p/b.md":   "# B\n\n[[nowhere]]\n",
		"P/c.md":   "# C\n\n[[gone]]\n",
		"p2/d.md":  "# D\n\n[[gone2]]\n",
		"pax/e.md": "# E\n\n[[gone3]] [[gone4]]\n",
		"p_x/f.md": "# F\n\n[[gone5]]\n",
	} {
		if err := idx.Upsert(NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	suffixes := []string{".png", ".JPEG", ".pdf", ".txt", ".zip", ".xlsx"}
	for _, tc := range []struct {
		project  string
		suffixes []string
		want     int
	}{
		{"p", suffixes, 8},
		{"p", nil, 14},
		{"P", suffixes, 8},
		{"p2", suffixes, 1},
		{"p_x", suffixes, 1},
		{"pax", nil, 2},
		{"none", suffixes, 0},
	} {
		broken, _, err := idx.MaintenanceCounts(tc.project, 0, tc.suffixes, nil)
		if err != nil {
			t.Fatal(err)
		}
		if broken != tc.want {
			t.Errorf("%s (suffixes %v): %d broken links, want %d", tc.project, tc.suffixes, broken, tc.want)
		}
	}
}

// BenchmarkMaintenanceCounts counts for a project of a tenth of the vault
// (p0) and for one of half of it (all): 10,000 notes, each with three links that
// resolve, one that does not and an image.
func BenchmarkMaintenanceCounts(b *testing.B) {
	idx, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { idx.Close() })
	const n = 5000
	docs := make([]Extracted, 0, 2*n)
	for i := 0; i < n; i++ {
		link := func(k int) string { return fmt.Sprintf("[[p%d/n%06d]]", k%10, k) }
		body := fmt.Sprintf("# Note %d\n\nSee %s, %s and %s; [[missing-%d]] is not there. ![[img%d.png]]\n", i, link((i*7+1)%n), link((i*13+5)%n), link((i*31+11)%n), i%500, i)
		docs = append(docs, Extract(NoteDoc{Path: fmt.Sprintf("p%d/n%06d.md", i%10, i), Title: fmt.Sprint(i), Body: body, ModTime: 1, Size: int64(len(body))}))
		docs = append(docs, Extract(NoteDoc{Path: fmt.Sprintf("all/n%06d.md", i), Title: fmt.Sprint(i), Body: body, ModTime: 1, Size: int64(len(body))}))
	}
	if err := idx.UpsertMany(docs); err != nil {
		b.Fatal(err)
	}
	exts := []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".pdf", ".csv", ".json", ".ics", ".txt", ".zip", ".docx", ".xlsx", ".pptx"}
	for _, project := range []string{"p0", "all"} {
		b.Run(project, func(b *testing.B) {
			for b.Loop() {
				if _, _, err := idx.MaintenanceCounts(project, 0, exts, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A folder whose name holds a backslash, which git can bring though
// gosidian refuses it for a project, is read as itself, not as the folder
// without it.
func TestProjectQueries_BackslashInTheName(t *testing.T) {
	idx := openTest(t)
	for path, body := range map[string]string{
		`a\b/x.md`: "---\ntags: [type:plan]\n---\n# X\n\n[[nowhere]]\n",
		`ab/y.md`:  "---\ntags: [type:plan, other]\n---\n# Y\n\n[[gone]] [[gone2]]\n",
	} {
		if err := idx.Upsert(NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	const p = `a\b`
	paths := func(rows []NoteRow, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, r := range rows {
			out += r.Path + " "
		}
		return out
	}
	if got := paths(idx.NotesByPrefix(p)); got != `a\b/x.md ` {
		t.Errorf("NotesByPrefix: %q", got)
	}
	if got := paths(idx.NotesAtOrUnder(p)); got != `a\b/x.md ` {
		t.Errorf("NotesAtOrUnder: %q", got)
	}
	if got := paths(idx.NotesAtOrUnder(`ab/y.md`)); got != `ab/y.md ` {
		t.Errorf("NotesAtOrUnder of a note: %q", got)
	}
	if got := paths(idx.NotesByTagInProject("type:plan", p)); got != `a\b/x.md ` {
		t.Errorf("NotesByTagInProject: %q", got)
	}
	if st, err := idx.FolderStats(p, 0); err != nil || st.Notes != 1 {
		t.Errorf("FolderStats: %+v %v", st, err)
	}
	if tags, err := idx.TagsByProject(p); err != nil || len(tags) != 1 || tags[0].Tag != "type:plan" {
		t.Errorf("TagsByProject: %+v %v", tags, err)
	}
	if stale, err := idx.StaleNotes(p, 10, 10, false); err != nil || len(stale) != 1 || stale[0].Path != `a\b/x.md` {
		t.Errorf("StaleNotes: %+v %v", stale, err)
	}
	if broken, stale, err := idx.MaintenanceCounts(p, 10, nil, nil); err != nil || broken != 1 || stale != 1 {
		t.Errorf("MaintenanceCounts: %d broken, %d stale, %v", broken, stale, err)
	}
}

// The graph of a project, and so its hubs, holds the project's notes:
// an underscore in its name is no wildcard.
func TestGraphData_ProjectNameIsLiteral(t *testing.T) {
	idx := openTest(t)
	for path, body := range map[string]string{
		"p_/a.md": "# A\n\n[[p_/b]]\n",
		"p_/b.md": "# B\n",
		"pX/c.md": "# C\n\n[[pX/d]] [[pX/e]]\n",
		"pX/d.md": "# D\n",
		"pX/e.md": "# E\n",
	} {
		if err := idx.Upsert(NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	nodes, _, err := idx.GraphData("p_", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if n.Project != "p_" {
			t.Errorf("node %s in the graph of p_", n.Path)
		}
	}
	if len(nodes) != 2 {
		t.Errorf("%d nodes, want 2: %+v", len(nodes), nodes)
	}
}
