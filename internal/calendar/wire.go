package calendar

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// Time is an occurrence as the REST API and the agents get it: an ISO day
// for a day without hours, a time with the calendar's offset otherwise.
// A row a source brings is one too, with its note in Row.
type Time struct {
	// Event is the index of the event in its block, for an editor; nil
	// for a row.
	Event *int   `json:"event,omitempty"`
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	// Start and End: YYYY-MM-DD (End the last day, included) for a day
	// without hours; RFC 3339 otherwise. End is empty for a moment, or a
	// day without hours that is one day.
	Start  string   `json:"start"`
	End    string   `json:"end,omitempty"`
	AllDay bool     `json:"all_day,omitempty"`
	Place  string   `json:"place,omitempty"`
	Link   string   `json:"link,omitempty"`
	Text   string   `json:"text,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	// Repeats says the event has a rule; ChangedFrom is the day the rule
	// gave a time moved or changed.
	Repeats     bool   `json:"repeats,omitempty"`
	ChangedFrom string `json:"changed_from,omitempty"`
	// Reminders is when its reminders go, RFC 3339, the first first.
	Reminders []string `json:"reminders,omitempty"`
	// Row is the note of a row a source brings, Source the source's index
	// in sources, Field and EndField the fields of its days; Movable says
	// the reader may change them (the web UI only).
	Row      string `json:"row,omitempty"`
	Source   *int   `json:"source,omitempty"`
	Field    string `json:"field,omitempty"`
	EndField string `json:"end_field,omitempty"`
	Movable  bool   `json:"movable,omitempty"`
	// DateValue and EndValue are a movable row's fields as written.
	DateValue string `json:"date_value,omitempty"`
	EndValue  string `json:"end_value,omitempty"`
	// At is the instant it starts, to order the times of several
	// calendars: midnight of its day in the calendar's zone for a day.
	At time.Time `json:"-"`
}

// TimeOf is the occurrence o of c as the API gives it.
func (c *Calendar) TimeOf(o Occurrence) Time {
	loc := c.Location()
	ev := o.Event
	t := Time{
		Event: &ev, ID: o.ID, Title: o.Title, AllDay: o.AllDay,
		Place: o.Place, Link: o.Note, Text: o.Text, Tags: o.Tags, Repeats: o.Repeats,
	}
	if !o.Original.IsZero() {
		t.ChangedFrom = o.Original.String()
	}
	for _, at := range c.ReminderTimes(o) {
		t.Reminders = append(t.Reminders, at.Format(time.RFC3339))
	}
	if o.AllDay {
		t.Start, t.At = o.Start.String(), Instant(o.Start, 0, loc)
		if o.End != o.Start {
			t.End = o.End.String()
		}
		return t
	}
	start := o.StartTime(loc)
	t.Start, t.At = start.Format(time.RFC3339), start
	if o.HasEnd {
		t.End = o.EndTime(loc).Format(time.RFC3339)
	}
	return t
}

// BlockTimes is one calendar of a note with its times in a range.
type BlockTimes struct {
	// Line is the 1-based line of the block's fence in the note.
	Line      int       `json:"line"`
	Title     string    `json:"title,omitempty"`
	Timezone  string    `json:"timezone"`
	Times     []Time    `json:"times"`
	Truncated bool      `json:"truncated,omitempty"`
	Problems  []Problem `json:"problems,omitempty"`
}

// RowTime is row r of source i of c as the API gives it: a day, or days,
// without hours.
func (c *Calendar) RowTime(i int, s Source, r Row) Time {
	src := i
	t := Time{
		Title: r.Title, AllDay: true, Row: r.Path, Source: &src,
		Field: s.Date, EndField: s.End, Movable: r.Movable && s.Date != "",
	}
	if t.Movable {
		t.DateValue, t.EndValue = r.DateValue, r.EndValue
	}
	t.Start, t.At = r.Start.String(), Instant(r.Start, 0, c.Location())
	if r.End != r.Start {
		t.End = r.End.String()
	}
	return t
}

// TimesOf reads one calendar's YAML and gives its times from from to to,
// at most max: its events', and the rows its sources bring when rows is
// not nil.
func TimesOf(src string, line int, from, to Date, max int, rows Rows) BlockTimes {
	c, problems := Parse(src)
	bt := BlockTimes{Line: line, Problems: problems, Times: []Time{}}
	if c == nil {
		bt.Timezone = clockZone()
		return bt
	}
	bt.Title, bt.Timezone = c.Title, c.Location().String()
	if max <= 0 || max > MaxOccurrences {
		max = MaxOccurrences
	}
	occ, more := c.Between(from, to, max)
	bt.Truncated = more
	for _, o := range occ {
		bt.Times = append(bt.Times, c.TimeOf(o))
	}
	for i, s := range c.Sources {
		if rows == nil || !s.Valid() {
			continue // no rows asked for, or a source whose problem is said already
		}
		got, more, err := rows(i, s, from, to, MaxSourceRows)
		if err != nil {
			bt.Problems = append(bt.Problems, Problem{Line: s.Line, Msg: fmt.Sprintf("the source of %s: %v", s.From, err)})
			continue
		}
		bt.Truncated = bt.Truncated || more
		for _, r := range got {
			bt.Times = append(bt.Times, c.RowTime(i, s, r))
		}
	}
	// One order, with rows or without (IMP-246): by the instant they start,
	// a day without hours first on a tie, a row among them. It is
	// Between's order, which the rows join.
	// sort.SliceStable: a generic sort of a struct this large is 20 KB of code.
	sort.SliceStable(bt.Times, func(i, j int) bool {
		a, b := &bt.Times[i], &bt.Times[j]
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		return a.AllDay && !b.AllDay
	})
	if len(bt.Times) > max {
		bt.Times, bt.Truncated = bt.Times[:max], true
	}
	slices.SortStableFunc(bt.Problems, func(a, b Problem) int { return a.Line - b.Line })
	return bt
}

// NoteTimes gives the times of every calendar of a note's body, with the
// rows of their sources when rows is not nil.
func NoteTimes(body []byte, from, to Date, max int, rows Rows) []BlockTimes {
	blocks := Find(body)
	out := make([]BlockTimes, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, TimesOf(b.Src, b.Line, from, to, max, rows))
	}
	return out
}

func clockZone() string { return (*Calendar)(nil).Location().String() }
