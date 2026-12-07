package parser

import (
	"reflect"
	"strings"
	"testing"
)

func TestFindFenced(t *testing.T) {
	body := "# N\n\n```calendar\ncalendar: 1\n```\n\n" +
		"````md\n```calendar\nshown: 1\n```\n````\n\n" +
		"~~~calendar\r\nb: 2\r\n~~~\r\n\n" +
		"   ```calendar\nc: 3\n````\n\n```calendars\nno: 1\n```\n"
	got := FindFenced([]byte(body), "calendar")
	var specs []string
	for _, b := range got {
		specs = append(specs, b.Spec)
		if !strings.HasPrefix(body[b.Start:b.End], "```") && !strings.HasPrefix(body[b.Start:b.End], "~~~") &&
			!strings.HasPrefix(body[b.Start:b.End], "   ```") {
			t.Errorf("block at %d-%d: %q", b.Start, b.End, body[b.Start:b.End])
		}
	}
	if want := []string{"calendar: 1\n", "b: 2\r\n", "c: 3\n"}; !reflect.DeepEqual(specs, want) {
		t.Errorf("specs %q, want %q", specs, want)
	}
	for _, lang := range []string{"diagram", "", "calendar "} {
		if got := FindFenced([]byte(body), lang); len(got) != 0 {
			t.Errorf("%q: %d blocks", lang, len(got))
		}
	}
	if got := FindFenced([]byte("```calendar\nopen: 1\n"), "calendar"); len(got) != 0 {
		t.Errorf("a fence not closed: %d blocks", len(got))
	}
}

// BenchmarkFindFencedNone looks for a kind of block in a note of 20 KB
// without any, as every write and read of a note does for each kind.
func BenchmarkFindFencedNone(b *testing.B) {
	body := []byte("---\ntitle: Plain\n---\n\n" + strings.Repeat("A line of text, with [[a link]] and `code`.\n", 480) +
		"```go\nfmt.Println(1)\n```\n")
	for b.Loop() {
		FindFenced(body, "calendar")
	}
}

// BenchmarkFindFencedWordInProse looks for ```view blocks in a note of 20 KB
// that has none but says "review": the word lets it past the first check,
// as "view" and "board" often do (overview, preview, dashboard).
func BenchmarkFindFencedWordInProse(b *testing.B) {
	body := []byte("---\ntitle: Plain\n---\n\n" + strings.Repeat("A line to review, with [[a link]] and `code`.\n", 480) +
		"```go\nfmt.Println(1)\n```\n")
	for b.Loop() {
		FindFenced(body, "view")
	}
}

// A backtick run whose info string holds a backtick opens no block, as in
// CommonMark and the renderer: ```js``` is inline code, and the rest of the
// note stayed code for the index, the sections and the blocks.
func TestFences_BacktickInTheInfoStringOpensNothing(t *testing.T) {
	body := "Write ```js``` inline.\n\n# Later\n\n#tag [[Note]]\n\n```view\nfrom: p\n```\n"
	links, tags, _ := Extract([]byte(body))
	if len(links) != 1 || links[0].Target != "Note" || len(tags) != 1 || tags[0] != "tag" {
		t.Errorf("links %v, tags %v", links, tags)
	}
	if hs := ExtractHeadings([]byte(body)); len(hs) != 1 || hs[0].Text != "Later" {
		t.Errorf("headings %v", hs)
	}
	if bs := FindFenced([]byte(body), "view"); len(bs) != 1 || bs[0].Spec != "from: p\n" {
		t.Errorf("blocks %v", bs)
	}
	// A tilde fence may hold backticks in its info string.
	if bs := FindFenced([]byte("~~~view `x`\nfrom: q\n~~~\n"), "view"); len(bs) != 1 {
		t.Errorf("tilde blocks %v", bs)
	}
	for line, want := range map[string]bool{"```go": true, "```js```": false, "~~~ a`b": true, "   ```": true, "    ```": false, "``": false} {
		if _, _, ok := FenceLine(line); ok != want {
			t.Errorf("FenceLine(%q) = %v, want %v", line, ok, want)
		}
	}
}
