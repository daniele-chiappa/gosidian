package index

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gosidian/gosidian/internal/parser"
)

// A query on type finds the notes parser.HasType says are of that type:
// lint, the MCP tools and the index read a note's type with one rule
// (IMP-246).
func TestHasTypeIsTheQuery(t *testing.T) {
	idx := openTest(t)
	metas := []string{
		"type: calendar", "type: Calendar", "type: \"calendar\"", "type: [doc, calendar]", "type:\n  - calendar",
		"tags: [p, type:calendar]", "tags:\n  - \"#type:Calendar\"", "tags: p, type:calendar",
		"type: note\ntags: [type:calendar]", "type:\ntags: [type:calendar]", "type: calendars",
		"tags: [calendar, types:calendar, type:]", "title: a",
		"title: a: b\ntype: calendar", "title: a: b\ntags: [type:calendar]",
	}
	var want []string
	for i, meta := range metas {
		path := fmt.Sprintf("p/n%02d.md", i)
		upsert(t, idx, path, "n", "---\n"+meta+"\n---\n# n\n")
		if parser.HasType(meta, "calendar") {
			want = append(want, path)
		}
	}
	got, _ := queryPaths(t, idx, QueryOptions{Where: []FieldCond{cond("type", OpEq, "calendar")}, Sort: "path"})
	if !slices.Equal(got, want) {
		t.Errorf("the query finds %v, HasType says %v", got, want)
	}
	if len(want) != 10 {
		t.Errorf("HasType finds %d of the calendars", len(want))
	}

	// NotesOfType, which the bootstrap, the skills, the handoffs and the
	// insights list by (IMP-247), finds the same notes.
	upsert(t, idx, "q/n.md", "n", "---\ntype: calendar\n---\n# n\n")
	upsert(t, idx, "p2/n.md", "n", "---\ntype: calendar\n---\n# n\n")
	for _, c := range []struct {
		project string
		want    []string
	}{
		{"p", want},
		{"", append(append([]string{}, want...), "p2/n.md", "q/n.md")},
	} {
		rows, err := idx.NotesOfType("Calendar", c.project)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, r := range rows {
			paths = append(paths, r.Path)
		}
		slices.Sort(c.want)
		if !slices.Equal(paths, c.want) {
			t.Errorf("NotesOfType in %q finds %v, want %v", c.project, paths, c.want)
		}
	}
}
