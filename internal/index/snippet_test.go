package index

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// words writes n filler words with the given words at their places.
func words(n int, at map[int]string) string {
	ws := make([]string, n)
	for k := range ws {
		ws[k] = fmt.Sprintf("w%d", k)
		if w, ok := at[k]; ok {
			ws[k] = w
		}
	}
	return strings.Join(ws, " ")
}

func TestCutSnippet(t *testing.T) {
	word := func(words ...string) phrase { return phrase{words: words, prefix: true} }
	for _, c := range []struct {
		name    string
		body    string
		phrases []phrase
		want    string
	}{
		{"centered on the match", words(100, map[int]string{50: "cache"}), []phrase{word("cache")},
			"…w39 w40 w41 w42 w43 w44 w45 w46 w47 w48 w49 <mark>cache</mark> w51 w52 w53 w54 w55 w56 w57 w58 w59 w60 w61 w62…"},
		{"two words beat repeats of one", words(100, map[int]string{10: "alpha", 12: "alpha", 14: "alpha", 70: "alpha", 72: "beta"}),
			[]phrase{word("alpha"), word("beta")},
			"…w60 w61 w62 w63 w64 w65 w66 w67 w68 w69 <mark>alpha</mark> w71 <mark>beta</mark> w73 w74 w75 w76 w77 w78 w79 w80 w81 w82 w83…"},
		{"from the start of its sentence", words(100, map[int]string{49: "end.\n", 60: "cache"}), []phrase{word("cache")},
			"…w50 w51 w52 w53 w54 w55 w56 w57 w58 w59 <mark>cache</mark> w61 w62 w63 w64 w65 w66 w67 w68 w69 w70 w71 w72 w73…"},
		{"a prefix, a phrase and a diacritic", "Avvio — la stampa di INC-204 a portée: fine.",
			[]phrase{word("stam"), word("inc", "2"), word("portee")},
			"Avvio — la <mark>stampa</mark> di <mark>INC-204</mark> a <mark>portée</mark>: fine."},
		{"an inflection, a whole word", "the job retries twice, retriesx never", []phrase{word("retry"), {words: []string{"retries"}}},
			"the job <mark>retries</mark> twice, retriesx never"},
		{"overlapping matches in one mark", "a b c d", []phrase{word("a", "b"), word("b", "c")}, "<mark>a b c</mark> d"},
		{"at the end", words(40, map[int]string{39: "cache"}), []phrase{word("cache")},
			"…w16 w17 w18 w19 w20 w21 w22 w23 w24 w25 w26 w27 w28 w29 w30 w31 w32 w33 w34 w35 w36 w37 w38 <mark>cache</mark>"},
		{"no match shows the start", words(40, nil), []phrase{word("cache")},
			"w0 w1 w2 w3 w4 w5 w6 w7 w8 w9 w10 w11 w12 w13 w14 w15 w16 w17 w18 w19 w20 w21 w22 w23…"},
		{"no word at all", "— —", []phrase{word("cache")}, "— —"},
	} {
		if got := cutSnippet(c.body, c.phrases); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// snippetRounds is how many corpora TestSnippets_AsFTS5 compares.
var snippetRounds = flag.Int("snippet-rounds", 1, "the corpora of TestSnippets_AsFTS5")

// The snippet of every hit of a search is the one FTS5 gives, on texts and
// queries drawn from what the two could read differently, most of them in
// notes under 8 KB.
func TestSnippets_AsFTS5(t *testing.T) {
	compared, small, marked, bodyless := 0, 0, 0, 0
	for round := range *snippetRounds {
		r := rand.New(rand.NewSource(int64(round)))
		idx := openTest(t)
		var vocab []string
		size := map[string]int{}
		for k := range 80 {
			body, words := snippetText(r)
			vocab = append(vocab, words...)
			doc := NoteDoc{Path: fmt.Sprintf("p/n-%d.md", k), Title: words[r.Intn(len(words))], Body: body, Size: int64(len(body))}
			if err := idx.UpsertUnresolved(doc); err != nil {
				t.Fatal(err)
			}
			size[doc.Path] = len(body)
		}
		for range 150 {
			q, opts := snippetQuery(r, vocab), SearchOptions{Limit: 40}
			if r.Intn(5) == 0 {
				opts.Variants = []string{snippetQuery(r, vocab)}
			}
			hits, err := idx.rankedHits(q, opts)
			if err != nil {
				t.Fatalf("%q: %v", q, err)
			}
			got, err := idx.withSnippets(hits)
			if err != nil {
				t.Fatalf("%q: %v", q, err)
			}
			want := fts5Snippets(t, idx, hits)
			for k, g := range got {
				w := want[hits[k].id]
				compared++
				if size[g.Path] < 8<<10 {
					small++
				}
				if strings.Contains(w, "<mark>") {
					marked++
				} else {
					bodyless++
				}
				if g.Snippet != w {
					t.Errorf("round %d, %q %q in %s: %s\n  Go %q\nFTS5 %q", round, q, opts.Variants, g.Path, snippetDiff(g.Snippet, w), g.Snippet, w)
				}
			}
		}
		if t.Failed() {
			break
		}
	}
	t.Logf("%d snippets compared, %d in notes under 8 KB; %d with a match marked, %d without", compared, small, marked, bodyless)
	if marked == 0 || bodyless == 0 {
		t.Error("the corpus has no snippet of one of the two kinds")
	}
}

// The window can start inside a match, at the sentence its last word opens:
// that word is not marked, though another word of the query is there too. The
// corpora of TestSnippets_AsFTS5 seldom draw it.
func TestSnippets_FromInsideAMatch(t *testing.T) {
	idx := openTest(t)
	body := words(40, nil) + " alpha. beta " + words(22, nil) + " alpha-beta " + words(20, nil)
	if err := idx.UpsertUnresolved(NoteDoc{Path: "p/n.md", Title: "n", Body: body}); err != nil {
		t.Fatal(err)
	}
	hits, err := idx.rankedHits("alpha-beta beta", SearchOptions{})
	if err != nil || len(hits) != 1 {
		t.Fatalf("%d hits (%v)", len(hits), err)
	}
	got, err := idx.withSnippets(hits)
	if err != nil {
		t.Fatal(err)
	}
	if want := fts5Snippets(t, idx, hits)[hits[0].id]; got[0].Snippet != want || !strings.HasPrefix(want, "…beta w0 ") {
		t.Errorf("  Go %q\nFTS5 %q", got[0].Snippet, want)
	}
}

// fts5Snippets is the snippet FTS5 cuts of each hit, by the note's id.
func fts5Snippets(t *testing.T, idx *Index, hits []rankedHit) map[int64]string {
	t.Helper()
	byMatch := map[string][]int64{}
	for _, h := range hits {
		byMatch[h.match] = append(byMatch[h.match], h.id)
	}
	out := map[int64]string{}
	for match, ids := range byMatch {
		list, _ := json.Marshal(ids)
		// The unary + keeps SQLite from handing the list to FTS5, which would
		// run the whole match once per row.
		rows, err := idx.db.Query(`SELECT rowid, snippet(notes_fts, 2, '<mark>', '</mark>', '…', ?) FROM notes_fts
			WHERE notes_fts MATCH ? AND +rowid IN (SELECT value FROM json_each(?))`, snippetTokens, match, string(list))
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int64
			var snippet string
			if err := rows.Scan(&id, &snippet); err != nil {
				t.Fatal(err)
			}
			out[id] = snippet
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if len(out) != len(hits) {
		t.Fatalf("FTS5 cut %d snippets of %d", len(out), len(hits))
	}
	return out
}

// snippetDiff names what sets the snippet got apart from FTS5's.
func snippetDiff(got, want string) string {
	bare := strings.NewReplacer("<mark>", "", "</mark>", "")
	switch {
	case utf8.ValidString(want) && !utf8.ValidString(got):
		return "broken UTF-8"
	case strings.Count(got, "<mark>") != strings.Count(got, "</mark>"):
		return "broken marks"
	case strings.Contains(want, "<mark>") && !strings.Contains(got, "<mark>"):
		return "no match in it"
	case bare.Replace(got) == bare.Replace(want):
		return "other marks in the same window"
	default:
		return "another window"
	}
}

// snippetWords are words the tokenizer has a rule of its own for, or Go's
// Unicode tables another idea of: accents, whole and combining, case that
// folds to a word of another length, scripts without spaces, marks that
// split a word and marks that do not, emoji, characters newer than SQLite's
// tables, identifiers.
var snippetWords = strings.Fields("perché perche\u0301 PERCHÉ città citta\u0300 è e E\u0300 è\u0332 più l'acqua un'altra naïve Straße STRASSE ẞ " +
	"İstanbul ıstanbul Ǆ ǆ ﬁne file ſhip Å Ångström œuvre Ωmega ωmega ὀδός ΟΔΟΣ όδός Ёлка елка ёлка й и\u0306 " +
	"全文検索 全文 検索。 が か\u3099 カ ガ ｶﾞ 한국어 한국 하 한 ไทย ภาษาไทย हिन्दी हिन العربية العَرَبِيَّة עִבְרִית " +
	"🙂 🤔 🫠 👩\u200d💻 🇮🇹 ❤\ufe0f ① ½ x² Ⅷ ⅷ 𝒳 𐐀 𐐨 \ue000 \U0001e900 " +
	"INC-204 INC-21 inc_2 v2.195.2 2026-12-24 a.b.c foo() foo::bar <mark> </mark> &amp; `code` **bold** x86_64 C++ c# don't " +
	"retry retries retried retrying name names naming stream streams cache caches caching a a a di di con per la")

var snippetGaps = []string{" ", " ", " ", " ", " ", " ", " ", ", ", ". ", ".\n", ": ", ":\n\n", ".", ":", "  ", "\t", "\r\n", " — ", " | ", "\n- ", "\n## ",
	"\u00a0", "\u3000", "\u200b", "…", " \u0301 ", ".\u00a0", ". \"", "? ", "\n| --- | --- |\n| ", "\n---\n"}

// snippetText is a text of up to a few hundred words, short ones often: a
// sentence, a page, a table, one long line, some with bytes that are not
// UTF-8; and its words.
func snippetText(r *rand.Rand) (string, []string) {
	// Few distinct words, so that they come back, and near each other.
	some := make([]string, 4+r.Intn(20))
	for k := range some {
		some[k] = snippetWords[r.Intn(len(snippetWords))]
		if r.Intn(6) == 0 {
			some[k] += snippetWords[r.Intn(len(snippetWords))]
		}
	}
	var b strings.Builder
	if r.Intn(4) == 0 {
		b.WriteString("---\ntags: [cache]\nname: " + some[0] + "\n---\n")
	}
	gaps := snippetGaps
	if r.Intn(3) == 0 {
		gaps = gaps[:1+r.Intn(len(gaps))]
	}
	if r.Intn(4) == 0 {
		b.WriteString(gaps[r.Intn(len(gaps))])
	}
	for range r.Intn([]int{3, 30, 60, 400}[r.Intn(4)]) {
		b.WriteString(some[r.Intn(len(some))])
		b.WriteString(gaps[r.Intn(len(gaps))])
		switch r.Intn(120) {
		case 0:
			b.WriteString(strings.Repeat("Ab3é", r.Intn(3000)))
		case 1:
			b.WriteString([]string{"\xff", "\xe9", "\xaa", "\xf0\x9f", "\xc3", "\xed\xa0\x80", "\ufffe"}[r.Intn(7)])
		}
	}
	return b.String(), some
}

// snippetQuery is up to five words of vocab, whole, cut short, in capitals
// or two in one, some written as an operator of FTS5, which a search quotes.
func snippetQuery(r *rand.Rand, vocab []string) string {
	word := func() string {
		w := vocab[r.Intn(len(vocab))]
		if runes := []rune(w); r.Intn(3) == 0 {
			w = string(runes[:1+r.Intn(len(runes))])
		}
		return w
	}
	var words []string
	for range 1 + r.Intn(5) {
		w := word()
		switch r.Intn(12) {
		case 0:
			w = strings.ToUpper(w)
		case 1, 2:
			w += "-" + word()
		case 3, 4:
			forms := []string{"NEAR(%s", "NEAR(%s %s, 5)", "body:%s", "-%s", "^%s", "NOT %s", "\"%s\"", "\"%s %s\"", "%s*", "%s OR",
				"(%s)", "«%s»", "%s,", "…%s.", "¿%s?", "%s/%s/%s"}
			w = forms[r.Intn(len(forms))]
			for strings.Contains(w, "%s") {
				w = strings.Replace(w, "%s", word(), 1)
			}
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

// A snippet takes time in proportion to the note, not to the
// square of its matches: a body of 200,000 tokens, each a match.
func TestCutSnippet_Linear(t *testing.T) {
	body := strings.Repeat("di ", 200_000)
	start := time.Now()
	got := cutSnippet(body, []phrase{{words: []string{"d"}, prefix: true}})
	if !strings.HasPrefix(got, "<mark>di</mark> <mark>di</mark>") {
		t.Errorf("snippet = %.60q", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cutSnippet took %v on 200,000 matches", d)
	}
}
