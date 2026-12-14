package lint

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/vault"
)

// BenchmarkRun lints a project of 2,000 notes with every default rule: a
// frontmatter with tags, a type or a status, links between the notes, a
// database and its rows.
func BenchmarkRun(b *testing.B) {
	dir := b.TempDir()
	idx, err := index.Open(filepath.Join(b.TempDir(), "idx.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer idx.Close()
	v := vault.New(dir)
	save := func(path, content string) {
		if err := v.Save(path, []byte(content)); err != nil {
			b.Fatal(err)
		}
		note, err := v.Load(path)
		if err != nil {
			b.Fatal(err)
		}
		if err := idx.Upsert(index.NoteDoc{Path: note.Path, Title: note.Title, Body: string(note.Content), ModTime: note.ModTime.Unix(), Size: note.Size}); err != nil {
			b.Fatal(err)
		}
	}
	save("p/hot.md", "---\ntitle: Hot\ntags: [p, type:index]\n---\n# Hot\n\n- [[p/plans/n1]]\n")
	save("p/docs/bugs.md", "---\ntitle: Bugs\ntype: database\ntags: [p, type:index]\nsource: p/docs/bugs\nfields:\n  id: {type: text}\n  status: {type: select, options: [open, done]}\n---\n# Bugs\n")
	for i := 0; i < 2000; i++ {
		switch {
		case i%10 == 0:
			save(fmt.Sprintf("p/docs/bugs/BUG-%d.md", i), fmt.Sprintf("---\ntitle: BUG-%d\nid: BUG-%d\nstatus: open\ntags: [p, status:open]\n---\n# BUG-%d\n\nSee [[p/plans/n%d]].\n", i, i, i, i+1))
		default:
			save(fmt.Sprintf("p/plans/n%d.md", i), fmt.Sprintf("---\ntitle: Note %d\ntype: plan\nstatus: in-progress\ntags: [p, type:plan, status:in-progress, topic:x%d]\n---\n# Note %d\n\nLinks [[p/plans/n%d]], [[p/plans/n%d#Note %d]] and [[gone-%d]].\n\n## Part\n\nText.\n", i, i%7, i, (i*7)%2000, i+1, i+1, i%5))
		}
	}
	l := New(v, idx)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		if _, err := l.Run(ctx, "p", nil, ""); err != nil {
			b.Fatal(err)
		}
	}
}
