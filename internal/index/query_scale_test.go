package index

import (
	"fmt"
	"path/filepath"
	"testing"
)

// commonValueIndex: 20,000 notes in ten projects, every one status: open,
// and in p0 three databases of one row each, the only notes type: database.
func commonValueIndex(tb testing.TB) *Index {
	tb.Helper()
	idx, err := Open(filepath.Join(tb.TempDir(), "idx.db"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { idx.Close() })
	var notes []Extracted
	add := func(path, body string) {
		notes = append(notes, Extract(NoteDoc{Path: path, Title: filepath.Base(path), Body: body, ModTime: 1, Size: int64(len(body))}))
	}
	for i := 0; i < 20000; i++ {
		add(fmt.Sprintf("p%d/n%06d.md", i%10, i), fmt.Sprintf("---\ntitle: N%d\ntype: doc\nstatus: open\n---\n# N%d\n", i, i))
	}
	for _, db := range []string{"bugs", "tasks", "people"} {
		add("p0/docs/"+db+".md", "---\ntitle: "+db+"\ntype: database\n---\n# DB\n")
		add("p0/docs/"+db+"/row1.md", "---\ntitle: Row\nstatus: open\nrelated: [\"[[p0/docs/bugs]]\"]\n---\n# Row\n")
	}
	for k := 0; k < len(notes); k += 256 {
		if err := idx.UpsertMany(notes[k:min(k+256, len(notes))]); err != nil {
			tb.Fatal(err)
		}
	}
	if err := idx.ResolveAll(); err != nil {
		tb.Fatal(err)
	}
	return idx
}

// commonValueQueries are the queries of BenchmarkQueryByValue: a value
// nearly every note has, over a folder of one note, a project and the vault;
// a value three notes have, over a project (the databases of a project); the
// common value with a link to one note.
var commonValueQueries = []struct {
	name string
	opts QueryOptions
}{
	{"FolderCommon", QueryOptions{Folders: []string{"p0/docs/bugs"}, Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"open"}}}}},
	{"ProjectCommon", QueryOptions{Projects: []string{"p0"}, Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"open"}}}}},
	{"VaultCommon", QueryOptions{Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"open"}}}}},
	{"ProjectRare", QueryOptions{Projects: []string{"p0"}, Where: []FieldCond{{Field: "type", Op: OpEq, Values: []string{"database"}}}, Sort: "path"}},
	{"LinkAndCommon", QueryOptions{Projects: []string{"p0"}, Where: []FieldCond{{Field: "related", Op: OpContains, Values: []string{"p0/docs/bugs.md"}, Link: true}, {Field: "status", Op: OpEq, Values: []string{"open"}}}}},
}

// BenchmarkQueryByValue runs each of commonValueQueries on commonValueIndex;
// then, as the rollups of a table of 300 rows on an equality with a field
// of the row (owner = this.name), 300 queries of a project, each by
// another title.
func BenchmarkQueryByValue(b *testing.B) {
	idx := commonValueIndex(b)
	for _, q := range commonValueQueries {
		b.Run(q.name, func(b *testing.B) {
			for b.Loop() {
				if _, _, err := idx.Query(q.opts); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	b.Run("DistinctRare", func(b *testing.B) {
		for b.Loop() {
			for k := 0; k < 300; k++ {
				o := QueryOptions{Projects: []string{"p0"}, Where: []FieldCond{{Field: "title", Op: OpEq, Values: []string{fmt.Sprintf("N%d", k*10)}}}, Limit: 1}
				if _, total, err := idx.Query(o); err != nil || total != 1 {
					b.Fatalf("N%d: %d notes, %v", k*10, total, err)
				}
			}
		}
	})
}
