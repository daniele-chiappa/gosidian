package calendar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
)

// testdata/written.json is what plancia-calendar's writeCalendar (0.3.0)
// makes of each valid example: the server writes a calendar the same way,
// so the editor's next save changes nothing it did not mean to.
func TestWriteAsPlanciaCalendar(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	defer clock.SetLocation(rome)()
	raw, err := os.ReadFile(filepath.Join("testdata", "written.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	from, to := Date{2026, time.November, 1}, Date{2028, time.December, 31}
	for name, w := range want {
		src, err := os.ReadFile(filepath.Join("..", "..", "docs", "calendars", "examples", "valid", name))
		if err != nil {
			t.Fatal(err)
		}
		c, problems := Parse(string(src))
		if len(problems) > 0 {
			t.Fatalf("%s: %v", name, problems)
		}
		got := Write(c)
		if got != w {
			t.Errorf("%s:\n got %q\nwant %q", name, got, w)
		}
		back, problems := Parse(got)
		if len(problems) > 0 {
			t.Errorf("%s written: %v", name, problems)
			continue
		}
		a, _ := c.Between(from, to, 0)
		b, _ := back.Between(from, to, 0)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: the times change once written", name)
		}
	}
}

func TestWriteTexts(t *testing.T) {
	c := &Calendar{Title: "yes", Events: []Event{{
		Title: "- a: b #c", Start: Date{2026, 1, 5}, End: Date{2026, 1, 5}, AllDay: true,
		Place: "Room, 2", Note: "[[x/y]]", Tags: []string{"a,b", "true", "plain"},
		Text:    "first line\n  second, indented\n\nlast\n",
		Repeat:  &Repeat{Every: 1, Unit: Week},
		Changes: []Change{{Date: Date{2026, 1, 12}, Title: "Moved: x", Text: "two\nlines"}},
	}}}
	got := Write(c)
	for _, want := range []string{
		`title: "yes"`, `  - title: "- a: b #c"`, `    place: Room, 2`, `    note: "[[x/y]]"`,
		`    tags: ["a,b", "true", plain]`,
		"    text: |\n      first line\n        second, indented\n\n      last\n",
		`{date: 2026-01-12, title: "Moved: x", text: "two\nlines"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	back, problems := Parse(got)
	if len(problems) > 0 {
		t.Fatalf("%v\n%s", problems, got)
	}
	e := back.Events[0]
	// The reader trims a text's ends.
	if back.Title != "yes" || e.Title != c.Events[0].Title || e.Place != "Room, 2" || e.Text != strings.TrimSpace(c.Events[0].Text) ||
		!reflect.DeepEqual(e.Tags, c.Events[0].Tags) || e.Changes[0].Text != "two\nlines" || e.Changes[0].Title != "Moved: x" {
		t.Errorf("read back otherwise: %+v", e)
	}
}

func TestWriteKeepsTrailingLines(t *testing.T) {
	for _, text := range []string{"a\nb", "a\nb\n", "a\n\n", " lead\nx", "a\n  \nb", "tab\x01\nx"} {
		c := &Calendar{Events: []Event{{Title: "T", Start: Date{2026, 1, 5}, End: Date{2026, 1, 5}, AllDay: true, Text: text}}}
		back, problems := Parse(Write(c))
		if len(problems) > 0 || back.Events[0].Text != strings.TrimSpace(text) && back.Events[0].Text != text {
			t.Errorf("%q: read back %q, %v", text, back.Events[0].Text, problems)
		}
	}
}

// The texts as the YAML writes them: plain where they read back the same,
// else quoted with the characters YAML would not keep escaped; a literal
// block for more lines, its chomping as the text ends.
func TestWriteScalarsAndBlocks(t *testing.T) {
	for _, c := range []struct{ in, plain, flow string }{
		{"plain", "plain", "plain"},
		{"a\u2028b", "\"a\\u2028b\"", "\"a\\u2028b\""},
		{"\ufeffa", "\"\\uFEFFa\"", "\"\\uFEFFa\""},
		{"a,b", "a,b", "\"a,b\""},
		{"x\x01y", "\"x\\u0001y\"", "\"x\\u0001y\""},
		{"tab\there", "\"tab\\there\"", "\"tab\\there\""},
		{"a\u0085b", "\"a\\u0085b\"", "\"a\\u0085b\""},
	} {
		if got, flow := yamlScalar(c.in, false), yamlScalar(c.in, true); got != c.plain || flow != c.flow {
			t.Errorf("%q: %q and in a flow %q", c.in, got, flow)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"a\tb\nc", "|-\n      a\tb\n      c"},
		{"a\n\n", "|+\n      a\n"},
		{"a\nb\n", "|\n      a\n      b"},
		{"a\nb", "|-\n      a\n      b"},
		{"a\u2028\nb", "\"a\\u2028\\nb\""},
		{"x\x01\ny", "\"x\\u0001\\ny\""},
	} {
		if got := blockValue(c.in, "    "); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}
