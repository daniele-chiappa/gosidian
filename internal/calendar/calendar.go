// Package calendar reads the calendars of the notes (IMP-240, ADR-041): a
// ```calendar block of YAML, versioned (calendar: 1), that lists events: a
// day or days, with hours or without, and the rules that repeat them, with
// the dates and periods a rule skips and the times changed one by one. The
// YAML is the source of truth: the web UI's views and editor, the agents
// and the .ics feed read it. The dates of a repeated event are computed
// here only, so that they all see the same ones.
//
// The rules mean what iCalendar's do (RFC 5545): every is FREQ and
// INTERVAL, on is BYDAY or BYMONTHDAY, until and times are UNTIL and
// COUNT, skip is EXDATE and changes are RECURRENCE-ID. Two have no
// equivalent: pause, periods skipped, and cycle, a pattern of periods on
// and off; an export says them as dates skipped and as more rules.
package calendar

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/parser"
)

const (
	// Lang is the info string of a calendar's fence.
	Lang = "calendar"
	// NoteType is the type of a note that is one calendar.
	NoteType = "calendar"
	// Version is the format this server reads.
	Version = 1
	// MaxBytes caps a calendar's YAML.
	MaxBytes = 256 << 10
	// MaxEvents caps the events of a calendar.
	MaxEvents = 2000
	// MaxOccurrences caps the occurrences of one request.
	MaxOccurrences = 5000
	// MaxRangeDays caps the days one request spans: ten years.
	MaxRangeDays = 3660
	// maxSteps caps the periods a rule is walked through for one request,
	// a daily rule over 270 years.
	maxSteps = 100000
	// maxPattern caps a cycle's periods.
	maxPattern = 104
	// MaxSources caps the sources of a calendar (F4).
	MaxSources = 10
	// MaxSourceRows caps the rows one source brings to a request.
	MaxSourceRows = 500
)

// Date is a day of a calendar, without a zone.
type Date struct {
	Y int
	M time.Month
	D int
}

// ParseDate reads YYYY-MM-DD.
func ParseDate(s string) (Date, bool) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return Date{}, false
	}
	return dateOf(t), true
}

// DateOf is the day of t in its own zone.
func DateOf(t time.Time) Date { return dateOf(t) }

func dateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// t is the date at midnight UTC, for the arithmetic of days: UTC has no
// changes of hour, so a day is always 24 hours.
func (d Date) t() time.Time { return time.Date(d.Y, d.M, d.D, 0, 0, 0, 0, time.UTC) }

func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Y, d.M, d.D) }

// IsZero says the date is not set.
func (d Date) IsZero() bool { return d.Y == 0 && d.M == 0 && d.D == 0 }

// AddDays is the date n days later (earlier for n < 0).
func (d Date) AddDays(n int) Date { return dateOf(d.t().AddDate(0, 0, n)) }

// Weekday is the day of the week of the date.
func (d Date) Weekday() time.Weekday { return d.t().Weekday() }

// Compare is -1, 0 or +1 as d is before, on or after o.
func (d Date) Compare(o Date) int { return d.t().Compare(o.t()) }

// Before says d is before o.
func (d Date) Before(o Date) bool { return d.Compare(o) < 0 }

// After says d is after o.
func (d Date) After(o Date) bool { return d.Compare(o) > 0 }

// DaysTo is the number of days from d to o.
func (d Date) DaysTo(o Date) int { return int(o.t().Sub(d.t()) / (24 * time.Hour)) }

// weekStart is the Monday of d's week: weeks start on Monday, as WKST=MO.
func (d Date) weekStart() Date { return d.AddDays(-((int(d.Weekday()) + 6) % 7)) }

// Period is a run of days, both included.
type Period struct{ From, To Date }

// Has says d is in the period.
func (p Period) Has(d Date) bool { return !d.Before(p.From) && !d.After(p.To) }

// Unit is what a rule counts in.
type Unit string

const (
	Day   Unit = "day"
	Week  Unit = "week"
	Month Unit = "month"
	Year  Unit = "year"
)

// Nth is a weekday of a month: N 1 to 5, -1 the last, 0 every one.
type Nth struct {
	N   int
	Day time.Weekday
}

// Repeat is the rule of a repeated event.
type Repeat struct {
	Every int
	Unit  Unit
	// Weekdays: the days of a weekly rule, Monday first; for a monthly rule
	// the weekdays of the month, in Nths. Empty takes the first date's.
	Weekdays []time.Weekday
	// MonthDays: the days of a monthly rule, 1 to 31, or -1 to -31 from
	// the end of the month.
	MonthDays []int
	Nths      []Nth
	// Until is the last day a time may start on; Times the number of
	// times, the ones skipped too (as COUNT, with EXDATE).
	Until Date
	Times int
	// Cycle is a pattern of periods on and off, from the first date's.
	Cycle []bool
	Line  int
}

// Change is one time of a repeated event changed: moved to another day,
// at other hours, renamed or cancelled.
type Change struct {
	// Date is the day the rule gives for that time.
	Date   Date
	Cancel bool
	// Move is the day it starts on instead; zero keeps Date.
	Move Date
	// HasTime: From and To are the hours instead.
	HasTime     bool
	From, To    int
	HasEnd      bool
	Title       string
	Place, Note string
	Text        string
	Line        int
}

// Event is one entry of a calendar.
type Event struct {
	ID, Title   string
	Place, Note string
	Text        string
	Tags        []string
	// Start is the first day, End the last (the same for one day).
	Start, End Date
	// AllDay: no hours. Otherwise From is the minute the event starts on
	// Start and To the one it ends on End (HasEnd), 0 to 1440.
	AllDay   bool
	From, To int
	HasEnd   bool
	Repeat   *Repeat
	Skip     []Date
	Pause    []Period
	Changes  []Change
	// Remind is the event's own reminders when OwnRemind (none for
	// remind: []); otherwise it takes the calendar's.
	Remind    []Lead
	OwnRemind bool
	Line      int
}

// span is the days from an event's first day to its last.
func (e *Event) span() int { return e.Start.DaysTo(e.End) }

// Source brings the rows of a database to a calendar (F4): the notes of a
// folder, as a view lists them (from, where), on the days of a date field
// of each.
type Source struct {
	From string
	// Date is the field of a row's first day; End the field of its last,
	// included, "" for one day; Title the field of its title, "" for the
	// note's.
	Date, End, Title string
	// Where are the view's conditions, each "field op value".
	Where []string
	Line  int
}

// Valid says the source brings rows: a folder of the vault, and fields
// named as fields are.
func (s Source) Valid() bool {
	if s.From == "" || slices.Contains(strings.Split(s.From, "/"), "..") || !fieldRe.MatchString(s.Date) {
		return false
	}
	for _, f := range []string{s.End, s.Title} {
		if f != "" && !fieldRe.MatchString(f) {
			return false
		}
	}
	return true
}

// Row is a row a source brings: its note, its title and its days.
type Row struct {
	Path, Title string
	Start, End  Date
	// Movable: the reader may change its date fields (the web UI's drag);
	// DateValue and EndValue are then the fields' values as written, which
	// a move shifts and checks were not changed meanwhile.
	Movable             bool
	DateValue, EndValue string
}

// Rows gives the rows of source i of a calendar whose days touch from to
// to, at most max, with the reader's scope; more says there were more.
type Rows func(i int, s Source, from, to Date, max int) (rows []Row, more bool, err error)

// RowDays reads the days of a row from the values of its date fields:
// YYYY-MM-DD, or a time whose day starts so; an end before the start, or
// one that does not read, is the start.
func RowDays(start, end string) (Date, Date, bool) {
	day := func(v string) (Date, bool) {
		v = strings.TrimSpace(v)
		if len(v) > 10 && (v[10] == 'T' || v[10] == ' ') {
			v = v[:10]
		}
		return ParseDate(v)
	}
	s, ok := day(start)
	if !ok {
		return Date{}, Date{}, false
	}
	e, ok := day(end)
	if !ok || e.Before(s) {
		e = s
	}
	return s, e, true
}

// Calendar is a calendar as read, its short forms made full.
type Calendar struct {
	Title       string
	Description string
	// Timezone is the zone as written; Loc is it read, nil for the
	// instance's.
	Timezone string
	Loc      *time.Location
	// Remind is the reminders of the events that write none; RemindAt the
	// hour of an all-day event's ("HH:MM", "" for DefaultRemindAt).
	Remind   []Lead
	RemindAt string
	Events   []Event
	Sources  []Source
}

// Location is the zone of the calendar's hours: its own, or the instance's.
func (c *Calendar) Location() *time.Location {
	if c != nil && c.Loc != nil {
		return c.Loc
	}
	return clock.Location()
}

// Problem is something wrong with a calendar; Line is 1-based in the
// block, 0 when it is the whole block.
type Problem struct {
	Line int    `json:"line,omitempty"`
	Msg  string `json:"message"`
}

func (p Problem) String() string {
	if p.Line > 0 {
		return "line " + strconv.Itoa(p.Line) + ": " + p.Msg
	}
	return p.Msg
}

// Block is a ```calendar block of a note: Line is the 1-based line of its
// fence in the note, Src its YAML.
type Block struct {
	Line int
	Src  string
}

// Find returns the calendar blocks of a note's body.
func Find(body []byte) []Block {
	fenced := parser.FindFenced(body, Lang)
	out := make([]Block, 0, len(fenced))
	for _, b := range fenced {
		out = append(out, Block{Line: bytes.Count(body[:b.Start], []byte("\n")) + 1, Src: b.Spec})
	}
	return out
}

// WithoutID is a problem for each event without an id: a calendar link
// names an event by it to the calendars that read the link, which keep a
// time apart from another by it (the editor writes one).
func (c *Calendar) WithoutID() []Problem {
	if c == nil {
		return nil
	}
	var out []Problem
	for i := range c.Events {
		e := &c.Events[i]
		// One with reminders has the problem from Parse already.
		if e.ID == "" && len(c.leadsOf(e)) == 0 {
			out = append(out, Problem{Line: e.Line, Msg: fmt.Sprintf("the event %q has no id, which the note's calendar link needs: id: letters, digits, - and _", e.Title)})
		}
	}
	return out
}

// Links returns the targets of a calendar's [[links]], in order: the notes
// of its events and of their changes.
func Links(c *Calendar) []parser.WikiLinkRef {
	if c == nil {
		return nil
	}
	var out []parser.WikiLinkRef
	add := func(link string) {
		if strings.HasPrefix(link, "[[") {
			out = append(out, parser.WikiLinks(link)...)
		}
	}
	for _, e := range c.Events {
		add(e.Note)
		for _, ch := range e.Changes {
			add(ch.Note)
		}
	}
	return out
}

// LinksIn returns the [[links]] of every calendar in a note's body, as far
// as each one reads: the index counts them as the note's links.
func LinksIn(body []byte) []parser.WikiLinkRef {
	var out []parser.WikiLinkRef
	for _, b := range Find(body) {
		c, _ := Parse(b.Src)
		out = append(out, Links(c)...)
	}
	return out
}
