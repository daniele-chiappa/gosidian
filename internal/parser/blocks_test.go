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
