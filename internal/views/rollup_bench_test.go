package views

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gosidian/gosidian/internal/dbschema"
	"github.com/gosidian/gosidian/internal/index"
)

// benchIndex: 300 improvements, which 600 plans implement through a
// relation, two each; the context of their databases (impSchema,
// plansSchema).
func benchIndex(b *testing.B) (*index.Index, Context) {
	b.Helper()
	idx, err := index.Open(filepath.Join(b.TempDir(), "idx.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { idx.Close() })
	var docs []index.NoteDoc
	for i := 0; i < 300; i++ {
		body := fmt.Sprintf("---\ntitle: IMP-%d\nid: IMP-%d\nstatus: open\n---\n", i, i)
		docs = append(docs, index.NoteDoc{Path: fmt.Sprintf("p/docs/improvements/IMP-%d.md", i), Title: fmt.Sprintf("IMP-%d", i), Body: body, ModTime: 1, Size: int64(len(body))})
	}
	for i := 0; i < 600; i++ {
		body := fmt.Sprintf("---\ntitle: P%d\ntype: plan\nstatus: in-progress\nestimate: %d\ndue: 2026-10-%02d\nimplements_imp: [\"[[p/docs/improvements/IMP-%d]]\", \"[[p/docs/improvements/IMP-%d]]\"]\n---\n", i, i%8, 1+i%28, i%300, (i*7)%300)
		docs = append(docs, index.NoteDoc{Path: fmt.Sprintf("p/plans/p%d.md", i), Title: fmt.Sprintf("P%d", i), Body: body, ModTime: 1, Size: int64(len(body))})
	}
	for _, d := range docs {
		if err := idx.Upsert(d); err != nil {
			b.Fatal(err)
		}
	}
	if err := idx.ResolveAll(); err != nil {
		b.Fatal(err)
	}
	schemas := map[string]*dbschema.Schema{}
	for p, fm := range map[string]string{"p/docs/improvements.md": impSchema, "p/plans.md": plansSchema} {
		s, err := dbschema.Parse(p, fm)
		if err != nil {
			b.Fatal(err)
		}
		schemas[s.Source] = s
	}
	return idx, Context{Schema: func(f string) *dbschema.Schema { return schemas[f] }, Resolve: idx.Resolve}
}

// BenchmarkComputeRollups computes the five rollups of impSchema on the 300
// improvements of benchIndex: the table a view of the improvements reads.
func BenchmarkComputeRollups(b *testing.B) {
	idx, c := benchIndex(b)
	fs := RollupFields(c.Schema("p/docs/improvements"), "plans", "open_plans", "effort", "first_due", "everything")
	rows, _, err := idx.Query(index.QueryOptions{Folders: []string{"p/docs/improvements"}, Limit: 500, Fields: ThisFieldsOf(fs)})
	if err != nil {
		b.Fatal(err)
	}
	if len(rows) != 300 {
		b.Fatalf("%d rows", len(rows))
	}
	b.ResetTimer()
	for b.Loop() {
		hits := make([]index.QueryHit, len(rows))
		for i, h := range rows {
			hits[i] = index.QueryHit{Path: h.Path, Title: h.Title}
		}
		if err := ComputeRollups(hits, fs, c, idx.Query); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkData is the form the web UI reads of a table of 500 plans of
// benchIndex, each with the two links of its relation resolved.
func BenchmarkData(b *testing.B) {
	idx, c := benchIndex(b)
	r, err := compute("from: p/plans\nsort: path\nlimit: 500\ncolumns: [title, implements_imp]", c, idx.Query)
	if err != nil {
		b.Fatal(err)
	}
	if len(r.Hits) != 500 {
		b.Fatalf("%d rows", len(r.Hits))
	}
	b.ResetTimer()
	for b.Loop() {
		if d := r.Data(c); len(d.Rows[0].Links["implements_imp"]) != 2 {
			b.Fatalf("links of the first row: %+v", d.Rows[0].Links)
		}
	}
}

// BenchmarkRenderNote renders a note of about 40 KB with neither views nor
// values nor embeds, as the web UI does each note it opens: prose with
// inline code, links and a fenced code sample.
func BenchmarkRenderNote(b *testing.B) {
	var body []byte
	body = append(body, "---\ntitle: Long\n---\n# Long\n\n"...)
	for i := 0; len(body) < 40000; i++ {
		body = fmt.Appendf(body, "## Part %d\n\nSome text with `code %d`, a [[p/n%d]] link and more words to read.\n\n```go\nfmt.Println(%d)\n```\n\n", i, i, i, i)
	}
	c := Context{This: map[string][]string{"path": {"p/long.md"}}, Load: func(string) ([]byte, bool) { return nil, false }}
	q := func(index.QueryOptions) ([]index.QueryHit, int, error) { return nil, 0, nil }
	b.ReportAllocs()
	for b.Loop() {
		if out, hash := RenderNote(body, false, c, q); hash != "" || len(out) < len(body) {
			b.Fatalf("hash %q, %d bytes", hash, len(out))
		}
	}
}
