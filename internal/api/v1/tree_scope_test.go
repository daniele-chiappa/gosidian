package v1

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// treeFiles is the paths of the files in a /tree answer.
func treeFiles(t *testing.T, f *notesFixture, query string) []string {
	t.Helper()
	w := f.request(http.MethodGet, "/api/v1/tree"+query, "", map[string]string{"Authorization": "Bearer " + f.bearer})
	if w.Code != http.StatusOK {
		t.Fatalf("tree%s: %d %s", query, w.Code, w.Body.String())
	}
	var body struct {
		Root *apiTreeNode `json:"root"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(n *apiTreeNode)
	walk = func(n *apiTreeNode) {
		if !n.IsDir {
			out = append(out, n.Path)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(body.Root)
	sort.Strings(out)
	return out
}

// A project's tree holds that folder's notes, bases and canvases, by the
// exact name: not a folder that differs in case, nor one LIKE's wildcards
// would match, nor one the name is a prefix of. A note at the root asked
// by its path is its own tree.
func TestTree_ProjectScope(t *testing.T) {
	f := newNotesFixture(t)
	for _, rel := range []string{"alpha/a.md", "alpha/sub/b.md", "Alpha/c.md", "alphabet/d.md", "p_/x.md", "pX/y.md", "readme.md"} {
		f.seedNote(t, rel, "# "+rel+"\n")
	}
	for _, rel := range []string{"alpha/board.base", "alpha/sub/map.canvas", "Alpha/other.base"} {
		p := filepath.Join(f.vaultRoot, rel)
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for project, want := range map[string][]string{
		"alpha":     {"alpha/a.md", "alpha/board.base", "alpha/sub/b.md", "alpha/sub/map.canvas"},
		"Alpha":     {"Alpha/c.md", "Alpha/other.base"},
		"p_":        {"p_/x.md"},
		"readme.md": {"readme.md"},
		"nope":      nil,
	} {
		if got := treeFiles(t, f, "?project="+url.QueryEscape(project)); !slices.Equal(got, want) {
			t.Errorf("tree of %q: %v, want %v", project, got, want)
		}
	}
	all := treeFiles(t, f, "")
	if len(all) != 10 {
		t.Errorf("whole tree: %v", all)
	}
}

// A project name far longer than any folder's is a tree of nothing, as
// before, not an error of the index's LIKE (SQLite refuses a pattern over
// 50,000 bytes).
func TestTree_ProjectNameTooLong(t *testing.T) {
	f := newNotesFixture(t)
	f.seedNote(t, "alpha/a.md", "# a\n")
	long := strings.Repeat("x", 60000)
	w := f.request(http.MethodGet, "/api/v1/tree?project="+long, "", map[string]string{"Authorization": "Bearer " + f.bearer})
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "alpha") {
		t.Errorf("tree of a 60,000-byte name: %d %.200s", w.Code, w.Body.String())
	}
}
