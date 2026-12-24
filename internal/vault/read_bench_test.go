package vault

import (
	"os"
	"testing"

	"github.com/gosidian/gosidian/internal/index"
)

// benchNotes loads every note of GOSIDIAN_BENCH_VAULT (a synthetic vault
// without it) into memory, for the benchmarks of what a read or an index
// write does with a note's text once it is read.
func benchNotes(b *testing.B) (*Vault, []*Note) {
	b.Helper()
	root := os.Getenv("GOSIDIAN_BENCH_VAULT")
	if root == "" {
		root = syntheticVault(b, 300, 10)
	}
	v := New(root)
	paths, err := v.List()
	if err != nil {
		b.Fatal(err)
	}
	notes := make([]*Note, 0, len(paths))
	for _, p := range paths {
		n, err := loadNote(v.Root, p)
		if err != nil {
			b.Fatal(err)
		}
		notes = append(notes, n)
	}
	return v, notes
}

// BenchmarkExtract measures what the index takes from a note's text, the
// work of every save and of the boot scan for each changed note: links,
// tags, title, fields and the full-text columns. An op is the whole vault.
func BenchmarkExtract(b *testing.B) {
	_, notes := benchNotes(b)
	docs := make([]index.NoteDoc, len(notes))
	for k, n := range notes {
		docs[k] = toIndexNote(n)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, d := range docs {
			index.Extract(d)
		}
	}
}

// BenchmarkLoad measures Vault.Load of every note in turn: cold with the
// cache off (each load reads the file), warm with a cache that holds them
// all (each load is a stat).
func BenchmarkLoad(b *testing.B) {
	v, notes := benchNotes(b)
	for _, c := range []struct {
		name  string
		cache int
	}{{"cold", 0}, {"warm", len(notes) + 1}} {
		b.Run(c.name, func(b *testing.B) {
			v.SetCacheSize(c.cache)
			for _, n := range notes {
				if _, err := v.Load(n.Path); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, n := range notes {
					if _, err := v.Load(n.Path); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

// BenchmarkMediaRefForNote measures what every read of a note asks its
// frontmatter for a media or table payload, with both kinds off (the
// default) and on.
func BenchmarkMediaRefForNote(b *testing.B) {
	v, notes := benchNotes(b)
	for _, on := range []bool{false, true} {
		b.Run(map[bool]string{false: "off", true: "on"}[on], func(b *testing.B) {
			v.SetMediaNotes(on)
			v.SetTableNotes(on)
			b.ReportAllocs()
			for b.Loop() {
				for _, n := range notes {
					v.MediaRefForNote(n.Path, n.Content, nil)
				}
			}
		})
	}
}
