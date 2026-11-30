package calendar

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, src string) *Calendar {
	t.Helper()
	c, problems := Parse(src)
	if c == nil || len(problems) > 0 {
		t.Fatalf("Parse: %v", problems)
	}
	return c
}

func day(t *testing.T, s string) Date {
	t.Helper()
	d, ok := ParseDate(s)
	if !ok {
		t.Fatalf("bad date %q", s)
	}
	return d
}

// starts lists the first days of the occurrences from from to to.
func starts(t *testing.T, src, from, to string) []string {
	t.Helper()
	occ, _ := mustParse(t, src).Between(day(t, from), day(t, to), 0)
	out := make([]string, 0, len(occ))
	for _, o := range occ {
		out = append(out, o.Start.String())
	}
	return out
}

func list(s string) []string { return strings.Fields(s) }

func event(date, repeat string) string {
	return "events:\n  - title: e\n    date: " + date + "\n    time: 09:00-10:00\n    repeat: " + repeat + "\n"
}

// The examples of RFC 5545 §3.8.5.3 the format can say, with the dates the
// norm gives.
func TestRFC5545Examples(t *testing.T) {
	cases := []struct {
		name, date, repeat, to string
		want                   []string
	}{
		{"daily, 10 times", "1997-09-02", "{every: day, times: 10}", "1998-12-31",
			list("1997-09-02 1997-09-03 1997-09-04 1997-09-05 1997-09-06 1997-09-07 1997-09-08 1997-09-09 1997-09-10 1997-09-11")},
		{"every other day", "1997-09-02", "2 days", "1997-09-12",
			list("1997-09-02 1997-09-04 1997-09-06 1997-09-08 1997-09-10 1997-09-12")},
		{"every 10 days, 5 times", "1997-09-02", "{every: 10 days, times: 5}", "1998-12-31",
			list("1997-09-02 1997-09-12 1997-09-22 1997-10-02 1997-10-12")},
		{"weekly, 10 times", "1997-09-02", "{every: week, times: 10}", "1998-12-31",
			list("1997-09-02 1997-09-09 1997-09-16 1997-09-23 1997-09-30 1997-10-07 1997-10-14 1997-10-21 1997-10-28 1997-11-04")},
		{"every other week", "1997-09-02", "{every: 2 weeks}", "1997-10-31",
			list("1997-09-02 1997-09-16 1997-09-30 1997-10-14 1997-10-28")},
		{"weekly on Tuesday and Thursday, 10 times", "1997-09-02", "{every: week, on: [tue, thu], times: 10}", "1998-12-31",
			list("1997-09-02 1997-09-04 1997-09-09 1997-09-11 1997-09-16 1997-09-18 1997-09-23 1997-09-25 1997-09-30 1997-10-02")},
		{"every other week on Monday, Wednesday, Friday", "1997-09-01", "{every: 2 weeks, on: [mon, wed, fri], until: 1997-12-23}", "1998-12-31",
			list("1997-09-01 1997-09-03 1997-09-05 1997-09-15 1997-09-17 1997-09-19 1997-09-29 1997-10-01 1997-10-03 1997-10-13 1997-10-15 1997-10-17 1997-10-27 1997-10-29 1997-10-31 1997-11-10 1997-11-12 1997-11-14 1997-11-24 1997-11-26 1997-11-28 1997-12-08 1997-12-10 1997-12-12 1997-12-22")},
		{"every other week on Tuesday and Thursday, 8 times", "1997-09-02", "{every: 2 weeks, on: [tue, thu], times: 8}", "1998-12-31",
			list("1997-09-02 1997-09-04 1997-09-16 1997-09-18 1997-09-30 1997-10-02 1997-10-14 1997-10-16")},
		{"monthly on the first Friday, 10 times", "1997-09-05", "{every: month, on: 1st fri, times: 10}", "1998-12-31",
			list("1997-09-05 1997-10-03 1997-11-07 1997-12-05 1998-01-02 1998-02-06 1998-03-06 1998-04-03 1998-05-01 1998-06-05")},
		{"every other month on the first and last Sunday, 10 times", "1997-09-07", "{every: 2 months, on: [1st sun, last sun], times: 10}", "1998-12-31",
			list("1997-09-07 1997-09-28 1997-11-02 1997-11-30 1998-01-04 1998-01-25 1998-03-01 1998-03-29 1998-05-03 1998-05-31")},
		{"monthly on the third day from the end", "1997-09-28", "{every: month, on: -3}", "1998-02-28",
			list("1997-09-28 1997-10-29 1997-11-28 1997-12-29 1998-01-29 1998-02-26")},
		{"monthly on the 2nd and 15th, 10 times", "1997-09-02", "{every: month, on: [2, 15], times: 10}", "1998-12-31",
			list("1997-09-02 1997-09-15 1997-10-02 1997-10-15 1997-11-02 1997-11-15 1997-12-02 1997-12-15 1998-01-02 1998-01-15")},
		{"monthly on the first and last day, 10 times", "1997-09-30", "{every: month, on: [1, -1], times: 10}", "1998-12-31",
			list("1997-09-30 1997-10-01 1997-10-31 1997-11-01 1997-11-30 1997-12-01 1997-12-31 1998-01-01 1998-01-31 1998-02-01")},
		{"every 18 months on the 10th to the 15th, 10 times", "1997-09-10", "{every: 18 months, on: [10, 11, 12, 13, 14, 15], times: 10}", "2000-12-31",
			list("1997-09-10 1997-09-11 1997-09-12 1997-09-13 1997-09-14 1997-09-15 1999-03-10 1999-03-11 1999-03-12 1999-03-13")},
		{"every Tuesday, every other month", "1997-09-02", "{every: 2 months, on: tue}", "1998-03-31",
			list("1997-09-02 1997-09-09 1997-09-16 1997-09-23 1997-09-30 1997-11-04 1997-11-11 1997-11-18 1997-11-25 1998-01-06 1998-01-13 1998-01-20 1998-01-27 1998-03-03 1998-03-10 1998-03-17 1998-03-24 1998-03-31")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := starts(t, event(tc.date, tc.repeat), "1997-01-01", tc.to)
			if !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
}

func TestDailyUntil(t *testing.T) {
	got := starts(t, event("1997-09-02", "{every: day, until: 1997-12-23}"), "1997-01-01", "1998-12-31")
	if len(got) != 113 || got[0] != "1997-09-02" || got[len(got)-1] != "1997-12-23" {
		t.Errorf("got %d dates, %s to %s", len(got), got[0], got[len(got)-1])
	}
}

// A day a month or a year lacks is not a date of the rule (RFC 5545): no
// moving to the last day.
func TestMissingDays(t *testing.T) {
	if got, want := starts(t, event("2027-01-31", "month"), "2027-01-01", "2027-08-31"),
		list("2027-01-31 2027-03-31 2027-05-31 2027-07-31 2027-08-31"); !slices.Equal(got, want) {
		t.Errorf("monthly on the 31st: %v, want %v", got, want)
	}
	if got, want := starts(t, event("2028-02-29", "year"), "2028-01-01", "2033-12-31"),
		list("2028-02-29 2032-02-29"); !slices.Equal(got, want) {
		t.Errorf("yearly on 29 February: %v, want %v", got, want)
	}
}

// A range far from the first date gives the dates a walk from the first
// date gives there: the jump to the range keeps the periods and cycles.
func TestRangeLaterThanStart(t *testing.T) {
	for _, repeat := range []string{
		"{every: 3 days}", "{every: 2 weeks, on: [mon, thu]}", "{every: week, on: [mon, wed], cycle: {on: 3, off: 1}}",
		"{every: 5 months, on: 4th mon}", "{every: 2 years}", "{every: day, cycle: [1, 1, 0]}",
	} {
		src := event("2026-11-23", repeat)
		all := starts(t, src, "2026-11-01", "2031-12-31")
		var want []string
		for _, d := range all {
			if d >= "2030-03-01" {
				want = append(want, d)
			}
		}
		if got := starts(t, src, "2030-03-01", "2031-12-31"); !slices.Equal(got, want) {
			t.Errorf("%s: from 2030 %v, want %v", repeat, got, want)
		}
	}
}

func TestCycles(t *testing.T) {
	if got, want := starts(t, event("2026-11-23", "{every: week, on: [mon, wed], cycle: {on: 3, off: 1}}"), "2026-11-01", "2026-12-31"),
		list("2026-11-23 2026-11-25 2026-11-30 2026-12-02 2026-12-07 2026-12-09 2026-12-21 2026-12-23 2026-12-28 2026-12-30"); !slices.Equal(got, want) {
		t.Errorf("3 weeks on, 1 off: %v, want %v", got, want)
	}
	if got, want := starts(t, event("2026-11-01", "{every: day, cycle: [1, 1, 0]}"), "2026-11-01", "2026-11-09"),
		list("2026-11-01 2026-11-02 2026-11-04 2026-11-05 2026-11-07 2026-11-08"); !slices.Equal(got, want) {
		t.Errorf("2 days on, 1 off: %v, want %v", got, want)
	}
}

const lessons = `calendar: 1
timezone: Europe/Rome
events:
  - title: Lezione
    id: lez
    date: 2026-11-23
    time: 18:00-19:30
    repeat: {every: 2 weeks, on: [mon, thu], until: 2027-02-28}
    skip: [2026-12-10]
    pause:
      - {from: 2026-12-21, to: 2027-01-06}
    changes:
      - {date: 2027-01-18, time: 19:00-20:30}
      - {date: 2027-01-21, move: 2027-01-22, place: Aula 2}
      - {date: 2027-02-01, cancel: true}
    place: Sala grande
`

func TestSkipPauseChanges(t *testing.T) {
	c := mustParse(t, lessons)
	occ, _ := c.Between(day(t, "2026-11-01"), day(t, "2027-02-28"), 0)
	var got []string
	for _, o := range occ {
		s := When(o)
		if !o.Original.IsZero() {
			s += " (" + o.Original.String() + ", " + o.Place + ")"
		}
		got = append(got, s)
	}
	want := []string{
		"2026-11-23 18:00–19:30", "2026-11-26 18:00–19:30",
		"2026-12-07 18:00–19:30", // 12-10 skipped
		// 12-21 to 01-06 paused: 12-21, 12-24, 01-04
		"2027-01-07 18:00–19:30",
		"2027-01-18 19:00–20:30 (2027-01-18, Sala grande)",
		"2027-01-22 18:00–19:30 (2027-01-21, Aula 2)",
		// 02-01 cancelled
		"2027-02-04 18:00–19:30", "2027-02-15 18:00–19:30", "2027-02-18 18:00–19:30",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A time moved in from a day out of the range shows; moved out, not.
	if occ, _ := c.Between(day(t, "2027-01-22"), day(t, "2027-01-22"), 0); len(occ) != 1 || occ[0].Original != day(t, "2027-01-21") {
		t.Errorf("moved in: %+v", occ)
	}
	if occ, _ := c.Between(day(t, "2027-01-21"), day(t, "2027-01-21"), 0); len(occ) != 0 {
		t.Errorf("moved out: %+v", occ)
	}
}

// Times counts the dates skipped too, as COUNT does with EXDATE.
func TestTimesCountsSkipped(t *testing.T) {
	src := "events:\n  - title: e\n    date: 2026-11-01\n    repeat: {every: day, times: 5}\n    skip: [2026-11-03]\n"
	if got, want := starts(t, src, "2026-11-01", "2026-12-31"), list("2026-11-01 2026-11-02 2026-11-04 2026-11-05"); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSpansAndOverlap(t *testing.T) {
	src := `events:
  - title: Festival
    from: 2026-12-03
    to: 2026-12-06
  - title: Turno
    from: 2026-11-27 22:00
    to: 2026-11-28 06:00
  - title: Sera
    date: 2026-11-29
    time: 22:00-00:00
  - title: Notte
    date: 2026-11-30
    time: 23:00-01:00
`
	c := mustParse(t, src)
	check := func(from, to string, want ...string) {
		t.Helper()
		occ, _ := c.Between(day(t, from), day(t, to), 0)
		var got []string
		for _, o := range occ {
			got = append(got, o.Title+" "+When(o))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s to %s: got %q, want %q", from, to, got, want)
		}
	}
	check("2026-12-05", "2026-12-10", "Festival 2026-12-03 to 2026-12-06")
	check("2026-11-28", "2026-11-28", "Turno 2026-11-27 22:00 to 2026-11-28 06:00")
	check("2026-11-30", "2026-11-30", "Notte 2026-11-30 23:00 to 2026-12-01 01:00") // Sera ends at midnight
	check("2026-12-01", "2026-12-01", "Notte 2026-11-30 23:00 to 2026-12-01 01:00")
	check("2026-11-29", "2026-11-29", "Sera 2026-11-29 22:00–00:00")
}

// The earliest occurrences of all the events, whatever their order in the
// calendar.
func TestBetweenCap(t *testing.T) {
	src := "events:\n  - title: b\n    date: 2026-11-05\n    repeat: day\n  - title: a\n    date: 2026-11-01\n    repeat: day\n"
	occ, more := mustParse(t, src).Between(day(t, "2026-11-01"), day(t, "2026-12-31"), 6)
	var got []string
	for _, o := range occ {
		got = append(got, o.Title+o.Start.String()[8:])
	}
	if want := list("a01 a02 a03 a04 a05 b05"); !slices.Equal(got, want) || !more {
		t.Errorf("got %v (more %v), want %v", got, more, want)
	}
}

// In the hour skipped when the clocks go forward, an hour written there is
// the later hour it is: 02:30 is 03:30, after 03:10, in Between's order and
// so in its cut (IMP-246).
func TestBetween_HourSkippedInOrder(t *testing.T) {
	c := mustParse(t, "timezone: Europe/Rome\nevents:\n"+
		"  - {title: skipped, date: 2026-03-29, time: \"02:30\"}\n"+
		"  - {title: late, date: 2026-03-29, time: \"03:10\"}\n"+
		"  - {title: early, date: 2026-03-29, time: \"01:30\"}\n"+
		"  - {title: day, date: 2026-03-29}\n"+
		"  - {title: weekly, date: 2026-03-22, time: \"02:45\", repeat: week}\n")
	titles := func(occ []Occurrence) string {
		var out []string
		for _, o := range occ {
			out = append(out, o.Title)
		}
		return strings.Join(out, " ")
	}
	d := day(t, "2026-03-29")
	if occ, _ := c.Between(d.AddDays(-7), d, 0); titles(occ) != "weekly day early late skipped weekly" {
		t.Errorf("order: %s", titles(occ))
	}
	if occ, more := c.Between(d, d, 3); titles(occ) != "day early late" || !more {
		t.Errorf("cut at 3: %s (more %v)", titles(occ), more)
	}
	// No change of hour: the hours as written.
	if occ, _ := c.Between(d.AddDays(-7), d.AddDays(-7), 0); titles(occ) != "weekly" {
		t.Errorf("the week before: %s", titles(occ))
	}
}

// America/Nuuk skips Saturday 23:00 to 24:00: 23:30 written on Saturday is
// Sunday 00:30, after Sunday's day and its 00:10, in Between, its cut and
// TimesOf alike (IMP-246).
func TestBetween_HourSkippedAtTheDaysEnd(t *testing.T) {
	src := "calendar: 1\ntimezone: America/Nuuk\nevents:\n" +
		"  - {title: saturday, date: 2026-03-28, time: \"23:30\"}\n" +
		"  - {title: sunday, date: 2026-03-29, time: \"00:10\"}\n" +
		"  - {title: day, date: 2026-03-29}\n" +
		"  - {title: friday, date: 2026-03-27, time: \"23:30\"}\n"
	c := mustParse(t, src)
	titles := func(occ []Occurrence) string {
		var out []string
		for _, o := range occ {
			out = append(out, o.Title)
		}
		return strings.Join(out, " ")
	}
	from, to := day(t, "2026-03-27"), day(t, "2026-03-29")
	if occ, _ := c.Between(from, to, 0); titles(occ) != "friday day sunday saturday" {
		t.Errorf("order: %s", titles(occ))
	}
	if occ, more := c.Between(from, to, 3); titles(occ) != "friday day sunday" || !more {
		t.Errorf("cut at 3: %s (more %v)", titles(occ), more)
	}
	var got []string
	for _, tm := range TimesOf(src, 1, from, to, 0, nil).Times {
		got = append(got, tm.Title)
	}
	if strings.Join(got, " ") != "friday day sunday saturday" {
		t.Errorf("TimesOf: %v", got)
	}
}

// The hours skipped are found across the end of a leap year, where Go's
// ZoneBounds gives a bound that does not move on (IMP-246); a zone without
// changes has none.
func TestSkippedHours(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	got := skippedHours(rome, Date{2028, 1, 1}, Date{2030, 12, 31})
	want := map[Date]skipped{{2028, 3, 26}: {120, 60}, {2029, 3, 25}: {120, 60}, {2030, 3, 31}: {120, 60}}
	if !maps.Equal(got, want) {
		t.Errorf("Rome 2028-2030: %v", got)
	}
	if got := skippedHours(time.UTC, Date{2028, 1, 1}, Date{2030, 12, 31}); got != nil {
		t.Errorf("UTC: %v", got)
	}
}

// The hours are local: 10:00 stays 10:00 across the change of hour, and an
// hour skipped or repeated reads as RFC 5545 says.
func TestDaylightSaving(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, "timezone: Europe/Rome\nevents:\n  - title: e\n    date: 2026-03-23\n    time: 10:00-11:00\n    repeat: week\n")
	occ, _ := c.Between(day(t, "2026-03-23"), day(t, "2026-03-30"), 0)
	if len(occ) != 2 {
		t.Fatalf("got %d", len(occ))
	}
	for i, want := range []string{"2026-03-23T09:00:00Z", "2026-03-30T08:00:00Z"} {
		if got := occ[i].StartTime(c.Location()).UTC().Format(time.RFC3339); got != want {
			t.Errorf("week %d starts %s, want %s", i, got, want)
		}
	}
	if got := Instant(day(t, "2026-03-29"), 150, rome).Format(time.RFC3339); got != "2026-03-29T03:30:00+02:00" {
		t.Errorf("02:30 in the hour skipped: %s", got)
	}
	if got := Instant(day(t, "2026-10-25"), 150, rome).Format(time.RFC3339); got != "2026-10-25T02:30:00+02:00" {
		t.Errorf("02:30 in the hour repeated: %s, want its first time", got)
	}
	if got := Instant(day(t, "2026-11-29"), 1440, rome).Format(time.RFC3339); got != "2026-11-30T00:00:00+01:00" {
		t.Errorf("24:00: %s", got)
	}
}
