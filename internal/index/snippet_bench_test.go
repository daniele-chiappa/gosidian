package index

import (
	"fmt"
	"math"
	"math/rand"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// BenchmarkSearch_NoteSizes searches a word found in 60 notes, all of one
// size, alone and after a short word that is all through them: what the
// snippets of ten and of fifty hits cost by the size of the note.
func BenchmarkSearch_NoteSizes(b *testing.B) {
	for _, kb := range []int{1, 2, 4, 8, 16, 32, 64, 128, 250, 1000, 3000} {
		idx, err := Open(filepath.Join(b.TempDir(), "bench.db"))
		if err != nil {
			b.Fatal(err)
		}
		notes := 60
		if kb >= 1000 {
			notes = 12
		}
		writeSized(b, idx, notes, func(int, *rand.Rand) int { return kb << 10 })
		for _, q := range []string{"lantern", "di lantern"} {
			for _, limit := range []int{10, 50} {
				if limit > notes {
					continue
				}
				b.Run(fmt.Sprintf("%dKB/%s/%d", kb, strings.ReplaceAll(q, " ", "_"), limit), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if hits, err := idx.SearchWith(q, SearchOptions{Limit: limit}); err != nil || len(hits) != limit {
							b.Fatalf("%d hits (%v)", len(hits), err)
						}
					}
				})
			}
		}
		idx.Close()
	}
}

// BenchmarkSearch_Documents runs a hundred searches of one to four words,
// each with ten hits or more, over 3,000 notes from 1 KB to 3 MB, half of
// them under 4 KB; it reports their median and 95th percentile.
func BenchmarkSearch_Documents(b *testing.B) {
	benchmarkSearches(b, func(k int, r *rand.Rand) int {
		if k%500 == 0 {
			return 1<<20 + r.Intn(2<<20)
		}
		return int(min(max(4096*math.Exp(1.6*r.NormFloat64()), 1<<10), 3<<20))
	})
}

// BenchmarkSearch_ShortDocuments is the same over notes from 300 bytes to
// 8 KB, half of them under 2 KB.
func BenchmarkSearch_ShortDocuments(b *testing.B) {
	benchmarkSearches(b, func(_ int, r *rand.Rand) int {
		return int(min(max(2048*math.Exp(r.NormFloat64()), 300), 8<<10-1))
	})
}

func benchmarkSearches(b *testing.B, size func(k int, r *rand.Rand) int) {
	idx, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { idx.Close() })
	vocab := writeSized(b, idx, 3000, size)
	if err := idx.Compact(); err != nil {
		b.Fatal(err)
	}
	r := rand.New(rand.NewSource(23))
	var queries []string
	for len(queries) < 100 {
		words := make([]string, 1+r.Intn(4))
		for k := range words {
			words[k] = vocab[int(float64(len(vocab))*math.Pow(r.Float64(), 3))]
			if k > 0 && r.Intn(3) == 0 {
				words[k] = []string{"a", "di", "con", "per"}[r.Intn(4)]
			}
		}
		q := strings.Join(words, " ")
		hits, err := idx.SearchWith(q, SearchOptions{Limit: 50})
		if err != nil {
			b.Fatal(err)
		}
		if len(hits) >= 10 {
			queries = append(queries, q)
		}
	}
	for _, limit := range []int{10, 50} {
		b.Run(fmt.Sprintf("%d", limit), func(b *testing.B) {
			b.ReportAllocs()
			var times []time.Duration
			for b.Loop() {
				for _, q := range queries {
					start := time.Now()
					if _, err := idx.SearchWith(q, SearchOptions{Limit: limit}); err != nil {
						b.Fatal(err)
					}
					times = append(times, time.Since(start))
				}
			}
			slices.Sort(times)
			b.ReportMetric(float64(times[len(times)/2].Microseconds()), "p50-µs")
			b.ReportMetric(float64(times[len(times)*95/100].Microseconds()), "p95-µs")
		})
	}
}

// writeSized writes notes of size(k) bytes in the language of writeVocab,
// with sentences and lines, every one with the word lantern once to three
// times; it returns the vocabulary, most frequent first.
func writeSized(b *testing.B, idx *Index, notes int, size func(k int, r *rand.Rand) int) []string {
	b.Helper()
	vocab := vocabulary(rand.New(rand.NewSource(17)))
	short := []string{"a", "di", "con", "per", "il", "la", "che", "è", "più"}
	r := rand.New(rand.NewSource(19))
	when := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC).Unix()
	for k := range notes {
		n := size(k, r)
		var text strings.Builder
		fmt.Fprintf(&text, "# %s %d\n\n", vocab[r.Intn(len(vocab))], k)
		every := n / (1 + r.Intn(3))
		next := r.Intn(every)
		for text.Len() < n {
			switch {
			case text.Len() >= next:
				text.WriteString("lantern")
				next += every
			case r.Intn(4) == 0:
				text.WriteString(short[r.Intn(len(short))])
			default:
				text.WriteString(vocab[int(float64(len(vocab))*math.Pow(r.Float64(), 3))])
			}
			switch r.Intn(80) {
			case 0, 1, 2, 3, 4, 5:
				text.WriteString(". ")
			case 6:
				text.WriteString(".\n\n")
			case 7, 8, 9:
				text.WriteString(", ")
			default:
				text.WriteString(" ")
			}
		}
		body := text.String()
		if err := idx.UpsertUnresolved(NoteDoc{Path: fmt.Sprintf("p/doc-%d.md", k), Title: fmt.Sprintf("doc-%d", k),
			Body: body, ModTime: when, Size: int64(len(body))}); err != nil {
			b.Fatal(err)
		}
	}
	return vocab
}
