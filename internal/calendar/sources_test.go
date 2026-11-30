package calendar

import (
	"errors"
	"strings"
	"testing"
)

// sources are read as written, the conditions as texts, and come back
// the same from Write.
func TestParseSources(t *testing.T) {
	src := "calendar: 1\nevents: []\nsources:\n  - from: p/plans/\n    date: due\n    end: due_end\n    title: name\n    where: [\"status in [open, in-progress]\", due exists]\n  - {from: p/bugs, date: found}\n"
	c, problems := Parse(src)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	want := []Source{
		{From: "p/plans", Date: "due", End: "due_end", Title: "name", Where: []string{"status in [open, in-progress]", "due exists"}, Line: 4},
		{From: "p/bugs", Date: "found", Line: 9},
	}
	if len(c.Sources) != 2 {
		t.Fatalf("sources: %+v", c.Sources)
	}
	for i, s := range c.Sources {
		w := want[i]
		if s.From != w.From || s.Date != w.Date || s.End != w.End || s.Title != w.Title || strings.Join(s.Where, "|") != strings.Join(w.Where, "|") || s.Line != w.Line {
			t.Errorf("source %d: %+v, want %+v", i, s, w)
		}
	}
	bad, _ := Parse("calendar: 1\nsources: [{from: p/x, date: \"due date\"}]\n")
	if got := Write(bad); got != "calendar: 1\nevents: []\nsources:\n  - from: p/x\n    date: due date\n" {
		t.Errorf("a source with a problem, written: %q", got)
	}
	out := Write(c)
	if want := "calendar: 1\nevents: []\nsources:\n  - from: p/plans\n    date: due\n    end: due_end\n    title: name\n    where: [\"status in [open, in-progress]\", due exists]\n  - from: p/bugs\n    date: found\n"; out != want {
		t.Errorf("written:\n%s\nwant:\n%s", out, want)
	}
	again, problems := Parse(out)
	if len(problems) > 0 || len(again.Sources) != 2 || again.Sources[0].Where[0] != "status in [open, in-progress]" {
		t.Errorf("read again: %+v %v", again, problems)
	}
}

// What is wrong with a source is said on its line.
func TestParseSources_Problems(t *testing.T) {
	cases := map[string]string{
		"sources: [{date: due}]":                                 "a source has from",
		"sources: [{from: p/x}]":                                 "a source has date",
		"sources: [{from: p/x, date: \"\"}]":                     "a source has date",
		"sources: [{from: p/../x, date: due}]":                   "without ..",
		"sources: [{from: p/x, date: \"due date\"}]":             "the name of a field",
		"sources: [{from: p/x, date: due, sort: due}]":           `has no field "sort"`,
		"sources: [{from: p/x, date: due, where: [{field: a}]}]": "a condition of where is a text",
		"sources: {from: p/x}":                                   "sources is a list",
	}
	for yaml, want := range cases {
		c, problems := Parse("calendar: 1\n" + yaml + "\n")
		if len(problems) == 0 || !strings.Contains(problems[0].Msg, want) || problems[0].Line != 2 {
			t.Errorf("%s: %v, want %q on line 2", yaml, problems, want)
		}
		// Kept as written, so that a save does not lose it; it brings no rows.
		if c != nil && len(c.Sources) == 1 && want != `has no field "sort"` && !strings.Contains(want, "condition") && c.Sources[0].Valid() {
			t.Errorf("%s: valid %+v", yaml, c.Sources)
		}
	}
	many := "calendar: 1\nsources:\n" + strings.Repeat("  - {from: p/x, date: due}\n", MaxSources+1)
	c, problems := Parse(many)
	if len(c.Sources) != MaxSources || len(problems) != 1 || !strings.Contains(problems[0].Msg, "at most 10") {
		t.Errorf("too many: %d sources, %v", len(c.Sources), problems)
	}
}

func TestRowDays(t *testing.T) {
	for _, c := range []struct{ start, end, want string }{
		{"2026-11-24", "", "2026-11-24..2026-11-24"},
		{"2026-11-24", "2026-11-26", "2026-11-24..2026-11-26"},
		{"2026-11-24T10:00", "2026-11-26 18:00", "2026-11-24..2026-11-26"},
		{"2026-11-24", "2026-11-20", "2026-11-24..2026-11-24"},
		{"2026-11-24", "soon", "2026-11-24..2026-11-24"},
		{"tomorrow", "", ""},
	} {
		s, e, ok := RowDays(c.start, c.end)
		got := ""
		if ok {
			got = s.String() + ".." + e.String()
		}
		if got != c.want {
			t.Errorf("RowDays(%q, %q) = %q, want %q", c.start, c.end, got, c.want)
		}
	}
}

// The rows come among the events, by day, before the hours of their day;
// a source that does not read is a problem on its line; max cuts them all.
func TestTimesOf_Rows(t *testing.T) {
	src := "calendar: 1\ntimezone: Europe/Rome\nevents:\n  - {title: Lesson, date: 2026-11-24, time: 09:00-10:00}\n  - {title: Fair, date: 2026-11-23}\nsources:\n  - {from: p/plans, date: due, end: due_end}\n  - {from: p/broken, date: due}\n"
	rows := func(i int, s Source, from, to Date, max int) ([]Row, bool, error) {
		if s.From == "p/broken" {
			return nil, false, errors.New("where: no such field")
		}
		return []Row{
			{Path: "p/plans/a.md", Title: "A", Start: Date{2026, 11, 24}, End: Date{2026, 11, 24}, Movable: true},
			{Path: "p/plans/b.md", Title: "B", Start: Date{2026, 11, 22}, End: Date{2026, 11, 25}},
		}, false, nil
	}
	bt := TimesOf(src, 3, Date{2026, 11, 23}, Date{2026, 11, 29}, 0, rows)
	var got []string
	for _, tm := range bt.Times {
		s := tm.Title + "@" + tm.Start
		if tm.Row != "" {
			s += " row " + tm.Row + " field " + tm.Field + "/" + tm.EndField
			if tm.Movable {
				s += " movable"
			}
			if tm.Event != nil || tm.Source == nil || *tm.Source != 0 {
				t.Errorf("row %s: event %v, source %v", tm.Title, tm.Event, tm.Source)
			}
		} else if tm.Event == nil {
			t.Errorf("event %s without its index", tm.Title)
		}
		got = append(got, s)
	}
	want := "B@2026-11-22 row p/plans/b.md field due/due_end|Fair@2026-11-23|A@2026-11-24 row p/plans/a.md field due/due_end movable|Lesson@2026-11-24T09:00:00+01:00"
	if strings.Join(got, "|") != want {
		t.Errorf("times:\n got %s\nwant %s", strings.Join(got, "|"), want)
	}
	if len(bt.Problems) != 1 || bt.Problems[0].Line != 8 || !strings.Contains(bt.Problems[0].Msg, "p/broken: where: no such field") {
		t.Errorf("problems: %+v", bt.Problems)
	}
	if cut := TimesOf(src, 3, Date{2026, 11, 23}, Date{2026, 11, 29}, 2, rows); len(cut.Times) != 2 || !cut.Truncated {
		t.Errorf("max 2: %d times, truncated %v", len(cut.Times), cut.Truncated)
	}
	if none := TimesOf(src, 3, Date{2026, 11, 23}, Date{2026, 11, 29}, 0, nil); len(none.Times) != 2 {
		t.Errorf("without rows: %d times", len(none.Times))
	}
}

// A calendar's times have one order, with sources or without: by the
// instant they start, a day without hours first on a tie. 02:30 in the hour
// skipped is 03:30, after 03:10; a row of a day comes before an event at
// 00:00 of that day (IMP-246).
func TestTimesOf_OneOrder(t *testing.T) {
	events := "calendar: 1\ntimezone: Europe/Rome\nevents:\n" +
		"  - {title: skipped, date: 2026-03-29, time: \"02:30\"}\n" +
		"  - {title: late, date: 2026-03-29, time: \"03:10\"}\n" +
		"  - {title: midnight, date: 2026-03-30, time: \"00:00\"}\n"
	rows := func(int, Source, Date, Date, int) ([]Row, bool, error) {
		return []Row{{Path: "p/plans/a.md", Title: "row", Start: Date{2026, 3, 30}, End: Date{2026, 3, 30}}}, false, nil
	}
	order := func(bt BlockTimes) string {
		var out []string
		for _, tm := range bt.Times {
			out = append(out, tm.Title)
		}
		return strings.Join(out, " ")
	}
	from, to := Date{2026, 3, 29}, Date{2026, 3, 30}
	if got := order(TimesOf(events, 1, from, to, 0, nil)); got != "late skipped midnight" {
		t.Errorf("without sources: %s", got)
	}
	withSources := events + "sources:\n  - {from: p/plans, date: due}\n"
	if got := order(TimesOf(withSources, 1, from, to, 0, rows)); got != "late skipped row midnight" {
		t.Errorf("with a source: %s", got)
	}
}

// A row goes out as a day, or days, its UID from its note and field; the
// same row from two sources once.
func TestExportICS_Rows(t *testing.T) {
	c, _ := Parse("calendar: 1\nevents: []\nsources: [{from: p/plans, date: due}]\n")
	s := c.Sources[0]
	r := Row{Path: "p/plans/a.md", Title: "Plan, A", Start: Date{2026, 11, 24}, End: Date{2026, 11, 26}}
	out := string(ExportICS([]*Calendar{c}, ExportOptions{UIDSuffix: "x@gosidian", Rows: []SourceRow{{Source: s, Row: r}, {Source: s, Row: r}}}))
	if n := strings.Count(out, "BEGIN:VEVENT"); n != 1 {
		t.Fatalf("%d events:\n%s", n, out)
	}
	for _, want := range []string{"UID:row-", ".x@gosidian\r\n", "DTSTART;VALUE=DATE:20261124\r\n", "DTEND;VALUE=DATE:20261127\r\n", "SUMMARY:Plan\\, A\r\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	other := string(ExportICS([]*Calendar{c}, ExportOptions{UIDSuffix: "x@gosidian", Rows: []SourceRow{{Source: Source{From: "q", Date: "due"}, Row: r}}}))
	uid := func(s string) string { i := strings.Index(s, "UID:"); return s[i : i+strings.Index(s[i:], "\r\n")] }
	if uid(out) != uid(other) {
		t.Errorf("the UID of a row changes with its source's folder: %s, %s", uid(out), uid(other))
	}
}
