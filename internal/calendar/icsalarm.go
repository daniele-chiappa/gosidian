package calendar

import (
	"strconv"
	"strings"
)

// The reminders in .ics (IMP-240's reminders, P2): an event's leads go out
// as VALARMs to show, and the VALARMs of a file an app shows or sounds
// before an event's start come in as its leads.
//
// A lead in days is a duration in days, which RFC 5545 counts in the
// calendar's days (-P1D is the day before at the same hour, across a change
// of hour too), one in minutes or hours a duration in hours, which it
// counts exactly. An all-day event's reminders go at remind_at from the
// midnight its day starts at: -PT15H is the day before at 09:00, as Apple's
// calendars write it.

// alarms writes the reminders of e, a time titled title, as VALARMs.
func (x *exporter) alarms(e *Event, title string) {
	leads := x.c.leadsOf(e)
	if len(leads) == 0 {
		return
	}
	at := x.c.remindAt()
	for _, l := range leads {
		x.w.prop("BEGIN", "VALARM")
		x.w.prop("ACTION", "DISPLAY")
		x.w.prop("DESCRIPTION", escapeText(title))
		x.w.prop("TRIGGER", triggerOf(l, e.AllDay, at))
		x.w.prop("END", "VALARM")
	}
}

// triggerOf is the TRIGGER of lead l of an event, all day or not, whose
// all-day reminders go at minute at of their day.
func triggerOf(l Lead, allDay bool, at int) string {
	switch {
	case allDay:
		return offsetDuration(at - l.days()*1440)
	case l.Unit == 'w':
		return "-P" + strconv.Itoa(l.N) + "W"
	case l.Unit == 'd':
		return "-P" + strconv.Itoa(l.N) + "D"
	case l.N == 0:
		return "PT0S"
	}
	return "-PT" + hoursMinutes(l.minutes())
}

// hoursMinutes writes m minutes as the hours and minutes of a duration:
// 1H30M, 2H, 15M.
func hoursMinutes(m int) string {
	s := ""
	if m >= 60 {
		s += strconv.Itoa(m/60) + "H"
	}
	if m%60 > 0 {
		s += strconv.Itoa(m%60) + "M"
	}
	return s
}

// offsetDuration writes m minutes from a day's midnight as a duration: its
// whole days, then its hours and minutes.
func offsetDuration(m int) string {
	if m == 0 {
		return "PT0S"
	}
	s := "P"
	if m < 0 {
		s, m = "-P", -m
	}
	if d := m / 1440; d > 0 {
		s += strconv.Itoa(d) + "D"
	}
	if r := m % 1440; r > 0 {
		s += "T" + hoursMinutes(r)
	}
	return s
}

// alarms reads the VALARMs of a VEVENT as the reminders of e: those an app
// shows or sounds, before its start, at most MaxReminders and 4 weeks
// before; the others stay out, each said by its code. A VEVENT without
// one leaves e with the calendar's.
func (im *importer) alarms(e *Event, ev *icsComp, title string) {
	var leads []Lead
	seen := map[int]bool{}
	for _, a := range ev.Subs {
		if a.Name != "VALARM" {
			continue
		}
		action := strings.ToUpper(strings.TrimSpace(a.Text("ACTION")))
		trig := a.Get("TRIGGER")
		switch {
		case action == "NONE" || trig == nil:
			// Apple's place for no reminder, or none that reads.
			continue
		case action != "DISPLAY" && action != "AUDIO":
			im.left("alarm_kind", "ACTION:"+action, title)
			continue
		case strings.EqualFold(trig.Param("VALUE"), "DATE-TIME"):
			im.left("alarm_absolute", "", title)
			continue
		case strings.EqualFold(trig.Param("RELATED"), "END"):
			im.left("alarm_end", "", title)
			continue
		}
		if n, _ := strconv.Atoi(strings.TrimSpace(a.Text("REPEAT"))); n > 0 {
			im.left("alarm_repeat", "", title)
			continue
		}
		neg, days, secs, ok := durationParts(trig.Value)
		if !ok {
			continue
		}
		l, code, detail := im.leadOf(e, neg, days, secs)
		if code != "" {
			im.left(code, detail, title)
			continue
		}
		if seen[l.key()] {
			continue
		}
		if len(leads) == MaxReminders {
			im.left("alarm_many", strconv.Itoa(MaxReminders), title)
			break
		}
		seen[l.key()] = true
		leads = append(leads, l)
	}
	if len(leads) > 0 {
		e.Remind, e.OwnRemind = leads, true
	}
}

// leadOf is the lead of a trigger of e, its days and seconds apart, or the
// code of why it stays out with its detail.
func (im *importer) leadOf(e *Event, neg bool, days, secs int) (Lead, string, string) {
	mins := days*1440 + secs/60
	var l Lead
	switch {
	case e.AllDay:
		t := mins
		if neg {
			t = -t
		}
		at := ((t % 1440) + 1440) % 1440
		n := (at - t) / 1440
		if n < 0 {
			return l, "alarm_after", ""
		}
		if l = daysLead(n); l.tooLong() {
			return l, "alarm_far", ""
		}
		if !im.takeRemindAt(at) {
			return l, "alarm_hour", Clock(im.cal.remindAt())
		}
		return l, "", ""
	case !neg && mins > 0:
		return l, "alarm_after", ""
	case days > 0 && secs < 60:
		l = daysLead(days)
	case mins%60 == 0 && mins > 0:
		l = Lead{N: mins / 60, Unit: 'h'}
	case mins > 0:
		l = Lead{N: mins, Unit: 'm'}
	}
	if l.tooLong() {
		return l, "alarm_far", ""
	}
	return l, "", ""
}

func daysLead(n int) Lead {
	switch {
	case n == 0:
		return Lead{}
	case n%7 == 0:
		return Lead{N: n / 7, Unit: 'w'}
	}
	return Lead{N: n, Unit: 'd'}
}

// takeRemindAt says the all-day reminders of the calendar go at minute at:
// the hour it has, or, when it has none and no all-day event of its own
// reminds, the hour of the file's first all-day reminder, which becomes its
// remind_at. One at another hour stays out: the format has one.
func (im *importer) takeRemindAt(at int) bool {
	c := im.cal
	if at == c.remindAt() {
		im.atTaken = true
		return true
	}
	if im.atTaken || c.RemindAt != "" {
		return false
	}
	for i := range c.Events {
		if c.Events[i].AllDay && len(c.leadsOf(&c.Events[i])) > 0 {
			return false
		}
	}
	c.RemindAt, im.atTaken = Clock(at), true
	return true
}
