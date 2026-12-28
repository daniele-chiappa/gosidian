package index

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// readsOnly is the view of a reader of the projects named, which knows of no
// other note.
func readsOnly(projects ...string) *View {
	in := func(p string) bool {
		for _, name := range projects {
			if strings.HasPrefix(p, name+"/") {
				return true
			}
		}
		return false
	}
	return &View{Reads: in, Knows: in}
}

// twinSearch searches as a reader of project p in two vaults that differ in
// the notes it does not read.
func twinSearch(t *testing.T, q string, limit int, readable, secret map[string]string) (without, with []SearchHit) {
	t.Helper()
	search := func(vaults ...map[string]string) []SearchHit {
		idx := openTest(t)
		for _, notes := range vaults {
			for p, body := range notes {
				upsert(t, idx, p, "", body)
			}
		}
		hits, err := idx.SearchWith(q, SearchOptions{Limit: limit, Projects: []string{"p"}, View: readsOnly("p")})
		if err != nil {
			t.Fatal(err)
		}
		return hits
	}
	return search(readable), search(readable, secret)
}

func filler(n int) string { return strings.Repeat(" wren", n) }

// What a limited reader finds, and in which order, is the same whatever the
// notes it does not read hold (BUG-184).
func TestSearchWith_UnreadNotesChangeNothing(t *testing.T) {
	weather := map[string]string{}
	for k := range 40 {
		weather[fmt.Sprintf("p/w%02d.md", k)] = "the weather" + filler(4)
	}
	with := func(notes map[string]string) map[string]string {
		for p, b := range weather {
			notes[p] = b
		}
		return notes
	}
	many := func(n int, body string) map[string]string {
		out := map[string]string{}
		for k := range n {
			out[fmt.Sprintf("s/n%03d.md", k)] = body
		}
		return out
	}
	for _, c := range []struct {
		name, q          string
		limit            int
		readable, secret map[string]string
	}{
		{"order of two words, by how common each is", "falcon osprey", 10,
			with(map[string]string{
				"p/a.md": "falcon falcon falcon falcon osprey" + filler(5),
				"p/b.md": "falcon osprey osprey osprey" + filler(6),
				"p/c.md": "osprey" + filler(9),
			}), many(30, "falcon")},
		{"order of one word, by the mean length", "falcon", 10,
			with(map[string]string{
				"p/a.md": "falcon" + filler(4),
				"p/b.md": "falcon falcon" + filler(14),
			}), many(30, "secret"+filler(400))},
		{"partial hits, by the notes a word is in", "falcon osprey", 10,
			with(map[string]string{
				"p/a.md": "falcon" + filler(5),
				"p/b.md": "falcon osprey" + filler(5),
			}), many(30, "falcon")},
		{"inflections, past the terms looked at", "retry", 10,
			with(map[string]string{"p/a.md": "retries" + filler(5)}),
			func() map[string]string {
				var b strings.Builder
				for k := range 300 {
					fmt.Fprintf(&b, "retr%c%c ", 'a'+k/26%8, 'a'+k%26)
				}
				return map[string]string{"s/n.md": b.String()}
			}()},
	} {
		t.Run(c.name, func(t *testing.T) {
			without, with := twinSearch(t, c.q, c.limit, c.readable, c.secret)
			if len(without) == 0 {
				t.Fatal("nothing found")
			}
			if !reflect.DeepEqual(paths(without), paths(with)) {
				t.Errorf("notes found: %v without the unread ones, %v with them", paths(without), paths(with))
			} else if !reflect.DeepEqual(without, with) {
				t.Errorf("hits differ:\n%+v\n%+v", without, with)
			}
		})
	}
}

// The words of the random vaults: inflections, words of several tokens and
// words that start others.
var twinWords = strings.Fields("cache caches caching retry retries retried deploy deployed deploys INC-2 INC-21 2026-05-03 2026-05 " +
	"note notes noting net network lantern falcon osprey perché perche the of a di")

// twinNote is a note of up to words random words, now and then a long one.
func twinNote(r *rand.Rand, words int) string {
	word := func() string { return twinWords[min(r.Intn(len(twinWords)), r.Intn(len(twinWords)))] }
	var b strings.Builder
	if r.Intn(2) == 0 {
		fmt.Fprintf(&b, "---\ntitle: %s %s\ntags: [%s]\n---\n\n", word(), word(), []string{"pinned", "status:archived", "cache"}[r.Intn(3)])
	}
	for range r.Intn(words) + 1 {
		b.WriteString(word() + " ")
	}
	if r.Intn(20) == 0 {
		b.WriteString(strings.Repeat("cache ", 3000))
	}
	return b.String()
}

// With random vaults, readers and queries: the hits of a reader are those of
// a vault that holds the notes it reads and no other, field by field.
func TestSearchWith_RandomTwins(t *testing.T) {
	fixed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = time.Now })
	r := rand.New(rand.NewSource(184))
	partial, moved := 0, 0
	for range 12 {
		whole, own := openTest(t), openTest(t)
		v := readsOnly([]string{"a", "b", "c"}[:1+r.Intn(3)]...)
		both := func(p string, write func(idx *Index) error) {
			for _, idx := range []*Index{whole, own} {
				if idx == whole || v.reads(p) {
					if err := write(idx); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		write := func() {
			p := fmt.Sprintf("%s/n%03d.md", []string{"a", "b", "c", "d", "e"}[r.Intn(5)], r.Intn(60))
			if r.Intn(4) == 0 {
				both(p, func(idx *Index) error { return idx.Delete(p) })
				return
			}
			doc := NoteDoc{Path: p, Body: twinNote(r, 12), ModTime: fixed.Add(-time.Duration(r.Intn(300)) * 24 * time.Hour).Unix()}
			both(p, func(idx *Index) error { return idx.Upsert(doc) })
		}
		for range 40 + r.Intn(160) {
			write()
		}
		for range 40 {
			write() // the sizes and the counts kept follow it
			var q []string
			for range 1 + r.Intn(3) {
				q = append(q, twinWords[r.Intn(len(twinWords))])
			}
			opts := SearchOptions{Limit: 1 + r.Intn(60), View: v, Exclude: []string{"d", "e"}}
			if !v.reads("b/") {
				opts.Projects = []string{"a"}
			} else if !v.reads("c/") {
				opts.Projects = []string{"a", "b"}
			}
			if r.Intn(4) == 0 {
				opts.Variants = []string{twinWords[r.Intn(len(twinWords))]}
			}
			query := strings.Join(q, " ")
			got, err := whole.SearchWith(query, opts)
			if err != nil {
				t.Fatal(err)
			}
			want, err := own.SearchWith(query, opts)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%q %+v:\n%+v\nwant\n%+v", query, opts, got, want)
			}
			for _, h := range got {
				if h.Missing != nil {
					partial++
					break
				}
			}
			opts.View = nil
			if as, err := whole.SearchWith(query, opts); err != nil {
				t.Fatal(err)
			} else if !reflect.DeepEqual(paths(as), paths(got)) {
				moved++
			}
		}
	}
	if partial < 20 || moved < 50 {
		t.Errorf("%d searches with partial hits, %d where the unread notes moved the hits: the vaults test too little", partial, moved)
	}
	t.Logf("%d searches with partial hits, %d of 480 where the unread notes moved the hits", partial, moved)
}

// For a reader of every note, the ranking worked out here is FTS5's.
func TestReaderText_AsFTS5(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	idx := openTest(t)
	for k := range 300 {
		upsert(t, idx, fmt.Sprintf("%s/n%03d.md", []string{"a", "b"}[k%2], k), "", twinNote(r, 60))
	}
	text, err := idx.readerText(&View{Reads: func(string) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"cache", "retry", "cache note", "INC-2 deploy", "2026-05", "perche di", "note note falcon", "a of the"} {
		for _, op := range []string{" AND ", " OR "} {
			parts := idx.queryParts(q, nil)
			match := joinParts(parts, op)
			want, err := idx.textCandidates(match, parts, "", nil, 1000, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := idx.textCandidates(match, parts, "", nil, 1000, text)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(want) || len(got) == 0 {
				t.Fatalf("%s: %d candidates, want %d", match, len(got), len(want))
			}
			score := map[string]float64{}
			for _, c := range want {
				score[c.hit.Path] = c.score
			}
			for _, c := range got {
				if w := score[c.hit.Path]; math.Abs(c.score-w) > 1e-9*w {
					t.Errorf("%s: %s scores %v, want %v", match, c.hit.Path, c.score, w)
				}
			}
		}
	}
}

// Searches of limited readers among writes: more of them than connections,
// since one that held a connection while it asked for another would stop
// them all. After the writes, the sizes kept are those counted anew.
func TestReaderText_AmongWrites(t *testing.T) {
	idx := openTest(t)
	r := rand.New(rand.NewSource(7))
	var bodies []string
	for k := range 80 {
		bodies = append(bodies, twinNote(r, 20))
		upsert(t, idx, fmt.Sprintf("%s/n%02d.md", []string{"a", "b", "c"}[k%3], k), "", bodies[k])
	}
	var wg sync.WaitGroup
	for g := range 2 * maxOpenConns {
		wg.Go(func() {
			v := readsOnly([]string{"a", "b", "c"}[g%3])
			for k := range 4 {
				if _, err := idx.SearchWith(twinWords[(g+k)%len(twinWords)]+" cache", SearchOptions{Limit: 10, View: v}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	for k := range 60 {
		p := fmt.Sprintf("%s/n%02d.md", []string{"a", "b", "c"}[k%3], k)
		if k%7 == 0 {
			if err := idx.Delete(p); err != nil {
				t.Error(err)
			}
			continue
		}
		upsert(t, idx, p, "", bodies[79-k])
	}
	wg.Wait()
	kept, err := idx.textSizes()
	if err != nil {
		t.Fatal(err)
	}
	idx.texts.Store(nil)
	counted, err := idx.textSizes()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kept, counted) {
		t.Errorf("sizes kept %v, counted %v", kept, counted)
	}
	if err := idx.UpsertMany([]Extracted{Extract(NoteDoc{Path: "z/n.md", Body: "cache"})}); err != nil {
		t.Fatal(err)
	}
	if sizes, err := idx.textSizes(); err != nil || sizes["z"] != (textSize{1, 1}) {
		t.Errorf("after a batch: %v, %v", sizes, err)
	}
}
