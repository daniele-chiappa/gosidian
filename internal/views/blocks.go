package views

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/parser"
)

// Block is one fenced block of a note (parser.FencedBlock).
type Block = parser.FencedBlock

// FindBlocks returns the blocks of body a read computes, in order: its
// ```view blocks and its ```board blocks, which show a board's cards
// (IMP-216). A block inside another fence (a code sample) is not one.
func FindBlocks(body []byte) []Block {
	var out []Block
	for _, b := range computedBlocks(body) {
		out = append(out, b.Block)
	}
	return out
}

// computed is a block a read computes, a ```view or a ```board.
type computed struct {
	Block
	board bool
}

// computedBlocks returns the blocks of body a read computes, in order.
func computedBlocks(body []byte) []computed {
	var out []computed
	for _, b := range parser.FindFenced(body, "view") {
		out = append(out, computed{Block: b})
	}
	for _, b := range parser.FindFenced(body, fleet.BoardLang) {
		out = append(out, computed{Block: b, board: true})
	}
	slices.SortFunc(out, func(a, b computed) int { return a.Start - b.Start })
	return out
}

// Result markers: what Expand inserts after a block for a reader that keeps
// the spec (an agent). They let Expand drop a result that was copied into
// the file by mistake, instead of showing it twice.
const (
	resultOpen  = "<!-- gosidian:view-result — computed when the note is read; do not edit or copy it into the note -->"
	resultClose = "<!-- /gosidian:view-result -->"
)

var persistedRe = regexp.MustCompile(`(?s)\n?` + regexp.QuoteMeta(resultOpen) + `.*?` + regexp.QuoteMeta(resultClose) + `\n?`)

// Expand returns body with every view and board block rendered by render
// (board true for a ```board block). With
// keepSpec the block stays and its result follows it between markers (the
// form for agents, who must see what produces a section); without, the
// block is replaced by its result inside <div class="gosidian-view"
// data-view="N">, N the block's position among the note's views (the form
// for the web UI, whose editors find their view by N). The second
// value hashes the results, so a caller can tell a changed view from an
// unchanged file.
func Expand(body []byte, keepSpec bool, render func(spec string, board bool) string) ([]byte, string) {
	// A result copied into the file has its opening marker: without one,
	// the pattern would only walk the whole body.
	if bytes.Contains(body, []byte(resultOpen)) {
		body = persistedRe.ReplaceAll(body, []byte("\n"))
	}
	blocks := computedBlocks(body)
	if len(blocks) == 0 {
		return body, ""
	}
	h := sha256.New()
	var out bytes.Buffer
	last := 0
	for i, b := range blocks {
		res := render(b.Spec, b.board)
		h.Write([]byte(res))
		if keepSpec {
			out.Write(body[last:b.End])
			out.WriteString(resultOpen + "\n\n" + res + "\n" + resultClose + "\n")
		} else {
			out.Write(body[last:b.Start])
			fmt.Fprintf(&out, "<div class=\"gosidian-view\" data-view=\"%d\">\n\n%s\n</div>\n", i, res)
		}
		last = b.End
	}
	out.Write(body[last:])
	return out.Bytes(), hex.EncodeToString(h.Sum(nil))[:16]
}

// ThisFields turns a note's parsed frontmatter (parser.ParseFrontmatterFields:
// strings and string lists) into the this.<field> values of its views, plus
// this.path (the vault path) and this.name (the file name without extension).
// The note's own path and name win over frontmatter fields of those names
// (BUG-140): a row's `path: /opt/app` made `this` link to /opt/app, and a
// row view `stack contains this` found nothing.
func ThisFields(notePath string, fm map[string]any) map[string][]string {
	out := map[string][]string{}
	for k, v := range fm {
		switch t := v.(type) {
		case string:
			out[k] = []string{t}
		case []string:
			out[k] = t
		}
	}
	base := notePath[strings.LastIndexByte(notePath, '/')+1:]
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	out["path"] = []string{notePath}
	out["name"] = []string{base}
	return out
}

// ThisOf is the this of the views of the note at rel, stored as content:
// the fields of its frontmatter, its path and its name (ThisFields).
func ThisOf(rel string, content []byte) map[string][]string {
	return ThisFields(rel, parser.ParseFrontmatterFields(parser.FrontmatterRawForPath(rel, content)))
}

// RenderNote expands the view blocks of a note (see Expand), running each
// with q in the context c. A view that fails to parse or run renders as a
// one-line warning instead of breaking the note.
func RenderNote(body []byte, keepSpec bool, c Context, q QueryFunc) ([]byte, string) {
	return renderNote(body, keepSpec, c, q, func(r *Result, err error) string {
		if err != nil {
			return warning(err)
		}
		return r.Markdown()
	})
}

// renderNote includes the embeds of body, writes each view with render (its
// result, or the error that stopped it) and computes the values; the hash
// joins the three.
func renderNote(body []byte, keepSpec bool, c Context, q QueryFunc, render func(*Result, error) string) ([]byte, string) {
	body, ehash := ExpandEmbeds(body, keepSpec, c)
	out, hash := Expand(body, keepSpec, func(spec string, board bool) string {
		return render(computeBlock(spec, board, c, q))
	})
	out, vhash := ExpandValues(out, keepSpec, c, q)
	return out, joinHashes(joinHashes(hash, vhash), ehash)
}

// joinHashes combines two hashes of a note's parts (its views, its values,
// its embeds): "" when it has neither.
func joinHashes(views, values string) string {
	switch {
	case values == "":
		return views
	case views == "":
		return values
	}
	sum := sha256.Sum256([]byte(views + values))
	return hex.EncodeToString(sum[:])[:16]
}

// RenderNoteWithin is RenderNote with the results of all the note's views
// held to about budget bytes, the form of the bootstrap (IMP-136); budget
// 0 means no limit. When they do not fit, each view gets a fair share, the
// small ones whole, and a view longer than its share keeps the rows that
// fit and says how to get them all. cut reports whether any view was cut.
func RenderNoteWithin(body []byte, keepSpec bool, c Context, q QueryFunc, budget int) (out []byte, hash string, cut bool) {
	if budget <= 0 {
		out, hash = RenderNote(body, keepSpec, c, q)
		return out, hash, false
	}
	body, ehash := ExpandEmbeds(body, keepSpec, c)
	type view struct {
		r    *Result
		text string
	}
	var vs []view
	Expand(body, keepSpec, func(spec string, board bool) string {
		r, err := computeBlock(spec, board, c, q)
		if err != nil {
			vs = append(vs, view{text: warning(err)})
		} else {
			vs = append(vs, view{r: r, text: r.Markdown()})
		}
		return ""
	})
	sizes := make([]int, len(vs))
	for i, v := range vs {
		sizes[i] = len(v.text)
	}
	shares := fairShares(sizes, budget)
	i := 0
	out, hash = Expand(body, keepSpec, func(string, bool) string {
		v, share := vs[i], shares[i]
		i++
		if v.r == nil || len(v.text) <= share {
			return v.text
		}
		cut = true
		return v.r.MarkdownWithin(share)
	})
	// Values are a number each: they stay out of the budget.
	out, vhash := ExpandValues(out, keepSpec, c, q)
	return out, joinHashes(joinHashes(hash, vhash), ehash), cut
}

// fairShares splits budget among views of the given sizes: when they all
// fit, each keeps its size; otherwise the smaller ones keep theirs and the
// rest is split evenly among the larger ones.
func fairShares(sizes []int, budget int) []int {
	out := slices.Clone(sizes)
	total := 0
	for _, s := range sizes {
		total += s
	}
	if total <= budget {
		return out
	}
	idx := make([]int, len(sizes))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return sizes[idx[a]] < sizes[idx[b]] })
	left := budget
	for k, i := range idx {
		share := left / (len(idx) - k)
		if sizes[i] <= share {
			left -= sizes[i]
			continue
		}
		for _, j := range idx[k:] {
			out[j] = share
		}
		break
	}
	return out
}

// RenderNoteData expands the view blocks of a note for the web UI, as
// RenderNote without the spec, and returns the views in the form the
// editors use, in the order of their data-view index.
func RenderNoteData(body []byte, c Context, q QueryFunc) ([]byte, []Data) {
	var data []Data
	out, _ := renderNote(body, false, c, q, func(r *Result, err error) string {
		if err != nil {
			data = append(data, Data{Error: err.Error()})
			return warning(err)
		}
		data = append(data, r.Data(c))
		return r.Markdown()
	})
	return out, data
}

func warning(err error) string {
	return "> ⚠️ view: " + strings.ReplaceAll(err.Error(), "\n", " ") + "\n"
}
