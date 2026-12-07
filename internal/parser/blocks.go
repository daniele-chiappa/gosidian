package parser

import (
	"bytes"
	"regexp"
	"strings"
)

// FencedBlock is one fenced block of a note (```view, ```pipeline,
// ```diagram): Start and End are the byte offsets of the whole fence (End
// just past its closing line), Spec its content.
type FencedBlock struct {
	Start, End int
	Spec       string
}

var blockFenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})\\s*([^`\\s]*)")

// FenceLine reads line as a fence line, by the rules FindFenced finds
// blocks with: run is its marker, three or more backticks or tildes after
// at most three spaces, and info the first word after it. ok is false for
// any other line, and for a backtick run whose info string holds a
// backtick, which CommonMark and the renderer read as inline code
// (```js```), not as a fence.
func FenceLine(line string) (run, info string, ok bool) {
	m := blockFenceRe.FindStringSubmatch(line)
	if m == nil || backtickInfo(m[1], strings.TrimLeft(line, " ")[len(m[1]):]) {
		return "", "", false
	}
	return m[1], m[2], true
}

// backtickInfo says a fence run of backticks is followed by an info string
// holding a backtick: no fence.
func backtickInfo(run, rest string) bool {
	return run[0] == '`' && strings.Contains(rest, "`")
}

// FindFenced returns the fenced blocks of body whose info string is lang,
// in order: one inside another fence (a code sample showing a block) is
// not a block. It lives here, not in views, so the index can find the
// ```diagram blocks (views imports index).
func FindFenced(body []byte, lang string) []FencedBlock {
	// A block's info string is lang: without lang in body there is none.
	if !bytes.Contains(body, []byte(lang)) {
		return nil
	}
	var out []FencedBlock
	var fence string // the open fence's marker, "" outside a fence
	var cur *FencedBlock
	off := 0
	for off < len(body) {
		end := len(body)
		if i := bytes.IndexByte(body[off:], '\n'); i >= 0 {
			end = off + i + 1
		}
		// A fence line starts with ` or ~ after at most three spaces:
		// the others, nearly all, are passed without a string or the
		// pattern.
		t := body[off:end]
		for k := 0; k < 3 && len(t) > 0 && t[0] == ' '; k++ {
			t = t[1:]
		}
		if len(t) == 0 || t[0] != '`' && t[0] != '~' {
			off = end
			continue
		}
		line := strings.TrimRight(string(body[off:end]), "\r\n")
		run, info, ok := FenceLine(line)
		switch {
		case fence == "" && ok:
			fence = run
			if info == lang {
				cur = &FencedBlock{Start: off}
			}
		case fence != "" && ok && info == "" && strings.HasPrefix(run, fence[:1]) && len(run) >= len(fence):
			if cur != nil {
				cur.End = end
				cur.Spec = string(body[cur.Start:off])
				cur.Spec = cur.Spec[strings.IndexByte(cur.Spec, '\n')+1:]
				out = append(out, *cur)
				cur = nil
			}
			fence = ""
		}
		off = end
	}
	return out
}
