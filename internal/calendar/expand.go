package calendar

import (
	"slices"
	"sort"
	"time"
)

// lastDate bounds a walk that has no other end.
var lastDate = Date{9999, time.December, 31}

// Occurrence is one time of an event, as a day of the calendar shows it.
type Occurrence struct {
	// Event is the event's index in Calendar.Events.
	Event int
	ID    string
	// Start and End are the first and last day; From and To the minutes,
	// as in Event.
	Start, End  Date
	AllDay      bool
	From, To    int
	HasEnd      bool
	Title       string
	Place, Note string
	Text        string
	Tags        []string
	// Repeats says the event has a rule.
	Repeats bool
	// Original is the day the rule gives for a time changed; zero for one
	// as the rule gives it.
	Original Date
}

// LastDay is the last day the occurrence shows on: one with hours that
// ends at midnight does not reach the day after.
func (o Occurrence) LastDay() Date {
	if !o.AllDay && o.HasEnd && o.To == 0 && o.End.After(o.Start) {
		return o.End.AddDays(-1)
	}
	return o.End
}

// StartTime is the instant an occurrence with hours starts, in loc.
func (o Occurrence) StartTime(loc *time.Location) time.Time { return Instant(o.Start, o.From, loc) }

// EndTime is the instant an occurrence with hours ends, in loc.
func (o Occurrence) EndTime(loc *time.Location) time.Time { return Instant(o.End, o.To, loc) }

// Instant is the hour minute of day d in loc, as RFC 5545 §3.3.5 reads a
// local time: in the hour skipped when the clocks go forward, with the
// offset before the change (02:30 is 03:30); in the hour that comes twice
// when they go back, its first time.
func Instant(d Date, minute int, loc *time.Location) time.Time {
	civil := time.Date(d.Y, d.M, d.D, minute/60, minute%60, 0, 0, time.UTC)
	near := time.Date(d.Y, d.M, d.D, minute/60, minute%60, 0, 0, loc)
	_, before := near.Add(-12 * time.Hour).Zone()
	_, after := near.Add(12 * time.Hour).Zone()
	var best time.Time
	for _, off := range []int{before, after} {
		u := civil.Add(-time.Duration(off) * time.Second).In(loc)
		y, m, dd := u.Date()
		cy, cm, cd := civil.Date()
		if y == cy && m == cm && dd == cd && u.Hour() == civil.Hour() && u.Minute() == civil.Minute() &&
			(best.IsZero() || u.Before(best)) {
			best = u
		}
	}
	if best.IsZero() {
		best = civil.Add(-time.Duration(before) * time.Second).In(loc)
	}
	return best
}

func validDate(y int, m time.Month, d int) (Date, bool) {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	got := dateOf(t)
	return got, got == Date{y, m, d}
}

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// periodStart is the first day of the rule's period k, counted from the
// first date's.
func (e *Event) periodStart(k int) Date {
	switch e.Repeat.Unit {
	case Week:
		return e.Start.weekStart().AddDays(7 * k)
	case Month:
		return dateOf(time.Date(e.Start.Y, e.Start.M+time.Month(k), 1, 0, 0, 0, 0, time.UTC))
	case Year:
		return Date{e.Start.Y + k, time.January, 1}
	}
	return e.Start.AddDays(k)
}

// periodOf is the index of the period d falls in.
func (e *Event) periodOf(d Date) int {
	switch e.Repeat.Unit {
	case Week:
		return e.Start.weekStart().DaysTo(d.weekStart()) / 7
	case Month:
		return (d.Y-e.Start.Y)*12 + int(d.M) - int(e.Start.M)
	case Year:
		return d.Y - e.Start.Y
	}
	return e.Start.DaysTo(d)
}

// periodDates is the dates the rule gives in period k, in order.
func (e *Event) periodDates(k int, buf []Date) []Date {
	rp := e.Repeat
	out := buf[:0]
	ps := e.periodStart(k)
	switch rp.Unit {
	case Day:
		out = append(out, ps)
	case Week:
		if len(rp.Weekdays) == 0 {
			return append(out, ps.AddDays((int(e.Start.Weekday())+6)%7))
		}
		for _, wd := range rp.Weekdays {
			out = append(out, ps.AddDays((int(wd)+6)%7))
		}
	case Month:
		n := daysIn(ps.Y, ps.M)
		lead := int(ps.Weekday()) // the weekday of the 1st
		switch {
		case len(rp.MonthDays) > 0:
			for _, md := range rp.MonthDays {
				day := md
				if md < 0 {
					day = n + md + 1
				}
				if day >= 1 && day <= n {
					out = append(out, Date{ps.Y, ps.M, day})
				}
			}
		case len(rp.Nths) > 0:
			for _, nth := range rp.Nths {
				first := 1 + (int(nth.Day)-lead+7)%7
				day := first + 7*(nth.N-1)
				if nth.N < 0 {
					day = first + 7*((n-first)/7)
				}
				if day >= 1 && day <= n {
					out = append(out, Date{ps.Y, ps.M, day})
				}
			}
		case len(rp.Weekdays) > 0:
			for _, wd := range rp.Weekdays {
				for day := 1 + (int(wd)-lead+7)%7; day <= n; day += 7 {
					out = append(out, Date{ps.Y, ps.M, day})
				}
			}
		default:
			if e.Start.D <= n {
				out = append(out, Date{ps.Y, ps.M, e.Start.D})
			}
		}
		slices.SortFunc(out, Date.Compare)
		out = slices.Compact(out)
	case Year:
		if d, ok := validDate(ps.Y, e.Start.M, e.Start.D); ok {
			out = append(out, d)
		}
	}
	return out
}

// each calls fn with the dates the rule gives, in order, from the period
// of hint on, until fn says false, the rule ends or a date passes limit.
// The dates skipped are given too: they count for times, as EXDATE does
// for COUNT. A rule with times is walked from its first date, since its
// times count from there.
func (e *Event) each(hint, limit Date, fn func(Date) bool) {
	if e.Repeat == nil {
		if !e.Start.After(limit) {
			fn(e.Start)
		}
		return
	}
	e.walk(hint, limit, e.Repeat.Times, fn)
}

// walk is each for an event that repeats, with times given apart: 0 walks
// the rule as if it had none.
func (e *Event) walk(hint, limit Date, times int, fn func(Date) bool) {
	rp := e.Repeat
	k := 0
	if times == 0 && hint.After(e.Start) {
		k = e.periodOf(hint)
		k -= k % rp.Every
	}
	count := 0
	var buf [31]Date
	for steps := 0; steps < maxSteps; steps, k = steps+1, k+rp.Every {
		if e.periodStart(k).After(limit) || (!rp.Until.IsZero() && e.periodStart(k).After(rp.Until)) {
			return
		}
		if len(rp.Cycle) > 0 && !rp.Cycle[k%len(rp.Cycle)] {
			continue
		}
		for _, d := range e.periodDates(k, buf[:0]) {
			if d.Before(e.Start) {
				continue
			}
			if d.After(limit) || (!rp.Until.IsZero() && d.After(rp.Until)) {
				return
			}
			count++
			if !fn(d) || (times > 0 && count >= times) {
				return
			}
		}
	}
}

// first is the first date the rule gives.
func (e *Event) first() (Date, bool) {
	var got Date
	found := false
	e.each(e.Start, lastDate, func(d Date) bool { got, found = d, true; return false })
	return got, found
}

// ruleHas says the rule gives d.
func (e *Event) ruleHas(d Date) bool {
	found := false
	e.each(d, d, func(x Date) bool {
		if x == d {
			found = true
		}
		return !found
	})
	return found
}

// lastTime is the last date a rule with times gives, walking it once from
// its first date; false when it gives none.
func (e *Event) lastTime() (last Date, ok bool) {
	e.each(e.Start, lastDate, func(d Date) bool { last, ok = d, true; return true })
	return last, ok
}

// ruleHasMany is ruleHas for many dates of one event. ruleHas walks a rule
// with times from its first date, since its times count from there, so
// many dates cost dates × periods (BUG-162). Here such a rule is walked
// once, to its last time, at the first date asked; then each date is looked
// for from its own period, as in a rule without times. The rule must not
// change while the function is used.
func (e *Event) ruleHasMany() func(Date) bool {
	if e.Repeat == nil || e.Repeat.Times == 0 {
		return e.ruleHas
	}
	var last Date
	walked := false
	return func(d Date) bool {
		if !walked {
			last, _ = e.lastTime()
			walked = true
		}
		found := false
		if !d.After(last) {
			e.walk(d, d, 0, func(x Date) bool { found = x == d; return !found })
		}
		return found
	}
}

// skipped says d is a date the event skips or pauses on.
func (e *Event) skipped(d Date) bool {
	if slices.Contains(e.Skip, d) {
		return true
	}
	for _, p := range e.Pause {
		if p.Has(d) {
			return true
		}
	}
	return false
}

func (e *Event) change(d Date) *Change {
	for i := range e.Changes {
		if e.Changes[i].Date == d {
			return &e.Changes[i]
		}
	}
	return nil
}

// occurrence is the time the rule gives on d, with its change; false when
// the change cancels it.
func (e *Event) occurrence(i int, d Date, ch *Change) (Occurrence, bool) {
	span := e.span()
	o := Occurrence{
		Event: i, ID: e.ID, Start: d, End: d.AddDays(span),
		AllDay: e.AllDay, From: e.From, To: e.To, HasEnd: e.HasEnd,
		Title: e.Title, Place: e.Place, Note: e.Note, Text: e.Text, Tags: e.Tags,
		Repeats: e.Repeat != nil,
	}
	if ch == nil {
		return o, true
	}
	if ch.Cancel {
		return o, false
	}
	o.Original = d
	if !ch.Move.IsZero() {
		o.Start, o.End = ch.Move, ch.Move.AddDays(span)
	}
	if ch.HasTime {
		o.From, o.To, o.HasEnd = ch.From, ch.To, ch.HasEnd
		// The hours of one day, or of a night; an event of more days keeps
		// its days.
		if e.Start == e.End || (span == 1 && e.HasEnd && e.To <= e.From) {
			o.End = o.Start
			if o.HasEnd && o.To <= o.From {
				o.End = o.Start.AddDays(1)
			}
		}
	}
	for _, s := range []struct {
		to   *string
		from string
	}{{&o.Title, ch.Title}, {&o.Place, ch.Place}, {&o.Note, ch.Note}, {&o.Text, ch.Text}} {
		if s.from != "" {
			*s.to = s.from
		}
	}
	return o, true
}

func (o Occurrence) overlaps(from, to Date) bool {
	return !o.Start.After(to) && !o.LastDay().Before(from)
}

// Between returns the occurrences that show on a day from from to to, both
// included, in the order of the days and hours; at most max, and true when
// there were more. A range longer than MaxRangeDays is cut to it.
func (c *Calendar) Between(from, to Date, max int) ([]Occurrence, bool) {
	if c == nil || to.Before(from) {
		return nil, false
	}
	if from.DaysTo(to) >= MaxRangeDays {
		to = from.AddDays(MaxRangeDays - 1)
	}
	if max <= 0 || max > MaxOccurrences {
		max = MaxOccurrences
	}
	var out []Occurrence
	more := false
	loc := c.Location()
	// Each event gives at most max, its first ones; past twice max the
	// first max of all are kept, which hold the first max of the whole.
	trim := func() {
		sortOccurrences(out, loc)
		if len(out) > max {
			out, more = out[:max], true
		}
	}
	for i := range c.Events {
		e := &c.Events[i]
		n := 0
		// An occurrence that started before from may still show on it.
		lo := from.AddDays(-e.span())
		e.each(lo, to, func(d Date) bool {
			if d.Before(lo) || e.skipped(d) {
				return true
			}
			if o, ok := e.occurrence(i, d, e.change(d)); ok && o.overlaps(from, to) {
				if n == max {
					more = true
					return false
				}
				out, n = append(out, o), n+1
			}
			return true
		})
		// The times moved into the range from a day outside it.
		has := e.ruleHasMany()
		for j := range e.Changes {
			ch := &e.Changes[j]
			if ch.Cancel || ch.Move.IsZero() || (!ch.Date.Before(lo) && !ch.Date.After(to)) {
				continue
			}
			if e.skipped(ch.Date) || !has(ch.Date) {
				continue
			}
			if o, ok := e.occurrence(i, ch.Date, ch); ok && o.overlaps(from, to) {
				out = append(out, o)
			}
		}
		if len(out) > 2*max {
			trim()
		}
	}
	trim()
	return out, more
}

// sortOccurrences puts out in the order of the days and hours, a day
// without hours first. An hour written in the hour skipped when the clocks
// go forward is the later hour Instant makes of it (02:30 is 03:30), so the
// order is the instants' (IMP-246). sort.SliceStable, as a generic sort of
// a struct this large is 7 KB of code.
func sortOccurrences(out []Occurrence, loc *time.Location) {
	if len(out) < 2 {
		return
	}
	lo, hi := out[0].Start, out[0].Start
	for i := range out {
		if s := out[i].Start; s.Before(lo) {
			lo = s
		} else if hi.Before(s) {
			hi = s
		}
	}
	gaps := skippedHours(loc, lo, hi)
	// An hour skipped at the end of a day moves a time written in it to the
	// next (America/Nuuk skips Saturday 23:00 to 24:00): then the days of
	// two times are not enough to order them.
	rolls := false
	for _, g := range gaps {
		rolls = rolls || g.from+2*g.length > 24*60
	}
	// Each key compared only when the ones before tie: the titles of two
	// times of one day are not compared for two days.
	sort.SliceStable(out, func(i, j int) bool {
		a, b := &out[i], &out[j]
		if !rolls {
			if c := a.Start.Compare(b.Start); c != 0 {
				return c < 0
			}
		}
		da, ma := startOf(a, gaps)
		db, mb := startOf(b, gaps)
		if c := da.Compare(db); c != 0 {
			return c < 0
		}
		if ma != mb {
			return ma < mb
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Event < b.Event
	})
}

// startOf is when o starts, a day and its minute: -1 for a day without
// hours, the later hour for one in an hour gaps skip.
func startOf(o *Occurrence, gaps map[Date]skipped) (Date, int) {
	if o.AllDay {
		return o.Start, -1
	}
	g, ok := gaps[o.Start]
	if !ok || o.From < g.from || o.From >= g.from+g.length {
		return o.Start, o.From
	}
	if m := o.From + g.length; m < 24*60 {
		return o.Start, m
	}
	return o.Start.AddDays(1), o.From + g.length - 24*60
}

// skipped is the hour the clocks skip on a day: from minute from, for
// length minutes.
type skipped struct{ from, length int }

// skippedHours are the days from lo to hi on which loc's clocks go
// forward, with the hour they skip; nil without any.
func skippedHours(loc *time.Location, lo, hi Date) map[Date]skipped {
	var out map[Date]skipped
	// From the day before: a change at midnight of lo is before its 00:00.
	t := Instant(lo.AddDays(-1), 0, loc)
	end := Instant(hi.AddDays(1), 0, loc)
	for {
		_, next := t.ZoneBounds()
		if next.IsZero() {
			return out // a zone without changes
		}
		if !next.After(t) {
			// Past its table a zone's year ends 365 days after its start
			// (time.tzset): on 31 December of a leap year the bound is t
			// itself. No zone changes on that day.
			next = t.AddDate(0, 0, 1)
		}
		if !next.Before(end) {
			return out
		}
		_, before := t.Zone()
		_, after := next.Zone()
		if after > before {
			// The clock as it read at the change, before it moved.
			wall := next.UTC().Add(time.Duration(before) * time.Second)
			if out == nil {
				out = map[Date]skipped{}
			}
			out[dateOf(wall)] = skipped{wall.Hour()*60 + wall.Minute(), (after - before) / 60}
		}
		t = next
	}
}
