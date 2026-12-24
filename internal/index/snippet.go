package index

import "strings"

// phrase is a phrase of a MATCH expression: words in a row as they are in
// the index, the last one with prefix the start of a word.
type phrase struct {
	words  []string
	prefix bool
}

// phrasesOf returns the phrases of the parts' expressions, in the order
// FTS5 numbers them.
func phrasesOf(parts []queryPart) []phrase {
	var out []phrase
	add := func(text string, prefix bool) {
		var words []string
		for start, end := nextToken(text, 0); start < len(text); start, end = nextToken(text, end) {
			words = append(words, foldToken(text[start:end]))
		}
		if len(words) > 0 {
			out = append(out, phrase{words, prefix})
		}
	}
	for _, p := range parts {
		add(p.word, true)
		for _, f := range p.forms {
			add(f, false)
		}
	}
	return out
}

// at reports whether the phrase is in text from the token text[start:end] on.
func (ph phrase) at(text string, start, end int) bool {
	last := len(ph.words) - 1
	for k, w := range ph.words {
		if k > 0 {
			start, end = nextToken(text, end)
		}
		if !tokenIs(text[start:end], w, ph.prefix && k == last) {
			return false
		}
	}
	return true
}

// phraseMatch is a phrase found in a text: at which token, and the token
// its sentence starts at.
type phraseMatch struct{ pos, phrase, sentence int32 }

// offsetStep is how many tokens apart cutSnippet keeps where they start.
const offsetStep = 64

// cutSnippet is FTS5's snippet() of body for the phrases of its match, byte
// for byte (but around a NUL, where FTS5 loses text): snippetTokens tokens
// with the matches between <mark> and </mark>, an ellipsis where the body
// goes on, and the start of a body no phrase is in. FTS5 scores a window for
// each match by reading every match again, in a time that grows with their
// square: on a report of 2.4 MB where a short word of the query matches all
// through it, one snippet took 35 s in native SQLite. Here the matches are
// found in one pass and the windows slide over them.
func cutSnippet(body string, phrases []phrase) string {
	// The ASCII characters a match can start with: a token that starts with
	// another one is not compared at all. One that starts beyond ASCII may
	// fold to any of them.
	var starts [256]bool
	for c := range starts {
		starts[c] = byteClass[c] == byteWide
	}
	for _, ph := range phrases {
		if c := ph.words[0][0]; byteClass[c] == byteToken {
			starts[c] = true
			if 'a' <= c && c <= 'z' {
				starts[c-'a'+'A'] = true
			}
		}
	}
	var ms []phraseMatch
	offsets := make([]int, 0, len(body)/(offsetStep*4)+1) // the starts of tokens 0, offsetStep, …
	var n, sentence int32
	prev := 0
	for start, end := nextToken(body, 0); start < len(body); start, end = nextToken(body, end) {
		if n%offsetStep == 0 {
			offsets = append(offsets, start)
		}
		if start-prev > 1 && startsSentence(body[prev:start]) {
			sentence = n
		}
		if starts[body[start]] {
			for k, ph := range phrases {
				if ph.at(body, start, end) {
					ms = append(ms, phraseMatch{n, int32(k), sentence})
				}
			}
		}
		prev = end
		n++
	}
	first := bestWindow(ms, phrases, n)
	return markWindow(body, offsets, first, n, ms, phrases)
}

// startsSentence reports whether a token after gap, what is between it and
// the one before, starts a sentence for FTS5: a full stop or a colon, then
// white space.
func startsSentence(gap string) bool {
	text := strings.TrimRight(gap, " \t\n\r")
	return len(text) < len(gap) && text != "" && (text[len(text)-1] == '.' || text[len(text)-1] == ':')
}

// bestWindow is the token FTS5 starts the snippet of a text of n tokens at.
// A phrase in the window is worth 1000, each time it comes back 1; the
// windows it tries are, for each match, the one that starts there, then
// centered on its matches, and the one that starts with its sentence, worth
// 100 more, or 120 at the start of the text.
func bestWindow(ms []phraseMatch, phrases []phrase, n int32) int32 {
	var best, bestScore int32
	tried := int32(-1) // the last sentence start
	atMatch, atSentence := newWindow(ms, phrases), newWindow(ms, phrases)
	for k, m := range ms {
		if k > 0 && m.pos == ms[k-1].pos {
			continue
		}
		if score := atMatch.slide(m.pos); score > bestScore {
			last := ms[atMatch.to-1]
			size := last.pos + int32(len(phrases[last.phrase].words)) - m.pos
			bestScore = score
			best = max(min(m.pos-(snippetTokens-size)/2, n-snippetTokens), 0)
		}
		if s := m.sentence; n > snippetTokens && s < m.pos && s != tried {
			tried = s
			score := atSentence.slide(s) + 100
			if s == 0 {
				score += 20
			}
			if score > bestScore {
				best, bestScore = s, score
			}
		}
	}
	return best
}

// window counts the matches in snippetTokens tokens, sliding forward.
type window struct {
	ms       []phraseMatch
	from, to int     // ms[from:to] are in the window
	count    []int32 // of each phrase
	score    int32
}

func newWindow(ms []phraseMatch, phrases []phrase) *window {
	return &window{ms: ms, count: make([]int32, len(phrases))}
}

// slide moves the window to start at the token pos and returns its score.
func (w *window) slide(pos int32) int32 {
	for ; w.to < len(w.ms) && w.ms[w.to].pos < pos+snippetTokens; w.to++ {
		w.add(w.ms[w.to].phrase, 1)
	}
	for ; w.from < w.to && w.ms[w.from].pos < pos; w.from++ {
		w.add(w.ms[w.from].phrase, -1)
	}
	return w.score
}

func (w *window) add(phrase, d int32) {
	if before := w.count[phrase]; min(before, before+d) == 0 {
		w.score += 1000 * d
	} else {
		w.score += d
	}
	w.count[phrase] += d
}

// markWindow writes the snippetTokens tokens of body from first on, of n,
// with the matches that start there marked.
func markWindow(body string, offsets []int, first, n int32, ms []phraseMatch, phrases []phrase) string {
	if n == 0 {
		return body
	}
	lastToken := func(m phraseMatch) int32 { return m.pos + int32(len(phrases[m.phrase].words)) - 1 }
	var b strings.Builder
	at := 0 // body is written up to here
	start, end := nextToken(body, offsets[first/offsetStep])
	for k := first / offsetStep * offsetStep; k < first; k++ {
		start, end = nextToken(body, end)
	}
	if first > 0 {
		b.WriteString("…")
		at = start
	}
	stop := min(first+snippetTokens, n)
	// A match that starts before the window is not marked in it, nor are those
	// that overlap it: FTS5 marks them as one.
	next, before := 0, int32(-1)
	for next < len(ms) && (ms[next].pos < first || ms[next].pos <= before) {
		before = max(before, lastToken(ms[next]))
		next++
	}
	marked := int32(-1) // the last token of the open mark
	for k := first; k < stop; k++ {
		if k > first {
			start, end = nextToken(body, end)
		}
		open := marked >= k
		for ; next < len(ms) && ms[next].pos == k; next++ {
			marked = max(marked, lastToken(ms[next]))
		}
		if !open && marked >= k {
			b.WriteString(body[at:start])
			b.WriteString("<mark>")
			at = start
		}
		if marked >= k && (marked == k || k == stop-1) {
			b.WriteString(body[at:end])
			b.WriteString("</mark>")
			at = end
		}
	}
	if stop == n {
		b.WriteString(body[at:])
	} else {
		b.WriteString(body[at:end])
		b.WriteString("…")
	}
	return b.String()
}
