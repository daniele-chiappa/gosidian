package calendar

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ImportResult is what an import made of an .ics file.
type ImportResult struct {
	// Calendar is the calendar given with the events added, or a new one.
	Calendar *Calendar `json:"-"`
	// Added counts the events added; Already the ones the calendar had,
	// with the same title, first day and hours: an import twice adds
	// nothing the second time.
	Added   int `json:"added"`
	Already int `json:"already,omitempty"`
	// LeftOut is what the format does not say and stayed out; Changed
	// what came in otherwise than the file writes it.
	LeftOut []ImportNote `json:"left_out,omitempty"`
	Changed []ImportNote `json:"changed,omitempty"`
}

// ImportNote is one kind of thing left out or changed: Code names it for
// a translation, Detail is its particular (FREQ=HOURLY, a zone's name),
// Message says it in English; Count is how many events had it and Events
// the titles of the first ones.
type ImportNote struct {
	Code    string   `json:"code"`
	Detail  string   `json:"detail,omitempty"`
	Message string   `json:"message"`
	Count   int      `json:"count"`
	Events  []string `json:"events,omitempty"`
}

// importMessages says each note in English; %s is its detail.
var importMessages = map[string]string{
	"todo":           "to-dos (VTODO): the format has events only",
	"journal":        "journal entries (VJOURNAL): the format has events only",
	"freebusy":       "free/busy times (VFREEBUSY)",
	"component":      "components %s: the format has events only",
	"cancelled":      "events cancelled (STATUS:CANCELLED)",
	"no_start":       "events without a start that reads (DTSTART)",
	"rule":           "rules the format does not say (%s): only their first time came in",
	"more_rules":     "rules after an event's first (more than one RRULE)",
	"range":          "changes of a time and the ones after it (RANGE=THISANDFUTURE)",
	"rdate_period":   "extra times given as periods (RDATE;VALUE=PERIOD)",
	"alarm_kind":     "reminders an app does not show or sound (%s)",
	"alarm_absolute": "reminders at a date and hour of their own (TRIGGER;VALUE=DATE-TIME)",
	"alarm_end":      "reminders from the end of the event (RELATED=END)",
	"alarm_repeat":   "reminders repeated (REPEAT)",
	"alarm_after":    "reminders after the start",
	"alarm_far":      "reminders more than 4 weeks before",
	"alarm_many":     "reminders past the %s an event holds",
	"alarm_hour":     "reminders of all-day events at another hour than the calendar's, %s: the format has one (remind_at)",
	"attendees":      "participants and organizers (ATTENDEE, ORGANIZER)",
	"attachments":    "attachments (ATTACH)",
	"orphan_change":  "changes of a time of an event without a rule",
	"too_many":       "events past the %s a calendar holds",
	"invalid":        "events the calendar does not read: %s",
	"untitled":       "events without a title, named (no title)",
	"split_first":    "first times off their rule: an event of their own, the rule from its next time",
	"zone_unknown":   "hours in the zone %s, which is not known: read as the calendar's hours",
	"zone_rule":      "repeated hours of another zone (%s), at the same hour of the calendar's zone: around a change of hour they may be one hour off",
	"seconds":        "seconds of the hours dropped: the format has minutes",
	"change_apart":   "times changed in a way a change does not say (other days or no hours): cancelled, and an event of their own",
	"rdate":          "extra times (RDATE): each an event of its own",
	"duplicate_uid":  "events with the UID of another: each kept as an event of its own",
	"exceptions":     "dates skipped, changed or added past the %s an event keeps",
}

const untitled = "(no title)"

type importer struct {
	loc   *time.Location
	notes map[noteKey]*ImportNote
	order []noteKey
	zones map[string]*time.Location
	// cal is the calendar the events go to; atTaken says the hour of its
	// all-day reminders is settled (icsalarm.go).
	cal     *Calendar
	atTaken bool
}

// noteKey is a note of an import: changed says the events came in
// otherwise, else they stayed out.
type noteKey struct {
	changed      bool
	code, detail string
}

// note counts one more event for a note.
func (im *importer) note(changed bool, code, detail, title string) {
	key := noteKey{changed, code, detail}
	n := im.notes[key]
	if n == nil {
		msg := importMessages[code]
		if strings.Contains(msg, "%s") {
			msg = fmt.Sprintf(msg, detail)
		}
		n = &ImportNote{Code: code, Detail: detail, Message: msg}
		im.notes[key] = n
		im.order = append(im.order, key)
	}
	n.Count++
	if title != "" && len(n.Events) < 5 && !slices.Contains(n.Events, title) {
		n.Events = append(n.Events, title)
	}
}

func (im *importer) left(code, detail, title string)    { im.note(false, code, detail, title) }
func (im *importer) changed(code, detail, title string) { im.note(true, code, detail, title) }

// ImportICS reads an .ics file and adds its events to into, a copy of it,
// or to a new calendar when into is nil: the zone of a new one is the
// file's (X-WR-TIMEZONE, or the zone most of its events say), its title
// the file's name for it. The hours of other zones are said in the
// calendar's.
func ImportICS(data []byte, into *Calendar) (*ImportResult, error) {
	tops, err := parseICS(data)
	if err != nil {
		return nil, err
	}
	im := &importer{notes: map[noteKey]*ImportNote{}, zones: map[string]*time.Location{}}
	var events []*icsComp
	for _, top := range tops {
		if top.Name != "VCALENDAR" {
			im.left("component", top.Name, "")
			continue
		}
		for _, sub := range top.Subs {
			switch sub.Name {
			case "VEVENT":
				events = append(events, sub)
			case "VTIMEZONE":
			case "VTODO":
				im.left("todo", "", strings.TrimSpace(sub.Text("SUMMARY")))
			case "VJOURNAL":
				im.left("journal", "", strings.TrimSpace(sub.Text("SUMMARY")))
			case "VFREEBUSY":
				im.left("freebusy", "", "")
			default:
				im.left("component", sub.Name, "")
			}
		}
	}
	var cal *Calendar
	if into != nil {
		c := *into
		c.Events = slices.Clone(into.Events)
		cal = &c
	} else {
		cal = &Calendar{Title: strings.TrimSpace(tops[0].Text("X-WR-CALNAME")), Description: strings.TrimSpace(tops[0].Text("X-WR-CALDESC"))}
		if loc := fileZone(tops[0], events); loc != nil {
			cal.Timezone, cal.Loc = loc.String(), loc
		}
	}
	im.loc, im.cal = cal.Location(), cal

	masters := map[string]bool{}
	overrides := map[string][]*icsComp{}
	var order []*icsComp
	for _, ev := range events {
		uid := strings.TrimSpace(ev.Text("UID"))
		if ev.Get("RECURRENCE-ID") != nil && uid != "" {
			overrides[uid] = append(overrides[uid], ev)
			continue
		}
		if uid != "" && masters[uid] {
			im.changed("duplicate_uid", "", strings.TrimSpace(ev.Text("SUMMARY")))
		}
		masters[uid] = true
		order = append(order, ev)
	}
	var got []Event
	for _, ev := range order {
		// The times changed go to the first event of their UID.
		uid := strings.TrimSpace(ev.Text("UID"))
		ovs := overrides[uid]
		delete(overrides, uid)
		got = append(got, im.event(ev, ovs)...)
	}
	for _, ev := range events {
		uid := strings.TrimSpace(ev.Text("UID"))
		if ev.Get("RECURRENCE-ID") == nil || uid == "" || masters[uid] {
			continue
		}
		// A time changed of an event the file does not have: an event of
		// its own.
		if e, ok := im.single(ev); ok {
			got = append(got, e)
		}
	}

	res := &ImportResult{Calendar: cal}
	taken := map[string]bool{}
	have := map[eventKey]bool{}
	for _, e := range cal.Events {
		if e.ID != "" {
			taken[e.ID] = true
		}
		have[keyOf(&e)] = true
	}
	for i := range got {
		e := got[i]
		key := keyOf(&e)
		if have[key] {
			res.Already++
			continue
		}
		if len(cal.Events) >= MaxEvents {
			im.left("too_many", strconv.Itoa(MaxEvents), e.Title)
			continue
		}
		e.ID = makeID(e.Title, taken)
		if problem := check(cal, &e); problem != "" {
			delete(taken, e.ID)
			im.left("invalid", problem, e.Title)
			continue
		}
		have[key] = true
		cal.Events = append(cal.Events, e)
		res.Added++
	}
	for _, key := range im.order {
		n := im.notes[key]
		if key.changed {
			res.Changed = append(res.Changed, *n)
		} else {
			res.LeftOut = append(res.LeftOut, *n)
		}
	}
	return res, nil
}

// check reads an event back as the calendar would hold it: "" when it
// reads, else its first problem.
func check(cal *Calendar, e *Event) string {
	one := &Calendar{Timezone: cal.Timezone, Events: []Event{*e}}
	if _, problems := Parse(Write(one)); len(problems) > 0 {
		return problems[0].Msg
	}
	return ""
}

// eventKey is what makes an event imported again the same: its title and
// its times.
type eventKey struct {
	title          string
	start          Date
	allDay, hasEnd bool
	from, to       int
}

func keyOf(e *Event) eventKey {
	return eventKey{e.Title, e.Start, e.AllDay, e.HasEnd, e.From, e.To}
}

// fileZone is the zone a file says for itself, else the one most of its
// events start in; nil for none known.
func fileZone(top *icsComp, events []*icsComp) *time.Location {
	if loc, ok := zoneOf(top.Text("X-WR-TIMEZONE")); ok {
		return loc
	}
	counts := map[string]int{}
	best, most := "", 0
	for _, ev := range events {
		if p := ev.Get("DTSTART"); p != nil {
			if tz := p.Param("TZID"); tz != "" {
				counts[tz]++
				if counts[tz] > most {
					best, most = tz, counts[tz]
				}
			}
		}
	}
	loc, _ := zoneOf(best)
	return loc
}

// zone is zoneOf, once for each TZID of the file.
func (im *importer) zone(tzid string) (*time.Location, bool) {
	loc, seen := im.zones[tzid]
	if !seen {
		loc, _ = zoneOf(tzid)
		im.zones[tzid] = loc
	}
	return loc, loc != nil
}

// timeOf reads a DATE or DATE-TIME property with its TZID.
func (im *importer) timeOf(p *icsProp, title string) (icsTime, bool) {
	t, ok := parseICSTime(p.Value)
	if !ok {
		return t, false
	}
	if tz := p.Param("TZID"); tz != "" && t.HasTime && !t.UTC {
		if loc, ok := im.zone(tz); ok {
			t.Loc = loc
		} else {
			im.changed("zone_unknown", tz, title)
		}
	}
	return t, true
}

// quiet reads a DATE or DATE-TIME property again, without a note.
func (im *importer) quiet(p *icsProp) icsTime {
	t, _ := parseICSTime(p.Value)
	if tz := p.Param("TZID"); tz != "" && t.HasTime && !t.UTC {
		t.Loc, _ = im.zone(tz)
	}
	return t
}

// times reads the days and hours of a VEVENT in the calendar's zone.
func (im *importer) times(ev *icsComp, title string) (Event, icsTime, bool) {
	var e Event
	sp := ev.Get("DTSTART")
	if sp == nil {
		im.left("no_start", "", title)
		return e, icsTime{}, false
	}
	st, ok := im.timeOf(sp, title)
	if !ok {
		im.left("no_start", "", title)
		return e, st, false
	}
	if !st.HasTime {
		e.AllDay, e.Start, e.End = true, st.Date, st.Date
		if ep := ev.Get("DTEND"); ep != nil {
			if et, ok := parseICSTime(ep.Value); ok && !et.HasTime && et.Date.After(st.Date) {
				e.End = et.Date.AddDays(-1)
			}
		} else if dp := ev.Get("DURATION"); dp != nil {
			if d, ok := parseDuration(dp.Value); ok && d >= 48*time.Hour {
				e.End = st.Date.AddDays(int(d/(24*time.Hour)) - 1)
			}
		}
		return e, st, true
	}
	start := st.instant(im.loc)
	var end time.Time
	hasEnd := false
	if ep := ev.Get("DTEND"); ep != nil {
		if et, ok := im.timeOf(ep, title); ok && et.HasTime {
			end, hasEnd = et.instant(im.loc), true
			if et.Second != 0 {
				im.changed("seconds", "", title)
			}
		}
	} else if dp := ev.Get("DURATION"); dp != nil {
		if d, ok := parseDuration(dp.Value); ok {
			end, hasEnd = start.Add(d), true
		}
	}
	if st.Second != 0 {
		im.changed("seconds", "", title)
	}
	e.Start, e.From = st.in(im.loc)
	e.End, e.To = e.Start, e.From
	if hasEnd && end.After(start) {
		u := end.In(im.loc)
		e.End, e.To, e.HasEnd = dateOf(u), u.Hour()*60+u.Minute(), true
		if e.End == e.Start && e.To <= e.From {
			e.HasEnd, e.To = false, e.From
		}
	}
	return e, st, true
}

// texts reads what an event says besides its days.
func (im *importer) texts(e *Event, ev *icsComp) {
	e.Place = strings.TrimSpace(ev.Text("LOCATION"))
	e.Text = strings.TrimSpace(strings.ReplaceAll(ev.Text("DESCRIPTION"), "\r\n", "\n"))
	if u := strings.TrimSpace(ev.Text("URL")); (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !strings.ContainsAny(u, " \n") {
		e.Note = u
	}
	for _, p := range ev.All("CATEGORIES") {
		for _, t := range splitText(p.Value) {
			if t = strings.TrimSpace(t); t != "" && !slices.Contains(e.Tags, t) {
				e.Tags = append(e.Tags, t)
			}
		}
	}
}

func titleOf(ev *icsComp) string {
	t := strings.Join(strings.Fields(ev.Text("SUMMARY")), " ")
	if t == "" {
		return untitled
	}
	return t
}

// extras notes what an event has that the format does not say.
func (im *importer) extras(ev *icsComp, title string) {
	if ev.Get("ATTENDEE") != nil || ev.Get("ORGANIZER") != nil {
		im.left("attendees", "", title)
	}
	if ev.Get("ATTACH") != nil {
		im.left("attachments", "", title)
	}
}

// single reads a VEVENT as one time, without its rule.
func (im *importer) single(ev *icsComp) (Event, bool) {
	title := titleOf(ev)
	if strings.EqualFold(strings.TrimSpace(ev.Text("STATUS")), "CANCELLED") {
		im.left("cancelled", "", title)
		return Event{}, false
	}
	e, _, ok := im.times(ev, title)
	if !ok {
		return e, false
	}
	e.Title = title
	if title == untitled {
		im.changed("untitled", "", "")
	}
	im.texts(&e, ev)
	im.alarms(&e, ev, title)
	im.extras(ev, title)
	return e, true
}

// event reads a VEVENT with its rule, the dates it skips and the times
// changed: one event, or more where the format says it so.
func (im *importer) event(ev *icsComp, ovs []*icsComp) []Event {
	e, ok := im.single(ev)
	if !ok {
		return nil
	}
	title := e.Title
	start := ev.Get("DTSTART")
	rules := ev.All("RRULE")
	if len(rules) > 1 {
		im.left("more_rules", "", title)
	}
	var out []Event
	if len(rules) > 0 {
		if rp, ok := im.rule(rules[0].Value, &e, title); ok {
			e.Repeat = rp
			if st := im.quiet(start); st.HasTime && (st.UTC || (st.Loc != nil && st.Loc.String() != im.loc.String())) {
				if zoneDiffers(st, im.loc, e.Start) {
					z := "UTC"
					if st.Loc != nil {
						z = st.Loc.String()
					}
					im.changed("zone_rule", z, title)
				}
			}
			first, found := e.first()
			switch {
			case !found:
				e.Repeat = nil
			case first != e.Start:
				// RFC 5545 counts DTSTART as the first time: a time of its
				// own, then the rule from the first date it gives.
				one := e
				one.Repeat = nil
				out = append(out, one)
				span := e.span()
				e.Start, e.End = first, first.AddDays(span)
				if rp.Times > 0 {
					// DTSTART was one of the times.
					rp.Times--
				}
				if rp.Times == 1 {
					e.Repeat = nil
				}
				im.changed("split_first", "", title)
			}
		}
	}
	if e.Repeat == nil {
		if len(ovs) > 0 {
			im.left("orphan_change", "", title)
		}
		out = append(out, e)
		return append(out, im.rdates(ev, e, e.ruleHas)...)
	}
	// Each date is checked against the rule: a file's thousands of them
	// would keep the server busy, so an event keeps maxExdates.
	has := e.ruleHasMany()
	seen := 0
exdates:
	for _, p := range ev.All("EXDATE") {
		for _, v := range strings.Split(p.Value, ",") {
			if seen++; seen > maxExdates {
				im.left("exceptions", strconv.Itoa(maxExdates), title)
				break exdates
			}
			q := *p
			q.Value = v
			t, ok := im.timeOf(&q, title)
			if !ok {
				continue
			}
			d, _ := t.in(im.loc)
			if has(d) && !slices.Contains(e.Skip, d) {
				e.Skip = append(e.Skip, d)
			}
		}
	}
	slices.SortFunc(e.Skip, Date.Compare)
	var apart []Event
	for i, ov := range ovs {
		if i == maxExdates {
			im.left("exceptions", strconv.Itoa(maxExdates), title)
			break
		}
		if a, ok := im.change(&e, ov, has); ok {
			apart = append(apart, a)
		}
	}
	// sort.Slice: a generic sort of a struct this large is 20 KB of code.
	sort.Slice(e.Changes, func(i, j int) bool { return e.Changes[i].Date.Before(e.Changes[j].Date) })
	out = append(out, e)
	out = append(out, apart...)
	return append(out, im.rdates(ev, e, has)...)
}

// rdates are the extra times of an event, each an event of its own; has
// says the dates of e's rule.
func (im *importer) rdates(ev *icsComp, e Event, has func(Date) bool) []Event {
	var out []Event
	seen := 0
	for _, p := range ev.All("RDATE") {
		if strings.EqualFold(p.Param("VALUE"), "PERIOD") {
			im.left("rdate_period", "", e.Title)
			continue
		}
		for _, v := range strings.Split(p.Value, ",") {
			if seen++; seen > maxExdates {
				im.left("exceptions", strconv.Itoa(maxExdates), e.Title)
				return out
			}
			q := *p
			q.Value = v
			t, ok := im.timeOf(&q, e.Title)
			if !ok || t.HasTime == e.AllDay {
				continue
			}
			if d, _ := t.in(im.loc); (e.Repeat != nil && has(d)) || (e.Repeat == nil && d == e.Start) {
				continue // a time the event has already
			}
			one := e
			one.Repeat, one.Skip, one.Pause, one.Changes = nil, nil, nil, nil
			span := e.span()
			one.Start, one.From = t.in(im.loc)
			one.End = one.Start.AddDays(span)
			if !e.AllDay {
				one.To = e.To
				if !e.HasEnd {
					one.To = one.From
				}
			}
			out = append(out, one)
			im.changed("rdate", "", e.Title)
		}
	}
	return out
}

// zoneDiffers says a rule's hour in the zone of st falls at other hours of
// loc in a year: the two zones change hour on other days, or one does not.
func zoneDiffers(st icsTime, loc *time.Location, d Date) bool {
	from := time.Date(d.Y, d.M, d.D, 12, 0, 0, 0, time.UTC)
	src := time.UTC
	if st.Loc != nil {
		src = st.Loc
	}
	_, base := from.In(src).Zone()
	_, lbase := from.In(loc).Zone()
	for day := 0; day < 366; day += 7 {
		t := from.AddDate(0, 0, day)
		_, a := t.In(src).Zone()
		_, b := t.In(loc).Zone()
		if a-base != b-lbase {
			return true
		}
	}
	return false
}

// rule reads an RRULE as the format says it; false, with the rule noted,
// when it does not.
func (im *importer) rule(v string, e *Event, title string) (*Repeat, bool) {
	parts := map[string]string{}
	for _, kv := range strings.Split(v, ";") {
		k, val, _ := strings.Cut(kv, "=")
		if k = strings.ToUpper(strings.TrimSpace(k)); k != "" {
			parts[k] = strings.ToUpper(strings.TrimSpace(val))
		}
	}
	no := func(what string) (*Repeat, bool) {
		im.left("rule", what, title)
		return nil, false
	}
	rp := &Repeat{Every: 1}
	switch f := parts["FREQ"]; f {
	case "DAILY":
		rp.Unit = Day
	case "WEEKLY":
		rp.Unit = Week
	case "MONTHLY":
		rp.Unit = Month
	case "YEARLY":
		rp.Unit = Year
	default:
		return no("FREQ=" + f)
	}
	if iv, ok := parts["INTERVAL"]; ok {
		n, err := strconv.Atoi(iv)
		if err != nil || n < 1 || n > 1000 {
			return no("INTERVAL=" + iv)
		}
		rp.Every = n
	}
	for _, k := range []string{"BYYEARDAY", "BYWEEKNO", "RSCALE", "SKIP"} {
		if _, ok := parts[k]; ok {
			return no(k)
		}
	}
	// The hours of the rule are DTSTART's: a BYHOUR that says them again
	// changes nothing.
	for _, h := range [...]struct {
		k  string
		at int
	}{{"BYHOUR", e.From / 60}, {"BYMINUTE", e.From % 60}, {"BYSECOND", 0}} {
		if val, ok := parts[h.k]; ok && (e.AllDay || val != strconv.Itoa(h.at)) {
			return no(h.k + "=" + val)
		}
	}
	var days []string
	if s := parts["BYDAY"]; s != "" {
		days = strings.Split(s, ",")
	}
	byMonthDay, byMonth, setPos := parts["BYMONTHDAY"], parts["BYMONTH"], parts["BYSETPOS"]
	plain := func() ([]time.Weekday, bool) {
		var out []time.Weekday
		for _, d := range days {
			wd, ok := icsWeekday(d)
			if !ok {
				return nil, false
			}
			if !slices.Contains(out, wd) {
				out = append(out, wd)
			}
		}
		slices.SortFunc(out, func(a, b time.Weekday) int { return (int(a)+6)%7 - (int(b)+6)%7 })
		return out, true
	}
	switch rp.Unit {
	case Day:
		if byMonthDay != "" || byMonth != "" || setPos != "" {
			return no("BYMONTHDAY, BYMONTH or BYSETPOS in a daily rule")
		}
		if len(days) > 0 {
			wds, ok := plain()
			if !ok || rp.Every != 1 {
				return no("BYDAY=" + parts["BYDAY"] + " in a daily rule")
			}
			// Every day, on some weekdays: every week on them.
			rp.Unit, rp.Weekdays = Week, wds
		}
	case Week:
		if byMonthDay != "" || byMonth != "" || setPos != "" {
			return no("BYMONTHDAY, BYMONTH or BYSETPOS in a weekly rule")
		}
		if len(days) > 0 {
			wds, ok := plain()
			if !ok {
				return no("BYDAY=" + parts["BYDAY"])
			}
			rp.Weekdays = wds
		}
		if wk := parts["WKST"]; wk != "" && wk != "MO" && rp.Every > 1 && weeksDiffer(wk, rp.Weekdays) {
			return no("WKST=" + wk + " with BYDAY=" + parts["BYDAY"])
		}
	case Month:
		if byMonth != "" {
			return no("BYMONTH in a monthly rule")
		}
		if byMonthDay != "" && len(days) > 0 {
			return no("BYMONTHDAY with BYDAY")
		}
		for _, s := range strings.Split(byMonthDay, ",") {
			if s == "" {
				continue
			}
			n, err := strconv.Atoi(s)
			if err != nil || n == 0 || n < -31 || n > 31 {
				return no("BYMONTHDAY=" + byMonthDay)
			}
			if !slices.Contains(rp.MonthDays, n) {
				rp.MonthDays = append(rp.MonthDays, n)
			}
		}
		for _, d := range days {
			wd, ok := icsWeekday(d[max(0, len(d)-2):])
			num := d[:max(0, len(d)-2)]
			if !ok {
				return no("BYDAY=" + parts["BYDAY"])
			}
			if num == "" || num == "+" {
				rp.Weekdays = append(rp.Weekdays, wd)
				continue
			}
			n, err := strconv.Atoi(strings.TrimPrefix(num, "+"))
			if err != nil || n == 0 || n < -1 || n > 5 {
				return no("BYDAY=" + parts["BYDAY"])
			}
			rp.Nths = append(rp.Nths, Nth{N: n, Day: wd})
		}
		if setPos != "" {
			n, err := strconv.Atoi(setPos)
			if len(rp.Weekdays) != 1 || len(rp.Nths) > 0 || err != nil || n == 0 || n < -1 || n > 5 {
				return no("BYSETPOS=" + setPos)
			}
			rp.Nths, rp.Weekdays = []Nth{{N: n, Day: rp.Weekdays[0]}}, nil
		}
		if len(rp.Weekdays) > 0 && len(rp.Nths) > 0 {
			return no("BYDAY=" + parts["BYDAY"])
		}
	case Year:
		if len(days) > 0 || setPos != "" {
			return no("BYDAY or BYSETPOS in a yearly rule")
		}
		if byMonth != "" && byMonth != strconv.Itoa(int(e.Start.M)) {
			return no("BYMONTH=" + byMonth)
		}
		if byMonthDay != "" && byMonthDay != strconv.Itoa(e.Start.D) {
			return no("BYMONTHDAY=" + byMonthDay)
		}
	}
	if u := parts["UNTIL"]; u != "" {
		t, ok := parseICSTime(u)
		if !ok {
			return no("UNTIL=" + u)
		}
		if !t.HasTime {
			rp.Until = t.Date
		} else {
			// The last day a time may start on: the one of UNTIL, unless
			// its time starts after it.
			at := t.instant(im.loc)
			d := dateOf(at.In(im.loc))
			if !e.AllDay && Instant(d, e.From, im.loc).After(at) {
				d = d.AddDays(-1)
			}
			rp.Until = d
		}
		if rp.Until.Before(e.Start) {
			return nil, false
		}
	} else if c := parts["COUNT"]; c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 1 {
			return no("COUNT=" + c)
		}
		if n == 1 {
			return nil, false
		}
		rp.Times = n
	}
	return rp, true
}

// weeksDiffer says weeks from wkst put two of days in other weeks than
// weeks from Monday do.
func weeksDiffer(wkst string, days []time.Weekday) bool {
	ws, ok := icsWeekday(wkst)
	if !ok {
		return false
	}
	for _, a := range days {
		for _, b := range days {
			oa, ob := (int(a)+6)%7, (int(b)+6)%7
			pa, pb := (int(a)-int(ws)+7)%7, (int(b)-int(ws)+7)%7
			if oa < ob && pa > pb {
				return true
			}
		}
	}
	return false
}

// change reads a time changed (RECURRENCE-ID) into a change of e; one the
// format cannot say is cancelled, and comes back as an event of its own.
// has says the dates of e's rule.
func (im *importer) change(e *Event, ov *icsComp, has func(Date) bool) (Event, bool) {
	title := titleOf(ov)
	rid := ov.Get("RECURRENCE-ID")
	if strings.EqualFold(rid.Param("RANGE"), "THISANDFUTURE") {
		im.left("range", "", title)
		return Event{}, false
	}
	t, ok := im.timeOf(rid, title)
	if !ok {
		return Event{}, false
	}
	d, _ := t.in(im.loc)
	cancelled := strings.EqualFold(strings.TrimSpace(ov.Text("STATUS")), "CANCELLED")
	if !has(d) || e.skipped(d) || e.change(d) != nil {
		if cancelled {
			return Event{}, false
		}
		return im.single(ov)
	}
	if cancelled {
		e.Changes = append(e.Changes, Change{Date: d, Cancel: true})
		return Event{}, false
	}
	o, _, ok := im.times(ov, title)
	if !ok {
		return Event{}, false
	}
	night := func(x *Event) bool { return x.Start.DaysTo(x.End) == 1 && x.HasEnd && x.To <= x.From }
	same := o.AllDay == e.AllDay
	switch {
	case !same:
	case e.AllDay:
		same = o.span() == e.span()
	case e.Start == e.End || night(e):
		same = o.Start == o.End || night(&o)
	default:
		same = o.span() == e.span()
	}
	if !same {
		e.Changes = append(e.Changes, Change{Date: d, Cancel: true})
		im.changed("change_apart", "", title)
		return im.single(ov)
	}
	ch := Change{Date: d}
	if o.Start != d {
		ch.Move = o.Start
	}
	if !e.AllDay && (o.From != e.From || o.To != e.To || o.HasEnd != e.HasEnd) {
		ch.HasTime, ch.From, ch.To, ch.HasEnd = true, o.From, o.To, o.HasEnd
	}
	im.texts(&o, ov)
	if title != e.Title && title != untitled {
		ch.Title = title
	}
	if o.Place != e.Place {
		ch.Place = o.Place
	}
	if o.Note != e.Note {
		ch.Note = o.Note
	}
	if o.Text != e.Text {
		ch.Text = o.Text
	}
	if ch.Move.IsZero() && !ch.HasTime && ch.Title == "" && ch.Place == "" && ch.Note == "" && ch.Text == "" {
		return Event{}, false
	}
	e.Changes = append(e.Changes, ch)
	return Event{}, false
}

// makeID is an id from a title, as plancia-calendar's editor makes one:
// its words without accents, joined by dashes; a number after it when
// taken.
func makeID(title string, taken map[string]bool) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(title)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	base := b.String()
	if len(base) > 40 {
		base = strings.TrimRight(base[:40], "-")
	}
	if !idRe.MatchString(base) {
		base = "event"
	}
	id := base
	for n := 2; taken[id]; n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	taken[id] = true
	return id
}
