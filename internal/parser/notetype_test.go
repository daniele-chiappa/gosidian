package parser

import "testing"

// typeCases are frontmatters and whether each is of type calendar; the
// index's test reads the same with a query (IMP-246).
var typeCases = []struct {
	meta string
	want bool
}{
	{"type: calendar", true},
	{"type: Calendar", true},
	{"type: \"calendar\"", true},
	{"type: [doc, calendar]", true},
	{"type:\n  - calendar", true},
	{"tags: [p, type:calendar]", true},
	{"tags:\n  - \"#type:Calendar\"", true},
	{"tags: p, type:calendar", true},
	{"type: note\ntags: [type:calendar]", false},
	{"type:\ntags: [type:calendar]", false},
	{"type: calendars", false},
	{"tags: [calendar, types:calendar, type:]", false},
	{"title: a", false},
	{"", false},
	// Not valid YAML: the line reader reads it.
	{"title: a: b\ntype: calendar", true},
	{"title: a: b\ntags: [type:calendar]", true},
}

// A note is of a type by its frontmatter's type when it has the key,
// otherwise by a tag type:<type>, the case of the value aside (IMP-246).
func TestHasType(t *testing.T) {
	for _, c := range typeCases {
		if got := HasType(c.meta, "calendar"); got != c.want {
			t.Errorf("HasType(%q) = %v, want %v", c.meta, got, c.want)
		}
	}
}
