package calendar

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/gosidian/gosidian/internal/parser"
)

var (
	idRe       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	yamlLineRe = regexp.MustCompile(`line (\d+)`)
	clockRe    = regexp.MustCompile(`^(\d{1,2}):(\d{2})(?::00)?$`) // seconds, when written, are 00
	fieldRe    = regexp.MustCompile(`^[A-Za-z_][\w.-]*$`)
	everyRe    = regexp.MustCompile(`^(?:(\d+)\s*)?([a-z]+)$`)
	nthRe      = regexp.MustCompile(`^(1st|2nd|3rd|4th|5th|last)\s+([a-z]+)$`)
)

var (
	topFields    = []string{"calendar", "title", "description", "timezone", "remind", "remind_at", "events", "sources"}
	sourceFields = []string{"from", "date", "end", "title", "where"}
	eventFields  = []string{"id", "title", "date", "time", "from", "to", "repeat", "skip", "pause", "changes", "remind", "place", "note", "tags", "text"}
	repeatFields = []string{"every", "on", "until", "times", "cycle"}
	changeFields = []string{"date", "cancel", "move", "time", "title", "place", "note", "text"}
)

var weekdayNames = map[string]time.Weekday{
	"mon": time.Monday, "monday": time.Monday,
	"tue": time.Tuesday, "tuesday": time.Tuesday,
	"wed": time.Wednesday, "wednesday": time.Wednesday,
	"thu": time.Thursday, "thursday": time.Thursday,
	"fri": time.Friday, "friday": time.Friday,
	"sat": time.Saturday, "saturday": time.Saturday,
	"sun": time.Sunday, "sunday": time.Sunday,
}

var unitNames = map[string]Unit{
	"day": Day, "days": Day, "daily": Day,
	"week": Week, "weeks": Week, "weekly": Week,
	"month": Month, "months": Month, "monthly": Month,
	"year": Year, "years": Year, "yearly": Year,
}

var nthNames = map[string]int{"1st": 1, "2nd": 2, "3rd": 3, "4th": 4, "5th": 5, "last": -1}

// reader collects the problems of one calendar.
type reader struct {
	problems []Problem
	ids      map[string]int // id → line of its first use
}

func (r *reader) bad(n *yaml.Node, format string, a ...any) {
	line := 0
	if n != nil {
		line = n.Line
	}
	r.problems = append(r.problems, Problem{Line: line, Msg: fmt.Sprintf(format, a...)})
}

type pair struct{ key, val *yaml.Node }

func pairs(n *yaml.Node) []pair {
	out := make([]pair, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, pair{n.Content[i], n.Content[i+1]})
	}
	return out
}

// fields reads a mapping whose keys must be in allowed.
func (r *reader) fields(n *yaml.Node, what string, allowed []string) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	if n.Kind != yaml.MappingNode {
		r.bad(n, "%s is a mapping (key: value)", what)
		return out
	}
	for _, p := range pairs(n) {
		k := p.key.Value
		if !slices.Contains(allowed, k) {
			r.bad(p.key, "%s has no field %q (it has %s)", what, k, strings.Join(allowed, ", "))
			continue
		}
		out[k] = p.val
	}
	return out
}

func (r *reader) str(n *yaml.Node, what string) string {
	if n == nil || n.Tag == "!!null" {
		return ""
	}
	if n.Kind != yaml.ScalarNode {
		r.bad(n, "%s is a text", what)
		return ""
	}
	return strings.TrimSpace(n.Value)
}

func (r *reader) seq(n *yaml.Node, what string) []*yaml.Node {
	if n == nil || n.Tag == "!!null" {
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		r.bad(n, "%s is a list", what)
		return nil
	}
	return n.Content
}

// list reads a list, or a single value as a list of one.
func (r *reader) list(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Tag == "!!null" {
		return nil
	}
	if n.Kind == yaml.SequenceNode {
		return n.Content
	}
	return []*yaml.Node{n}
}

func (r *reader) date(n *yaml.Node, what string) (Date, bool) {
	v := r.str(n, what)
	d, ok := ParseDate(v)
	if !ok {
		r.bad(n, "%s %q is a date, YYYY-MM-DD", what, v)
	}
	return d, ok
}

func (r *reader) link(n *yaml.Node, what string) string {
	link := r.str(n, what)
	switch {
	case link == "":
	case strings.HasPrefix(link, "http://"), strings.HasPrefix(link, "https://"):
	case strings.HasPrefix(link, "[[") && strings.HasSuffix(link, "]]") && len(parser.WikiLinks(link)) == 1:
	default:
		r.bad(n, "%s %q is a [[note]] or an http(s) address", what, link)
		return ""
	}
	return link
}

// parseClock reads HH:MM as minutes from midnight; 24:00 is the end of the
// day.
func parseClock(s string) (int, bool) {
	m := clockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	if mi > 59 || h > 24 || (h == 24 && mi != 0) {
		return 0, false
	}
	return h*60 + mi, true
}

// parseHours reads "HH:MM-HH:MM" (an en dash too) or "HH:MM", a moment:
// to is then from.
func parseHours(s string) (from, to int, hasEnd, ok bool) {
	s = strings.ReplaceAll(s, "–", "-")
	a, b, cut := strings.Cut(s, "-")
	if from, ok = parseClock(a); !ok || from == 1440 {
		return 0, 0, false, false
	}
	if !cut {
		return from, from, false, true
	}
	if to, ok = parseClock(b); !ok {
		return 0, 0, false, false
	}
	return from, to, true, true
}

// parseMoment reads a date, or a date and an hour ("2026-11-27 22:00", or
// with T), or an hour alone.
func parseMoment(s string) (d Date, minute int, hasDate, hasTime, ok bool) {
	s = strings.TrimSpace(s)
	if day, ok := ParseDate(s); ok {
		return day, 0, true, false, true
	}
	if m, ok := parseClock(s); ok {
		return Date{}, m, false, true, true
	}
	ds, ts, cut := strings.Cut(s, " ")
	if !cut {
		ds, ts, cut = strings.Cut(s, "T")
	}
	if !cut {
		return Date{}, 0, false, false, false
	}
	day, dok := ParseDate(ds)
	m, tok := parseClock(strings.TrimSpace(ts))
	if !dok || !tok || m == 1440 {
		return Date{}, 0, false, false, false
	}
	return day, m, true, true, true
}

// Parse reads a calendar's YAML. The calendar comes back as far as it
// reads, with what is wrong in it; nil when it does not read at all.
func Parse(src string) (*Calendar, []Problem) {
	if len(src) > MaxBytes {
		return nil, []Problem{{Msg: fmt.Sprintf("the calendar is %d bytes, at most %d", len(src), MaxBytes)}}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		line := 0
		if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		return nil, []Problem{{Line: line, Msg: "not valid YAML: " + strings.TrimPrefix(err.Error(), "yaml: ")}}
	}
	c := &Calendar{}
	if len(doc.Content) == 0 {
		return c, nil // an empty calendar, as a new note starts
	}
	root := doc.Content[0]
	r := &reader{ids: map[string]int{}}
	if root.Kind != yaml.MappingNode {
		r.bad(root, "a calendar is a mapping: calendar: 1, then events")
		return nil, r.problems
	}
	top := r.fields(root, "the calendar", topFields)
	if v := top["calendar"]; v != nil {
		n, err := strconv.Atoi(v.Value)
		if err != nil || n != Version {
			r.bad(v, "calendar: %s is a format this server does not read (it reads %d)", v.Value, Version)
			return nil, r.problems
		}
	}
	c.Title = r.str(top["title"], "title")
	c.Description = r.str(top["description"], "description")
	if tz := top["timezone"]; tz != nil {
		c.Timezone = r.str(tz, "timezone")
		if c.Timezone != "" {
			loc, err := time.LoadLocation(c.Timezone)
			if err != nil || c.Timezone == "Local" {
				r.bad(tz, "timezone %q is not a zone of the IANA database, as Europe/Rome", c.Timezone)
			} else {
				c.Loc = loc
			}
		}
	}
	if n := top["remind"]; n != nil && n.Tag != "!!null" {
		c.Remind = r.reminders(n)
	}
	if n := top["remind_at"]; n != nil && n.Tag != "!!null" {
		v := r.str(n, "remind_at")
		if m, ok := parseClock(v); !ok || m == 1440 {
			r.bad(n, "remind_at %q is an hour, HH:MM", v)
		} else {
			c.RemindAt = Clock(m)
		}
	}
	events := r.seq(top["events"], "events")
	if len(events) > MaxEvents {
		r.bad(top["events"], "the calendar has %d events, at most %d", len(events), MaxEvents)
		events = events[:MaxEvents]
	}
	for _, en := range events {
		if e, ok := r.event(en); ok {
			c.Events = append(c.Events, e)
		}
	}
	for i := range c.Events {
		e := &c.Events[i]
		r.checkRule(e)
		if e.ID == "" && len(c.leadsOf(e)) > 0 {
			r.problems = append(r.problems, Problem{Line: e.Line, Msg: fmt.Sprintf(
				"the event %q has reminders and no id, which they need: id: letters, digits, - and _", e.Title)})
		}
	}
	sources := r.seq(top["sources"], "sources")
	if len(sources) > MaxSources {
		r.bad(top["sources"], "the calendar has %d sources, at most %d", len(sources), MaxSources)
		sources = sources[:MaxSources]
	}
	for _, sn := range sources {
		if s, ok := r.source(sn); ok {
			c.Sources = append(c.Sources, s)
		}
	}
	// In the order of the lines, the whole block's first.
	slices.SortStableFunc(r.problems, func(a, b Problem) int { return a.Line - b.Line })
	return c, r.problems
}

// source reads one source, kept as written even when wrong, so that a
// save does not lose it (Valid says whether it brings rows); false only
// when it is not a mapping.
func (r *reader) source(n *yaml.Node) (Source, bool) {
	s := Source{Line: n.Line}
	f := r.fields(n, "a source", sourceFields)
	if n.Kind != yaml.MappingNode {
		return s, false
	}
	s.From = strings.Trim(r.str(f["from"], "from"), "/")
	if s.From == "" {
		r.bad(n, "a source has from: the folder of its rows, as a view's")
	} else if slices.Contains(strings.Split(s.From, "/"), "..") {
		r.bad(f["from"], "from %q is a folder of the vault, without ..", s.From)
	}
	field := func(k string) string {
		v := r.str(f[k], k)
		if v != "" && !fieldRe.MatchString(v) {
			r.bad(f[k], "%s %q is the name of a field: letters, digits, _, - and .", k, v)
		}
		return v
	}
	s.Date, s.End, s.Title = field("date"), field("end"), field("title")
	if s.Date == "" {
		r.bad(n, "a source has date: the field of its rows' first day")
	}
	for _, w := range r.seq(f["where"], "where") {
		if w.Kind != yaml.ScalarNode || strings.TrimSpace(w.Value) == "" {
			r.bad(w, "a condition of where is a text: \"field op value\", as \"status in [open, in-progress]\"")
			continue
		}
		s.Where = append(s.Where, strings.TrimSpace(w.Value))
	}
	return s, true
}

// event reads one event; false when it has nothing to place it on a day.
func (r *reader) event(n *yaml.Node) (Event, bool) {
	e := Event{Line: n.Line}
	f := r.fields(n, "an event", eventFields)
	if n.Kind != yaml.MappingNode {
		return e, false
	}
	e.Title = r.str(f["title"], "title")
	if e.Title == "" {
		r.bad(n, "an event has a title")
	}
	if idn := f["id"]; idn != nil {
		e.ID = r.str(idn, "id")
		switch first, dup := r.ids[e.ID]; {
		case !idRe.MatchString(e.ID):
			r.bad(idn, "id %q is letters, digits, - and _ (at most 64)", e.ID)
		case dup:
			r.bad(idn, "id %q is used twice (first at line %d)", e.ID, first)
		default:
			r.ids[e.ID] = idn.Line
		}
	}
	e.Place = r.str(f["place"], "place")
	e.Note = r.link(f["note"], "note")
	e.Text = r.str(f["text"], "text")
	for _, t := range r.list(f["tags"]) {
		if v := r.str(t, "a tag"); v != "" {
			e.Tags = append(e.Tags, v)
		}
	}
	if !r.when(&e, n, f) {
		return e, false
	}
	if rn := f["repeat"]; rn != nil && rn.Tag != "!!null" {
		e.Repeat = r.repeat(&e, rn)
	}
	for _, s := range r.list(f["skip"]) {
		if d, ok := r.date(s, "skip"); ok {
			e.Skip = append(e.Skip, d)
		}
	}
	for _, p := range r.seq(f["pause"], "pause") {
		pf := r.fields(p, "a pause", []string{"from", "to"})
		from, ok1 := r.date(pf["from"], "a pause's from")
		to, ok2 := r.date(pf["to"], "a pause's to")
		switch {
		case !ok1 || !ok2:
		case to.Before(from):
			r.bad(p, "the pause ends (%s) before it starts (%s)", to, from)
		default:
			e.Pause = append(e.Pause, Period{From: from, To: to})
		}
	}
	for _, cn := range r.seq(f["changes"], "changes") {
		if ch, ok := r.change(&e, cn); ok {
			e.Changes = append(e.Changes, ch)
		}
	}
	if e.Repeat == nil && (len(e.Skip) > 0 || len(e.Pause) > 0 || len(e.Changes) > 0) {
		r.bad(n, "skip, pause and changes are for an event that repeats: this one has no repeat")
		e.Skip, e.Pause, e.Changes = nil, nil, nil
	}
	if rn := f["remind"]; rn != nil && rn.Tag != "!!null" {
		e.Remind, e.OwnRemind = r.reminders(rn), true
		if e.AllDay {
			kept := e.Remind[:0]
			for _, l := range e.Remind {
				if l.InDays() {
					kept = append(kept, l)
				} else {
					r.bad(rn, "the event is all day: its reminders are in days (0, 1d, 1w), at remind_at; %s is not", l)
				}
			}
			e.Remind = kept
		}
	}
	return e, true
}

// reminders reads remind: a lead, or a list of them; the same one twice
// counts once.
func (r *reader) reminders(n *yaml.Node) []Lead {
	out := []Lead{}
	seen := map[int]bool{}
	for _, it := range r.list(n) {
		v := r.str(it, "remind")
		l, ok := ParseLead(v)
		switch {
		case !ok:
			if it.Kind == yaml.ScalarNode {
				r.bad(it, "remind %q is a time before: 0 (at the start), or a number with m, h, d or w, as 15m, 2h, 1d, 1w", v)
			}
		case l.tooLong():
			r.bad(it, "remind %s is more than 4 weeks before", l)
		case !seen[l.key()]:
			seen[l.key()] = true
			out = append(out, l)
		}
	}
	if len(out) > MaxReminders {
		r.bad(n, "remind has %d reminders, at most %d", len(out), MaxReminders)
		out = out[:MaxReminders]
	}
	return out
}

// when reads the days and hours of an event: date with time, or from and
// to.
func (r *reader) when(e *Event, n *yaml.Node, f map[string]*yaml.Node) bool {
	dn, tn, fn, ton := f["date"], f["time"], f["from"], f["to"]
	switch {
	case dn != nil && (fn != nil || ton != nil):
		r.bad(n, "an event has date (with time) or from and to, not both")
		return false
	case dn != nil:
		d, ok := r.date(dn, "date")
		if !ok {
			return false
		}
		e.Start, e.End, e.AllDay = d, d, true
		if tn != nil {
			v := r.str(tn, "time")
			from, to, hasEnd, ok := parseHours(v)
			if !ok {
				r.bad(tn, "time %q is HH:MM-HH:MM, or HH:MM for a moment", v)
				return true
			}
			e.AllDay, e.From, e.To, e.HasEnd = false, from, to, hasEnd
			if hasEnd && to <= from {
				e.End = d.AddDays(1) // past midnight
			}
		}
		return true
	case fn != nil:
		if tn != nil {
			r.bad(tn, "time goes with date; with from and to the hours are in them (2026-11-27 22:00)")
		}
		fv := r.str(fn, "from")
		day, minute, _, hasTime, ok := parseMoment(fv)
		if !ok || day.IsZero() {
			r.bad(fn, "from %q is a date (YYYY-MM-DD) or a date and an hour (YYYY-MM-DD HH:MM)", fv)
			return false
		}
		e.Start, e.End = day, day
		if !hasTime {
			e.AllDay = true
			if ton == nil {
				return true
			}
			to, ok := r.date(ton, "to")
			if !ok {
				return true
			}
			if to.Before(day) {
				r.bad(ton, "to (%s) is before from (%s)", to, day)
				return true
			}
			e.End = to
			return true
		}
		e.From, e.To = minute, minute
		if ton == nil {
			return true
		}
		tv := r.str(ton, "to")
		tday, tmin, tHasDate, tHasTime, ok := parseMoment(tv)
		switch {
		case !ok || !tHasTime:
			r.bad(ton, "to %q is an hour (HH:MM) or a date and an hour, as from is", tv)
		case !tHasDate:
			e.To, e.HasEnd = tmin, true
			if tmin <= minute {
				e.End = day.AddDays(1)
			}
		case tday.Before(day) || (tday == day && tmin < minute):
			r.bad(ton, "to (%s) is before from (%s)", tv, fv)
		default:
			e.End, e.To, e.HasEnd = tday, tmin, true
		}
		return true
	case ton != nil:
		r.bad(ton, "to goes with from")
		return false
	default:
		r.bad(n, "an event has a date (YYYY-MM-DD), or from and to")
		return false
	}
}

// repeat reads a rule: a mapping, or its every alone ("2 weeks").
func (r *reader) repeat(e *Event, n *yaml.Node) *Repeat {
	rp := &Repeat{Every: 1, Line: n.Line}
	var f map[string]*yaml.Node
	if n.Kind == yaml.ScalarNode {
		f = map[string]*yaml.Node{"every": n}
	} else {
		f = r.fields(n, "repeat", repeatFields)
	}
	en := f["every"]
	if en == nil {
		r.bad(n, "repeat has every: day, week, month or year, with a number before for more (2 weeks)")
		return nil
	}
	v := strings.ToLower(r.str(en, "every"))
	m := everyRe.FindStringSubmatch(strings.TrimPrefix(v, "every "))
	unit, ok := Unit(""), false
	if m != nil {
		unit, ok = unitNames[m[2]]
	}
	if !ok {
		r.bad(en, "every %q is day, week, month or year, with a number before for more (2 weeks)", v)
		return nil
	}
	rp.Unit = unit
	if m[1] != "" {
		k, err := strconv.Atoi(m[1])
		if err != nil || k < 1 || k > 1000 {
			r.bad(en, "every %q: the number is 1 to 1000", v)
			return nil
		}
		rp.Every = k
	}
	if on := f["on"]; on != nil && on.Tag != "!!null" {
		r.on(rp, on)
	}
	un, tn := f["until"], f["times"]
	if un != nil && tn != nil {
		r.bad(n, "repeat has until or times, not both")
	}
	if un != nil {
		if d, ok := r.date(un, "until"); ok {
			if d.Before(e.Start) {
				r.bad(un, "until (%s) is before the first date (%s)", d, e.Start)
			} else {
				rp.Until = d
			}
		}
	}
	if tn != nil && un == nil {
		k, err := strconv.Atoi(r.str(tn, "times"))
		if err != nil || k < 1 {
			r.bad(tn, "times is a number of times, 1 or more")
		} else {
			rp.Times = k
		}
	}
	if cn := f["cycle"]; cn != nil && cn.Tag != "!!null" {
		r.cycle(rp, cn)
	}
	return rp
}

func (r *reader) on(rp *Repeat, n *yaml.Node) {
	for _, it := range r.list(n) {
		v := strings.ToLower(r.str(it, "on"))
		if v == "" {
			continue
		}
		if wd, ok := weekdayNames[v]; ok {
			if rp.Unit != Week && rp.Unit != Month {
				r.bad(it, "on %q: a rule of every %s repeats on the first date's day; weekdays are for weeks and months", v, rp.Unit)
				continue
			}
			if !slices.Contains(rp.Weekdays, wd) {
				rp.Weekdays = append(rp.Weekdays, wd)
			}
			continue
		}
		if rp.Unit == Week {
			r.bad(it, "on %q: a weekly rule takes weekdays (mon, tue, …)", v)
			continue
		}
		if rp.Unit != Month {
			r.bad(it, "on %q: a rule of every %s repeats on the first date's day, without on", v, rp.Unit)
			continue
		}
		if k, err := strconv.Atoi(v); err == nil {
			if k == 0 || k < -31 || k > 31 {
				r.bad(it, "on %d: a day of the month is 1 to 31, or -1 to -31 from its end", k)
				continue
			}
			if !slices.Contains(rp.MonthDays, k) {
				rp.MonthDays = append(rp.MonthDays, k)
			}
			continue
		}
		m := nthRe.FindStringSubmatch(v)
		if m != nil {
			if wd, ok := weekdayNames[m[2]]; ok {
				nth := Nth{N: nthNames[m[1]], Day: wd}
				if !slices.Contains(rp.Nths, nth) {
					rp.Nths = append(rp.Nths, nth)
				}
				continue
			}
		}
		r.bad(it, "on %q: in a month, a day (15, -1 for the last), a weekday (mon) or one of its weeks (2nd tue, last fri)", v)
	}
	if len(rp.Nths) > 0 && len(rp.Weekdays) > 0 {
		r.bad(n, "on: a month's weekdays (mon) and its Nth weekdays (2nd tue) do not go together")
	}
	if len(rp.MonthDays) > 0 && (len(rp.Nths) > 0 || len(rp.Weekdays) > 0) {
		r.bad(n, "on: a month's days (15) and its weekdays do not go together")
	}
	slices.SortFunc(rp.Weekdays, func(a, b time.Weekday) int { return (int(a)+6)%7 - (int(b)+6)%7 })
}

// cycle reads {on: N, off: M} or a list of 1 and 0 (or true and false).
func (r *reader) cycle(rp *Repeat, n *yaml.Node) {
	if rp.Every != 1 {
		r.bad(n, "cycle counts the %ss one by one: it goes with every: %s, not every: %d %ss", rp.Unit, rp.Unit, rp.Every, rp.Unit)
		return
	}
	var pattern []bool
	switch n.Kind {
	case yaml.MappingNode:
		f := r.fields(n, "cycle", []string{"on", "off"})
		on, err1 := strconv.Atoi(r.str(f["on"], "cycle's on"))
		off, err2 := strconv.Atoi(r.str(f["off"], "cycle's off"))
		if err1 != nil || err2 != nil || on < 1 || off < 1 || on+off > maxPattern {
			r.bad(n, "cycle is {on: N, off: M}, with N and M 1 or more and at most %d together", maxPattern)
			return
		}
		for i := 0; i < on+off; i++ {
			pattern = append(pattern, i < on)
		}
	case yaml.SequenceNode:
		for _, it := range n.Content {
			switch strings.ToLower(r.str(it, "a cycle's period")) {
			case "1", "true", "yes", "on":
				pattern = append(pattern, true)
			case "0", "false", "no", "off":
				pattern = append(pattern, false)
			default:
				r.bad(it, "a cycle's period is 1 (on) or 0 (off)")
				return
			}
		}
		if len(pattern) < 2 || len(pattern) > maxPattern || !slices.Contains(pattern, true) {
			r.bad(n, "a cycle has 2 to %d periods, one of them on (1)", maxPattern)
			return
		}
	default:
		r.bad(n, "cycle is {on: N, off: M} or a list of 1 and 0")
		return
	}
	rp.Cycle = pattern
}

func (r *reader) change(e *Event, n *yaml.Node) (Change, bool) {
	ch := Change{Line: n.Line}
	f := r.fields(n, "a change", changeFields)
	if n.Kind != yaml.MappingNode {
		return ch, false
	}
	d, ok := r.date(f["date"], "a change's date")
	if !ok {
		return ch, false
	}
	ch.Date = d
	if cn := f["cancel"]; cn != nil {
		switch strings.ToLower(r.str(cn, "cancel")) {
		case "true", "yes":
			ch.Cancel = true
		case "false", "no", "":
		default:
			r.bad(cn, "cancel is true or false")
		}
	}
	if mn := f["move"]; mn != nil {
		if md, ok := r.date(mn, "move"); ok {
			ch.Move = md
		}
	}
	if tn := f["time"]; tn != nil {
		v := r.str(tn, "time")
		from, to, hasEnd, ok := parseHours(v)
		switch {
		case !ok:
			r.bad(tn, "time %q is HH:MM-HH:MM, or HH:MM for a moment", v)
		case e.AllDay:
			r.bad(tn, "time changes the hours of an event with hours: this one is all day")
		default:
			ch.HasTime, ch.From, ch.To, ch.HasEnd = true, from, to, hasEnd
		}
	}
	ch.Title = r.str(f["title"], "title")
	ch.Place = r.str(f["place"], "place")
	ch.Note = r.link(f["note"], "note")
	ch.Text = r.str(f["text"], "text")
	if ch.Cancel && (!ch.Move.IsZero() || ch.HasTime || ch.Title != "" || ch.Place != "" || ch.Note != "" || ch.Text != "") {
		r.bad(n, "a change that cancels a time changes nothing else")
	}
	return ch, true
}

// checkRule checks what only the rule's dates tell: that the first date is
// one of them, and that the dates skipped and changed are.
func (r *reader) checkRule(e *Event) {
	rp := e.Repeat
	if rp == nil {
		return
	}
	first, ok := e.first()
	if !ok {
		r.problems = append(r.problems, Problem{Line: rp.Line, Msg: fmt.Sprintf("the rule gives no date from %s on", e.Start)})
		return
	}
	if first != e.Start {
		r.problems = append(r.problems, Problem{Line: rp.Line, Msg: fmt.Sprintf(
			"the first date, %s (%s), is not a date of the rule: the first time is %s; make the event's date %s",
			e.Start, e.Start.Weekday().String()[:3], first, first)})
	}
	has := e.ruleHasMany()
	for _, d := range e.Skip {
		if !has(d) {
			r.problems = append(r.problems, Problem{Line: e.Line, Msg: fmt.Sprintf("skip %s is not a date of the rule", d)})
		}
	}
	seen := map[Date]int{}
	for _, ch := range e.Changes {
		if line, dup := seen[ch.Date]; dup {
			r.problems = append(r.problems, Problem{Line: ch.Line, Msg: fmt.Sprintf("the time of %s is changed twice (first at line %d)", ch.Date, line)})
			continue
		}
		seen[ch.Date] = ch.Line
		if !has(ch.Date) || e.skipped(ch.Date) {
			r.problems = append(r.problems, Problem{Line: ch.Line, Msg: fmt.Sprintf("the change of %s: the rule has no time on %s", ch.Date, ch.Date)})
		}
	}
}
