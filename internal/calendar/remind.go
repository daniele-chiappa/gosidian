package calendar

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The reminders of the events: a calendar says when, as leads before each
// time of an event (remind, of the calendar and of an event); a pipeline
// on: calendar says to whom and how. The server works them out from the
// same times as the views, the agents and the feed.

const (
	// MaxReminders caps the reminders of one event.
	MaxReminders = 4
	// maxLeadDays caps how long before a time a reminder goes: four weeks.
	maxLeadDays = 28
	// DefaultRemindAt is the minute of the day the reminders of the all-day
	// events go at, without remind_at: 09:00.
	DefaultRemindAt = 9 * 60
)

var leadRe = regexp.MustCompile(`^(\d{1,5})([mhdw])$`)

// Lead is how long before a time a reminder goes: N minutes, hours, days
// or weeks. N 0 is at the start: on the day, for an all-day event.
type Lead struct {
	N int
	// Unit is 'm', 'h', 'd' or 'w'; 0 at the start.
	Unit byte
}

// ParseLead reads a lead: 0, or a number with m, h, d or w (15m, 2h, 1d,
// 1w).
func ParseLead(s string) (Lead, bool) {
	s = strings.TrimSpace(s)
	if s == "0" {
		return Lead{}, true
	}
	m := leadRe.FindStringSubmatch(s)
	if m == nil {
		return Lead{}, false
	}
	n, _ := strconv.Atoi(m[1])
	if n == 0 {
		return Lead{}, true
	}
	return Lead{N: n, Unit: m[2][0]}, true
}

func (l Lead) String() string {
	if l.N == 0 {
		return "0"
	}
	return strconv.Itoa(l.N) + string(l.Unit)
}

// InDays says the lead counts days: d, w, or at the start. They are the
// only ones an all-day event takes, at remind_at; for an event with hours
// they keep its hour (1d is the day before at the same hour).
func (l Lead) InDays() bool { return l.N == 0 || l.Unit == 'd' || l.Unit == 'w' }

func (l Lead) days() int {
	switch l.Unit {
	case 'd':
		return l.N
	case 'w':
		return 7 * l.N
	}
	return 0
}

func (l Lead) minutes() int {
	switch l.Unit {
	case 'm':
		return l.N
	case 'h':
		return 60 * l.N
	}
	return 0
}

func (l Lead) tooLong() bool { return l.days() > maxLeadDays || l.minutes() > maxLeadDays*24*60 }

// key is the same for two leads that remind at the same time: 60m and 1h,
// 7d and 1w.
func (l Lead) key() int {
	if l.InDays() {
		return -l.days() - 1
	}
	return l.minutes()
}

// leadsOf is the reminders of event e: its own, or the calendar's. An
// all-day event takes those in days only.
func (c *Calendar) leadsOf(e *Event) []Lead {
	leads := c.Remind
	if e.OwnRemind {
		leads = e.Remind
	}
	if !e.AllDay {
		return leads
	}
	var out []Lead
	for _, l := range leads {
		if l.InDays() {
			out = append(out, l)
		}
	}
	return out
}

// HasReminders says an event of c has reminders, its own or the calendar's.
func (c *Calendar) HasReminders() bool {
	if c == nil {
		return false
	}
	for i := range c.Events {
		if len(c.leadsOf(&c.Events[i])) > 0 {
			return true
		}
	}
	return false
}

// remindAt is the minute of the day an all-day event's reminders go at.
func (c *Calendar) remindAt() int {
	if m, ok := parseClock(c.RemindAt); ok && m < 1440 {
		return m
	}
	return DefaultRemindAt
}

// remindTime is when lead l of o goes: for an all-day time at minute at of
// its day, less the lead's days; for a time with hours its start less the
// lead, the lead's days at the same hour.
func (o Occurrence) remindTime(l Lead, at int, loc *time.Location) time.Time {
	switch {
	case o.AllDay:
		return Instant(o.Start.AddDays(-l.days()), at, loc)
	case l.InDays():
		return Instant(o.Start.AddDays(-l.days()), o.From, loc)
	}
	return o.StartTime(loc).Add(-time.Duration(l.minutes()) * time.Minute)
}

// ReminderTimes is when the reminders of o go, the first first.
func (c *Calendar) ReminderTimes(o Occurrence) []time.Time {
	if o.Event < 0 || o.Event >= len(c.Events) {
		return nil
	}
	leads := c.leadsOf(&c.Events[o.Event])
	if len(leads) == 0 {
		return nil
	}
	loc, at := c.Location(), c.remindAt()
	out := make([]time.Time, len(leads))
	for i, l := range leads {
		out[i] = o.remindTime(l, at, loc)
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// Reminder is one reminder of a time of an event: its lead, as the event
// or the calendar writes it, and when it goes.
type Reminder struct {
	Occurrence
	Lead Lead
	At   time.Time
}

// Reminders gives the reminders that go from from, included, to to, in
// the order they go. For each lead the times are looked for in the days
// it reaches, so a lead of weeks costs no more than one of minutes.
func (c *Calendar) Reminders(from, to time.Time) []Reminder {
	if c == nil || !to.After(from) {
		return nil
	}
	loc, at := c.Location(), c.remindAt()
	var out []Reminder
	seen := map[int]bool{}
	for i := range c.Events {
		for _, l := range c.leadsOf(&c.Events[i]) {
			if seen[l.key()] {
				continue
			}
			seen[l.key()] = true
			// The days whose times this lead reminds in [from, to).
			ahead := func(t time.Time) Date {
				t = t.In(loc)
				if l.InDays() {
					return DateOf(t).AddDays(l.days())
				}
				return DateOf(t.Add(time.Duration(l.minutes()) * time.Minute))
			}
			occ, _ := c.Between(ahead(from).AddDays(-1), ahead(to).AddDays(1), MaxOccurrences)
			for _, o := range occ {
				own := c.leadsOf(&c.Events[o.Event])
				j := slices.IndexFunc(own, func(x Lead) bool { return x.key() == l.key() })
				if j < 0 {
					continue
				}
				if t := o.remindTime(l, at, loc); !t.Before(from) && t.Before(to) {
					out = append(out, Reminder{Occurrence: o, Lead: own[j], At: t})
				}
			}
		}
	}
	// sort.SliceStable: a generic sort of a struct this large is 20 KB of code.
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// leadsText says leads in words: "1d before, 15m before".
func leadsText(ls []Lead) string {
	parts := make([]string, len(ls))
	for i, l := range ls {
		parts[i] = "at the start"
		if l.N > 0 {
			parts[i] = l.String() + " before"
		}
	}
	return strings.Join(parts, ", ")
}

// remindFlow is leads as the writer writes them: one alone, or a list.
func remindFlow(ls []Lead) string {
	if len(ls) == 1 {
		return ls[0].String()
	}
	parts := make([]string, len(ls))
	for i, l := range ls {
		parts[i] = l.String()
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
