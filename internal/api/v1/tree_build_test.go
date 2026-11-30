package v1

import (
	"encoding/json"
	"os"
	"testing"
)

// buildAPITree on the odd inputs: a file and a folder of the same name, a
// path given twice, empty segments, a note at the root, titles, notes in
// progress and the kinds, children sorted folders first.
func TestBuildAPITree_Shape(t *testing.T) {
	paths := []string{
		"p/plans/x.md", "p/a.md", "p/plans/x.md", "p/z", "p/z/inner.md", "q//odd.md",
		"root.md", "p/README.md", "p/docs/d.md", "p/b.base", "p/c.canvas", "r/skills/s.md", "",
	}
	titles := map[string]string{"p/a.md": "Title A", "p/plans/x.md": "X"}
	inProgress := map[string]bool{"p/plans/x.md": true, "p/z": true}
	got, err := json.Marshal(buildAPITree(paths, titles, inProgress))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/tree_build.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("tree:\n%s\nwant:\n%s", got, want)
	}
}
