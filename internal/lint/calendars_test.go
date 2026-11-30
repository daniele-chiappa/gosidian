package lint

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// calendar-invalid lists what does not read; in a note with a calendar
// link, the events without an id too (IMP-240, F3).
func TestLint_CalendarInvalid(t *testing.T) {
	l, v, idx := newTestLinter(t)
	note := "# Shifts\n\n```calendar\ncalendar: 1\nevents:\n  - title: Morning\n    date: 2026-11-23\n  - title: Night\n    id: night\n    date: 2026-11-24\n```\n"
	seed(t, v, idx, "p/linked.md", note)
	seed(t, v, idx, "p/plain.md", note)
	seed(t, v, idx, "p/bad.md", "# Bad\n\n```calendar\ncalendar: 1\nevents:\n  - title: X\n```\n")
	run := func() map[string][]Issue {
		t.Helper()
		issues, err := l.Run(context.Background(), "p", []string{"calendar-invalid"}, "")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]Issue{}
		for _, is := range issues {
			got[is.File] = append(got[is.File], is)
		}
		return got
	}
	got := run()
	if len(got) != 1 || len(got["p/bad.md"]) != 1 || !strings.Contains(got["p/bad.md"][0].Message, "has a date") {
		t.Fatalf("without links: %+v", got)
	}
	l.WithCalendarLinks(func(path string) bool { return path == "p/linked.md" })
	got = run()
	linked := got["p/linked.md"]
	if len(linked) != 1 || linked[0].Line != 6 || !strings.Contains(linked[0].Message, `"Morning" has no id`) || len(got["p/plain.md"]) != 0 {
		t.Errorf("with a link: %+v", got)
	}
}

// A note is type: calendar as the index reads it (IMP-246): by its type
// when it has the key, otherwise by a tag type:calendar.
func TestLint_CalendarType(t *testing.T) {
	l, v, idx := newTestLinter(t)
	seed(t, v, idx, "p/tagged.md", "---\ntags: [p, type:calendar]\n---\n# Tagged\n")
	seed(t, v, idx, "p/upper.md", "---\ntype: Calendar\n---\n# Upper\n")
	seed(t, v, idx, "p/other.md", "---\ntype: note\ntags: [type:calendar]\n---\n# Other\n")
	issues, err := l.Run(context.Background(), "p", []string{"calendar-invalid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, is := range issues {
		files = append(files, is.File)
	}
	slices.Sort(files)
	if strings.Join(files, " ") != "p/tagged.md p/upper.md" {
		t.Errorf("a note type: calendar without its block: %v", files)
	}
}

// A source whose conditions do not read is listed on its line (F4).
func TestLint_CalendarSources(t *testing.T) {
	l, v, idx := newTestLinter(t)
	seed(t, v, idx, "p/dates.md", "# Dates\n\n```calendar\ncalendar: 1\nevents: []\nsources:\n  - {from: p/plans, date: due, where: [\"status ~ open\"]}\n  - {from: p/plans, date: due, where: [related contains this]}\n```\n")
	issues, err := l.Run(context.Background(), "p", []string{"calendar-invalid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Line != 7 || !strings.Contains(issues[0].Message, "the source of p/plans") || !strings.Contains(issues[0].Message, "field op value") {
		t.Errorf("issues: %+v", issues)
	}
}
