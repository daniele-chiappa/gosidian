package calendar

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// heavy is a block with one daily event of times repeats (none for 0),
// and the given numbers of one-day pauses, skips and changes, in this
// order on the rule's last dates: there checking each against a rule with
// times costs the most (BUG-162). Half the changes cancel a time, half
// move it to a day of the event's first year.
func heavy(times, pauses, skips, changes int) string {
	start := Date{2026, time.January, 1}
	var b strings.Builder
	b.WriteString("calendar: 1\nevents:\n  - title: a\n    date: 2026-01-01\n")
	last := times
	if times > 0 {
		fmt.Fprintf(&b, "    repeat: {every: day, times: %d}\n", times)
	} else {
		b.WriteString("    repeat: day\n")
		last = pauses + skips + changes
	}
	first := start.AddDays(last - pauses - skips - changes)
	if pauses > 0 {
		b.WriteString("    pause:\n")
		for i := range pauses {
			d := first.AddDays(i)
			fmt.Fprintf(&b, "      - {from: %s, to: %s}\n", d, d)
		}
	}
	if skips > 0 {
		b.WriteString("    skip: [")
		for i := range skips {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(first.AddDays(pauses + i).String())
		}
		b.WriteString("]\n")
	}
	if changes > 0 {
		b.WriteString("    changes:\n")
		for i := range changes {
			d := first.AddDays(pauses + skips + i)
			if i%2 == 0 {
				fmt.Fprintf(&b, "      - {date: %s, cancel: true}\n", d)
			} else {
				fmt.Fprintf(&b, "      - {date: %s, move: %s}\n", d, start.AddDays(i))
			}
		}
	}
	return b.String()
}

// A block near MaxBytes, with thousands of dates skipped, paused and
// changed at the end of a rule of many times, reads, shows and exports in
// a walk or two of the rule, not one for each date: before BUG-162 it took
// minutes.
func TestHeavyBlock(t *testing.T) {
	src := heavy(99000, 100, 8000, 3000)
	if len(src) > MaxBytes {
		t.Fatalf("%d bytes, over %d", len(src), MaxBytes)
	}
	began := time.Now()
	c := mustParse(t, src)
	from := Date{2026, time.January, 1}
	occ, _ := c.Between(from, from.AddDays(365), 0)
	ics := string(ExportICS([]*Calendar{c}, ExportOptions{}))
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
	// The 366 days of the first year, and the 183 times moved into it.
	if len(occ) != 366+183 {
		t.Errorf("%d occurrences in the first year, want %d", len(occ), 366+183)
	}
	if n := strings.Count(ics, "RECURRENCE-ID"); n != 1500 {
		t.Errorf("%d times moved in the export, want 1500", n)
	}
	first := from.AddDays(99000 - 100 - 8000 - 3000)
	for _, d := range []Date{first, first.AddDays(100), first.AddDays(100 + 8000 + 2998)} { // a pause, a skip, a cancel
		if s := strings.ReplaceAll(d.String(), "-", ""); !strings.Contains(ics, s) {
			t.Errorf("%s is not in the export", s)
		}
	}
}

// ruleHasMany and a walk without times up to lastTime give the dates of a
// rule with times as ruleHas and each do.
func TestRuleHasMany(t *testing.T) {
	for _, tc := range []struct{ date, repeat string }{
		{"2026-11-02", "{every: day, times: 40}"},
		{"2026-11-02", "{every: 3 days, times: 25}"},
		{"2026-11-02", "{every: week, on: [mon, thu], times: 30}"},
		{"2026-11-03", "{every: 2 weeks, on: [tue, sat], times: 15}"},
		{"2026-11-15", "{every: month, on: [1, 15, -1], times: 20}"},
		{"2026-11-10", "{every: month, on: 2nd tue, times: 12}"},
		{"2026-12-31", "{every: month, on: 31, times: 10}"},
		{"2028-02-29", "{every: year, times: 5}"},
		{"2026-11-02", "{every: week, on: [mon], cycle: {on: 3, off: 1}, times: 20}"},
		{"2026-11-02", "{every: day, cycle: [1, 0, 1], times: 30}"},
		{"2026-11-02", "{every: week, on: [mon, wed]}"},
	} {
		e := &mustParse(t, event(tc.date, tc.repeat)).Events[0]
		has := e.ruleHasMany()
		lo := e.Start.AddDays(-10)
		for d := lo; d.Before(lo.AddDays(6500)); d = d.AddDays(1) {
			if got, want := has(d), e.ruleHas(d); got != want {
				t.Errorf("%s: %s gives %v, want %v", tc.repeat, d, got, want)
			}
		}
		if e.Repeat.Times == 0 {
			continue
		}
		last, _ := e.lastTime()
		for a := lo; a.Before(last.AddDays(40)); a = a.AddDays(17) {
			b := a.AddDays(30)
			var want, got []Date
			in := func(out *[]Date) func(Date) bool {
				return func(d Date) bool {
					if !d.Before(a) {
						*out = append(*out, d)
					}
					return true
				}
			}
			e.each(a, b, in(&want))
			if b.After(last) {
				b = last
			}
			e.walk(a, b, 0, in(&got))
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("%s from %s: %v, want %v", tc.repeat, a, got, want)
			}
		}
	}
	// A rule whose times are more than one walk takes: past maxSteps
	// periods it gives no more.
	e := &mustParse(t, event("2026-01-01", "{every: day, times: 200000}")).Events[0]
	has := e.ruleHasMany()
	for i := maxSteps - 3; i < maxSteps+3; i++ {
		d := e.Start.AddDays(i)
		if got, want := has(d), e.ruleHas(d); got != want {
			t.Errorf("day %d: %v, want %v", i, got, want)
		}
	}
}

func BenchmarkParseTimesSkips(b *testing.B) {
	for _, n := range []int{10, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			src := heavy(99000, 0, n, n)
			for b.Loop() {
				if _, problems := Parse(src); len(problems) > 0 {
					b.Fatal(problems[0])
				}
			}
		})
	}
}

func BenchmarkBetweenTimesChanges(b *testing.B) {
	for _, n := range []int{10, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			c, problems := Parse(heavy(99000, 0, n, n))
			if len(problems) > 0 {
				b.Fatal(problems[0])
			}
			from := Date{2026, time.January, 1}
			for b.Loop() {
				c.Between(from, from.AddDays(365), 0)
			}
		})
	}
}

// Between in a zone that changes its hour, the year's times more than it
// keeps: the order of the hour skipped and the trim (IMP-246).
func BenchmarkBetweenDailyRome(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("calendar: 1\ntimezone: Europe/Rome\nevents:\n")
	for h := range 14 {
		fmt.Fprintf(&sb, "  - {title: e%d, date: 2026-01-01, time: \"%02d:30\", repeat: day}\n", h, h)
	}
	c, problems := Parse(sb.String())
	if len(problems) > 0 {
		b.Fatal(problems[0])
	}
	from := Date{2026, time.January, 1}
	for b.Loop() {
		c.Between(from, from.AddDays(365), 0)
	}
}

func BenchmarkBetweenManySkips(b *testing.B) {
	c, problems := Parse(heavy(0, 0, 8000, 0))
	if len(problems) > 0 {
		b.Fatal(problems[0])
	}
	from := Date{2026, time.January, 1}
	for b.Loop() {
		c.Between(from, from.AddDays(MaxRangeDays-1), 0)
	}
}

func BenchmarkExportTimesChanges(b *testing.B) {
	c, problems := Parse(heavy(99000, 100, 100, 100))
	if len(problems) > 0 {
		b.Fatal(problems[0])
	}
	for b.Loop() {
		ExportICS([]*Calendar{c}, ExportOptions{})
	}
}
