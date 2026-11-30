package calendar

import (
	"slices"
	"strings"
	"testing"
)

func TestParseForms(t *testing.T) {
	c := mustParse(t, `calendar: 1
title: Redazione
timezone: Europe/Rome
events:
  - title: Consegna
    date: 2026-12-03
  - title: Festival
    from: 2026-12-03
    to: 2026-12-06
  - title: Riunione
    date: 2026-11-24
    time: 10:00–11:30
  - title: Sveglia
    date: 2026-11-24
    time: "07:00"
  - title: Turno
    from: 2026-11-27 22:00:00
    to: "06:00"
  - title: Corso
    date: 2026-11-23
    repeat: 2 weeks
    note: "[[corsi/programma]]"
    tags: corso
`)
	if c.Title != "Redazione" || c.Location().String() != "Europe/Rome" || len(c.Events) != 6 {
		t.Fatalf("calendar: %+v", c)
	}
	e := c.Events
	if !e[0].AllDay || e[0].Start != e[0].End {
		t.Errorf("one day: %+v", e[0])
	}
	if !e[1].AllDay || e[1].End != day(t, "2026-12-06") {
		t.Errorf("days: %+v", e[1])
	}
	if e[2].AllDay || e[2].From != 600 || e[2].To != 690 || !e[2].HasEnd {
		t.Errorf("hours: %+v", e[2])
	}
	if e[3].HasEnd || e[3].From != 420 {
		t.Errorf("a moment: %+v", e[3])
	}
	if e[4].End != day(t, "2026-11-28") || e[4].To != 360 {
		t.Errorf("past midnight: %+v", e[4])
	}
	if e[5].Repeat == nil || e[5].Repeat.Every != 2 || e[5].Repeat.Unit != Week || !slices.Equal(e[5].Tags, []string{"corso"}) {
		t.Errorf("repeat as text: %+v", e[5])
	}
	if links := Links(c); len(links) != 1 || links[0].Target != "corsi/programma" {
		t.Errorf("links: %+v", links)
	}
}

func TestParseEmpty(t *testing.T) {
	c, problems := Parse("")
	if c == nil || len(problems) != 0 || len(c.Events) != 0 {
		t.Errorf("an empty block is an empty calendar: %+v %v", c, problems)
	}
}

func TestParseProblems(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"version", "calendar: 2\n", "format this server does not read"},
		{"unknown field", "events:\n  - title: a\n    date: 2026-11-01\n    colour: red\n", `no field "colour"`},
		{"no title", "events:\n  - date: 2026-11-01\n", "has a title"},
		{"no day", "events:\n  - title: a\n", "has a date"},
		{"bad date", "events:\n  - title: a\n    date: 2026-13-01\n", "is a date"},
		{"bad hours", "events:\n  - title: a\n    date: 2026-11-01\n    time: 25:00\n", "HH:MM-HH:MM"},
		{"date and from", "events:\n  - title: a\n    date: 2026-11-01\n    from: 2026-11-01\n", "not both"},
		{"to before from", "events:\n  - title: a\n    from: 2026-11-05\n    to: 2026-11-01\n", "before from"},
		{"bad every", "events:\n  - title: a\n    date: 2026-11-01\n    repeat: fortnight\n", "day, week, month or year"},
		{"on with days", "events:\n  - title: a\n    date: 2026-11-01\n    repeat: {every: day, on: mon}\n", "weekdays are for weeks and months"},
		{"month day with weekly", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: week, on: 15}\n", "weekly rule takes weekdays"},
		{"bad on", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: month, on: 6th mon}\n", "in a month"},
		{"until and times", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: week, until: 2026-12-01, times: 3}\n", "not both"},
		{"until before", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: week, until: 2026-10-01}\n", "before the first date"},
		{"cycle with every 2", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: 2 weeks, cycle: {on: 1, off: 1}}\n", "one by one"},
		{"cycle all off", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: {every: week, cycle: [0, 0]}\n", "one of them on"},
		{"timezone", "timezone: Europe/Atlantis\n", "IANA"},
		{"skip without repeat", "events:\n  - title: a\n    date: 2026-11-02\n    skip: 2026-11-09\n", "has no repeat"},
		{"first date off the rule", "events:\n  - title: a\n    date: 2026-11-04\n    repeat: {every: week, on: [mon, thu]}\n", "first time is 2026-11-05"},
		{"skip off the rule", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: week\n    skip: 2026-11-10\n", "not a date of the rule"},
		{"change off the rule", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: week\n    changes:\n      - {date: 2026-11-10, cancel: true}\n", "has no time on 2026-11-10"},
		{"change twice", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: week\n    changes:\n      - {date: 2026-11-09, cancel: true}\n      - {date: 2026-11-09, move: 2026-11-10}\n", "changed twice"},
		{"cancel and move", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: week\n    changes:\n      - {date: 2026-11-09, cancel: true, move: 2026-11-10}\n", "changes nothing else"},
		{"hours of an all-day", "events:\n  - title: a\n    date: 2026-11-02\n    repeat: week\n    changes:\n      - {date: 2026-11-09, time: 10:00}\n", "this one is all day"},
		{"duplicate id", "events:\n  - {title: a, id: x, date: 2026-11-02}\n  - {title: b, id: x, date: 2026-11-03}\n", "used twice"},
		{"bad note", "events:\n  - {title: a, date: 2026-11-02, note: corsi}\n", "[[note]]"},
		{"not YAML", "events: [\n", "not valid YAML"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, problems := Parse(tc.src)
			var msgs []string
			for _, p := range problems {
				msgs = append(msgs, p.String())
			}
			if !strings.Contains(strings.Join(msgs, "\n"), tc.want) {
				t.Errorf("problems %q, want one with %q", msgs, tc.want)
			}
		})
	}
}

func TestEventText(t *testing.T) {
	c := mustParse(t, lessons)
	got := EventText(&c.Events[0])
	want := "Lezione [lez] — every 2 weeks on Mon, Thu until 2027-02-28, from 2026-11-23 18:00–19:30; skips 2026-12-10; " +
		"paused 2026-12-21 to 2027-01-06; on 2027-01-18 at 19:00–20:30; on 2027-01-21 moved to 2027-01-22, at Aula 2; " +
		"on 2027-02-01 cancelled; at Sala grande"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for repeat, want := range map[string]string{
		"{every: month, on: 2nd tue}":                      "every month on the 2nd Tue",
		"{every: month, on: [-1]}":                         "every month on the last day",
		"{every: week, on: [mon], cycle: {on: 3, off: 1}}": "every week on Mon, 3 weeks on and 1 off",
		"{every: day, times: 1}":                           "every day, 1 time",
		"{every: day, cycle: [1, 0, 1]}":                   "every day, days in a cycle on, off, on",
	} {
		c, _ := Parse(event("2026-11-02", repeat))
		if c == nil || len(c.Events) != 1 {
			t.Fatalf("%s does not read", repeat)
		}
		if got := RuleText(c.Events[0].Repeat); got != want {
			t.Errorf("%s: %q, want %q", repeat, got, want)
		}
	}
}

func TestSummaries(t *testing.T) {
	body := []byte("# Corsi\n\n```calendar\n" + lessons + "```\n\n```calendar\nevents: [\n```\n")
	got := Summaries(body)
	if len(got) != 2 {
		t.Fatalf("got %d summaries", len(got))
	}
	if got[0].Line != 3 || got[0].Events != 1 || got[0].Timezone != "Europe/Rome" || !strings.Contains(got[0].Text, "Lezione") {
		t.Errorf("first: %+v", got[0])
	}
	if len(got[1].Problems) == 0 {
		t.Errorf("second has no problems: %+v", got[1])
	}
}
