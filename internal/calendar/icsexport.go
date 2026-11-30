package calendar

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ExportOptions says how the calendars of a note go out as .ics.
type ExportOptions struct {
	// Name is the calendar's name in the client (X-WR-CALNAME).
	Name string
	// UIDSuffix ends the UID of every event, after its id and a dot: the
	// feed's own ("3f9a1c2d@gosidian"), so a note renamed keeps its UIDs.
	UIDSuffix string
	// Stamp is the DTSTAMP of the events: when the note last changed.
	Stamp time.Time
	// Rows are the rows the sources of the calendars bring: a day, or
	// days, each.
	Rows []SourceRow
}

// SourceRow is a row with the source that brought it.
type SourceRow struct {
	Source Source
	Row    Row
}

var icsFreq = map[Unit]string{Day: "DAILY", Week: "WEEKLY", Month: "MONTHLY", Year: "YEARLY"}

// ExportICS writes the calendars of a note as one iCalendar file: each
// event a VEVENT, with its rule, the dates it skips (pauses as their
// dates), its reminders as VALARMs, and a VEVENT of its own for each time
// changed (RECURRENCE-ID). A cycle is a rule for each period on, every
// length of the cycle.
func ExportICS(cals []*Calendar, opt ExportOptions) []byte {
	w := &icsWriter{}
	w.prop("BEGIN", "VCALENDAR")
	w.prop("VERSION", "2.0")
	w.prop("PRODID", "-//gosidian//calendar "+strconv.Itoa(Version)+"//EN")
	w.prop("CALSCALE", "GREGORIAN")
	w.prop("METHOD", "PUBLISH")
	if opt.Name != "" {
		w.prop("X-WR-CALNAME", escapeText(opt.Name))
	}
	stamp := opt.Stamp
	if stamp.IsZero() {
		stamp = time.Now()
	}
	dtstamp := stamp.UTC().Format("20060102T150405Z")
	xs := make([]*exporter, 0, len(cals))
	var zoned []*exporter // the first of each zone, for its VTIMEZONE
	for b, c := range cals {
		if c == nil {
			continue
		}
		x := &exporter{w: w, c: c, block: b, uidSuffix: opt.UIDSuffix, stamp: dtstamp, loc: c.Location()}
		if name := x.loc.String(); name != "UTC" && name != "Local" && name != "" {
			x.tzid = name
		}
		xs = append(xs, x)
		if x.tzid != "" && !slices.ContainsFunc(zoned, func(z *exporter) bool { return z.tzid == x.tzid }) {
			if len(zoned) == 0 {
				w.prop("X-WR-TIMEZONE", x.tzid)
			}
			zoned = append(zoned, x)
		}
	}
	w.prop("REFRESH-INTERVAL;VALUE=DURATION", "PT1H")
	w.prop("X-PUBLISHED-TTL", "PT1H")
	for _, x := range zoned {
		writeVTimezone(w, x.loc, x.tzid, stamp.Year())
	}
	for _, x := range xs {
		for i := range x.c.Events {
			x.event(i)
		}
	}
	rows := map[string]bool{}
	rx := &exporter{w: w}
	for _, sr := range opt.Rows {
		uid := rowUID(sr, opt.UIDSuffix)
		if rows[uid] {
			continue // the same row from two sources, on the same field
		}
		rows[uid] = true
		w.prop("BEGIN", "VEVENT")
		w.prop("UID", uid)
		w.prop("DTSTAMP", dtstamp)
		rx.when(sr.Row.Start, sr.Row.End, true, 0, 0, false)
		rx.texts(sr.Row.Title, "", "", "", nil)
		w.prop("END", "VEVENT")
	}
	w.prop("END", "VCALENDAR")
	return w.b.Bytes()
}

// rowUID names a row's event by its note and the field of its day: a
// source moved in the list keeps it.
func rowUID(sr SourceRow, suffix string) string {
	h := sha256.Sum256([]byte(sr.Row.Path + "\x00" + sr.Source.Date))
	uid := fmt.Sprintf("row-%x", h[:8])
	if suffix != "" {
		uid += "." + suffix
	}
	return uid
}

type exporter struct {
	w         *icsWriter
	c         *Calendar
	block     int
	uidSuffix string
	stamp     string
	loc       *time.Location
	// tzid names the zone of the hours; "" writes them in UTC.
	tzid string
}

func (x *exporter) uid(i int, e *Event, part int) string {
	base := e.ID
	if base == "" {
		h := sha256.Sum256([]byte(e.Title + "\x00" + e.Start.String()))
		base = fmt.Sprintf("e%d-%x", i+1, h[:4])
	}
	if x.block > 0 {
		base = fmt.Sprintf("b%d-%s", x.block+1, base)
	}
	if part >= 0 {
		base += "-" + strconv.Itoa(part+1)
	}
	if x.uidSuffix != "" {
		base += "." + x.uidSuffix
	}
	return base
}

func icsDate(d Date) string { return fmt.Sprintf("%04d%02d%02d", d.Y, d.M, d.D) }

// at is the property value of minute of day d, with its TZID.
func (x *exporter) at(d Date, minute int) (string, []string) {
	if minute >= 1440 {
		d, minute = d.AddDays(1), minute-1440
	}
	if x.tzid != "" {
		return fmt.Sprintf("%sT%02d%02d00", icsDate(d), minute/60, minute%60), []string{"TZID", x.tzid}
	}
	return Instant(d, minute, x.loc).UTC().Format("20060102T150405Z"), nil
}

// when writes DTSTART and DTEND of a time.
func (x *exporter) when(start, end Date, allDay bool, from, to int, hasEnd bool) {
	if allDay {
		x.w.prop("DTSTART", icsDate(start), "VALUE", "DATE")
		x.w.prop("DTEND", icsDate(end.AddDays(1)), "VALUE", "DATE")
		return
	}
	v, p := x.at(start, from)
	x.w.prop("DTSTART", v, p...)
	if hasEnd {
		v, p = x.at(end, to)
		x.w.prop("DTEND", v, p...)
	}
}

// startOf is the value of the time of a rule on day d, as RECURRENCE-ID
// and EXDATE name it.
func (x *exporter) startOf(e *Event, d Date) (string, []string) {
	if e.AllDay {
		return icsDate(d), []string{"VALUE", "DATE"}
	}
	return x.at(d, e.From)
}

func (x *exporter) texts(title, place, note, text string, tags []string) {
	x.w.prop("SUMMARY", escapeText(title))
	if place != "" {
		x.w.prop("LOCATION", escapeText(place))
	}
	if text != "" {
		x.w.prop("DESCRIPTION", escapeText(text))
	}
	if strings.HasPrefix(note, "http://") || strings.HasPrefix(note, "https://") {
		x.w.prop("URL", note, "VALUE", "URI")
	}
	if len(tags) > 0 {
		esc := make([]string, len(tags))
		for i, t := range tags {
			esc[i] = escapeText(t)
		}
		x.w.prop("CATEGORIES", strings.Join(esc, ","))
	}
}

// series is one rule of an event as a VEVENT: the event's, or one period
// of its cycle.
type series struct {
	part  int // -1: the event's own rule
	start Date
	rule  string
	skip  []Date
	moved []int // indexes of e.Changes
}

func (x *exporter) event(i int) {
	e := &x.c.Events[i]
	if e.Repeat == nil {
		x.vevent(i, e, series{part: -1, start: e.Start})
		return
	}
	rp := e.Repeat
	until := rp.Until
	// A rule with times is walked once, to its last time: a pause's dates
	// are then those of the rule as if it had none, up to it (BUG-162).
	last := lastDate
	if rp.Times > 0 && (len(rp.Cycle) > 0 || len(e.Pause) > 0) {
		last, _ = e.lastTime()
		if len(rp.Cycle) > 0 {
			// A cycle is more rules: their times would count apart.
			until = last
		}
	}
	var all []*series
	part := func(d Date) *series { return all[0] }
	if len(rp.Cycle) == 0 {
		all = []*series{{part: -1, start: e.Start, rule: x.rule(e, 1, until)}}
	} else {
		L := len(rp.Cycle)
		index := make(map[int]*series)
		for j, on := range rp.Cycle {
			if !on {
				continue
			}
			first, ok := x.firstOfPeriod(e, j, L, until)
			if !ok {
				continue
			}
			s := &series{part: j, start: first, rule: x.rule(e, L, until)}
			all = append(all, s)
			index[j] = s
		}
		if len(all) == 0 {
			return
		}
		part = func(d Date) *series { return index[e.periodOf(d)%L] }
	}
	add := func(d Date) {
		if s := part(d); s != nil && !slices.Contains(s.skip, d) {
			s.skip = append(s.skip, d)
		}
	}
	for _, d := range e.Skip {
		add(d)
	}
	for _, p := range e.Pause {
		n := 0
		to := p.To
		if to.After(last) {
			to = last
		}
		e.walk(p.From, to, 0, func(d Date) bool {
			if p.Has(d) {
				add(d)
				n++
			}
			return n < maxExdates
		})
	}
	has := e.ruleHasMany()
	for j := range e.Changes {
		ch := &e.Changes[j]
		if e.skipped(ch.Date) || !has(ch.Date) {
			continue
		}
		if ch.Cancel {
			add(ch.Date)
		} else if s := part(ch.Date); s != nil {
			s.moved = append(s.moved, j)
		}
	}
	for _, s := range all {
		slices.SortFunc(s.skip, Date.Compare)
		x.vevent(i, e, *s)
	}
}

// firstOfPeriod is the first date the rule gives in a period j, j+L, …
func (x *exporter) firstOfPeriod(e *Event, j, L int, until Date) (Date, bool) {
	var buf [31]Date
	for k := j; k < j+L*400; k += L {
		ps := e.periodStart(k)
		if !until.IsZero() && ps.After(until) {
			return Date{}, false
		}
		for _, d := range e.periodDates(k, buf[:0]) {
			if !d.Before(e.Start) && (until.IsZero() || !d.After(until)) {
				return d, true
			}
		}
	}
	return Date{}, false
}

// rule is the RRULE of e every interval periods, until the day given.
func (x *exporter) rule(e *Event, interval int, until Date) string {
	rp := e.Repeat
	parts := []string{"FREQ=" + icsFreq[rp.Unit]}
	if n := rp.Every * interval; n > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(n))
	}
	var by []string
	for _, wd := range rp.Weekdays {
		by = append(by, icsDays[wd])
	}
	for _, n := range rp.Nths {
		by = append(by, strconv.Itoa(n.N)+icsDays[n.Day])
	}
	if len(by) > 0 {
		parts = append(parts, "BYDAY="+strings.Join(by, ","))
	}
	if len(rp.MonthDays) > 0 {
		days := make([]string, len(rp.MonthDays))
		for i, d := range rp.MonthDays {
			days[i] = strconv.Itoa(d)
		}
		parts = append(parts, "BYMONTHDAY="+strings.Join(days, ","))
	}
	switch {
	case !until.IsZero() && e.AllDay:
		parts = append(parts, "UNTIL="+icsDate(until))
	case !until.IsZero():
		parts = append(parts, "UNTIL="+Instant(until, e.From, x.loc).UTC().Format("20060102T150405Z"))
	case rp.Times > 0:
		parts = append(parts, "COUNT="+strconv.Itoa(rp.Times))
	}
	if rp.Unit == Week {
		parts = append(parts, "WKST=MO")
	}
	return strings.Join(parts, ";")
}

func (x *exporter) vevent(i int, e *Event, s series) {
	w := x.w
	uid := x.uid(i, e, s.part)
	w.prop("BEGIN", "VEVENT")
	w.prop("UID", uid)
	w.prop("DTSTAMP", x.stamp)
	x.when(s.start, s.start.AddDays(e.span()), e.AllDay, e.From, e.To, e.HasEnd)
	if s.rule != "" {
		w.prop("RRULE", s.rule)
	}
	if len(s.skip) > 0 {
		vals := make([]string, len(s.skip))
		var params []string
		for j, d := range s.skip {
			vals[j], params = x.startOf(e, d)
		}
		w.prop("EXDATE", strings.Join(vals, ","), params...)
	}
	x.texts(e.Title, e.Place, e.Note, e.Text, e.Tags)
	x.alarms(e, e.Title)
	w.prop("END", "VEVENT")
	for _, j := range s.moved {
		ch := &e.Changes[j]
		o, ok := e.occurrence(i, ch.Date, ch)
		if !ok {
			continue
		}
		w.prop("BEGIN", "VEVENT")
		w.prop("UID", uid)
		w.prop("DTSTAMP", x.stamp)
		v, p := x.startOf(e, ch.Date)
		w.prop("RECURRENCE-ID", v, p...)
		x.when(o.Start, o.End, o.AllDay, o.From, o.To, o.HasEnd)
		x.texts(o.Title, o.Place, o.Note, o.Text, o.Tags)
		// An app takes a time changed as it is written, not the reminders
		// of its series: they go again.
		x.alarms(e, o.Title)
		w.prop("END", "VEVENT")
	}
}
