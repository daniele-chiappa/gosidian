package calendar

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gosidian/gosidian/internal/clock"
)

const (
	// maxText caps a calendar said in words.
	maxText = 4000
	// nextCount and nextDays bound the next times a summary lists.
	nextCount = 10
	nextDays  = 366
)

// Clock writes minutes from midnight as HH:MM.
func Clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func weekday(wd time.Weekday) string { return wd.String()[:3] }

func ordinal(n int) string {
	switch {
	case n == -1:
		return "last"
	case n%10 == 1 && n != 11:
		return strconv.Itoa(n) + "st"
	case n%10 == 2 && n != 12:
		return strconv.Itoa(n) + "nd"
	case n%10 == 3 && n != 13:
		return strconv.Itoa(n) + "rd"
	}
	return strconv.Itoa(n) + "th"
}

// plural is "week" for one, "2 weeks" for more: every week, every 2 weeks.
func plural(n int, what string) string {
	if n == 1 {
		return what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// count is "1 event", "3 events".
func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// When says the days and hours of an occurrence, or of an event's first
// time: "2026-11-24 10:00–11:30", "2026-12-03 to 2026-12-06".
func When(o Occurrence) string {
	switch {
	case o.AllDay && o.Start == o.End:
		return o.Start.String()
	case o.AllDay:
		return o.Start.String() + " to " + o.End.String()
	case !o.HasEnd:
		return o.Start.String() + " " + Clock(o.From)
	case o.Start == o.End || o.LastDay() == o.Start:
		return o.Start.String() + " " + Clock(o.From) + "–" + Clock(o.To)
	}
	return o.Start.String() + " " + Clock(o.From) + " to " + o.End.String() + " " + Clock(o.To)
}

// RuleText says a rule in words: "every 2 weeks on Mon, Thu".
func RuleText(rp *Repeat) string {
	if rp == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("every " + plural(rp.Every, string(rp.Unit)))
	var on []string
	for _, wd := range rp.Weekdays {
		on = append(on, weekday(wd))
	}
	for _, md := range rp.MonthDays {
		switch {
		case md == -1:
			on = append(on, "the last day")
		case md < 0:
			on = append(on, fmt.Sprintf("the %s day from the end", ordinal(-md)))
		default:
			on = append(on, "the "+ordinal(md))
		}
	}
	for _, n := range rp.Nths {
		on = append(on, "the "+ordinal(n.N)+" "+weekday(n.Day))
	}
	if len(on) > 0 {
		b.WriteString(" on " + strings.Join(on, ", "))
	}
	if len(rp.Cycle) > 0 {
		b.WriteString(", " + cycleText(rp))
	}
	switch {
	case !rp.Until.IsZero():
		b.WriteString(" until " + rp.Until.String())
	case rp.Times > 0:
		b.WriteString(", " + count(rp.Times, "time"))
	}
	return b.String()
}

// cycleText says a cycle: "3 weeks on and 1 off", or its pattern.
func cycleText(rp *Repeat) string {
	if on, simple := cycleRun(rp.Cycle); simple {
		return fmt.Sprintf("%s on and %d off", count(on, string(rp.Unit)), len(rp.Cycle)-on)
	}
	p := make([]string, len(rp.Cycle))
	for i, c := range rp.Cycle {
		p[i] = "off"
		if c {
			p[i] = "on"
		}
	}
	return string(rp.Unit) + "s in a cycle " + strings.Join(p, ", ")
}

// cycleRun is the run on a cycle starts with; simple says the rest is off.
func cycleRun(c []bool) (on int, simple bool) {
	for on < len(c) && c[on] {
		on++
	}
	return on, on > 0 && on < len(c) && !slices.Contains(c[on:], true)
}

// EventText says an event in words, for an agent and as the drawing's
// text alternative. Server-made text, in English.
func EventText(e *Event) string {
	var b strings.Builder
	b.WriteString(e.Title)
	if e.ID != "" {
		b.WriteString(" [" + e.ID + "]")
	}
	first := Occurrence{Start: e.Start, End: e.End, AllDay: e.AllDay, From: e.From, To: e.To, HasEnd: e.HasEnd}
	if e.Repeat == nil {
		b.WriteString(" — " + When(first))
		if e.AllDay {
			b.WriteString(" (all day)")
		}
	} else {
		b.WriteString(" — " + RuleText(e.Repeat) + ", from " + When(first))
		if e.AllDay {
			b.WriteString(" (all day)")
		}
		if len(e.Skip) > 0 {
			var s []string
			for _, d := range e.Skip {
				s = append(s, d.String())
			}
			b.WriteString("; skips " + strings.Join(s, ", "))
		}
		for _, p := range e.Pause {
			b.WriteString("; paused " + p.From.String() + " to " + p.To.String())
		}
		for _, ch := range e.Changes {
			b.WriteString("; on " + ch.Date.String() + " " + changeText(&ch))
		}
	}
	if e.OwnRemind {
		if len(e.Remind) == 0 {
			b.WriteString("; no reminders")
		} else {
			b.WriteString("; reminders " + leadsText(e.Remind))
		}
	}
	if e.Place != "" {
		b.WriteString("; at " + e.Place)
	}
	if e.Note != "" {
		b.WriteString("; note " + e.Note)
	}
	if len(e.Tags) > 0 {
		b.WriteString("; tags " + strings.Join(e.Tags, ", "))
	}
	return b.String()
}

func changeText(ch *Change) string {
	if ch.Cancel {
		return "cancelled"
	}
	var parts []string
	if !ch.Move.IsZero() {
		parts = append(parts, "moved to "+ch.Move.String())
	}
	if ch.HasTime {
		h := Clock(ch.From)
		if ch.HasEnd {
			h += "–" + Clock(ch.To)
		}
		parts = append(parts, "at "+h)
	}
	if ch.Title != "" {
		parts = append(parts, "as "+strconv.Quote(ch.Title))
	}
	if ch.Place != "" {
		parts = append(parts, "at "+ch.Place)
	}
	if ch.Note != "" || ch.Text != "" {
		parts = append(parts, "with its own note")
	}
	if len(parts) == 0 {
		return "unchanged"
	}
	return strings.Join(parts, ", ")
}

// Text says a calendar in words: its events, one per line.
func Text(c *Calendar) string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	if c.Title != "" {
		b.WriteString(c.Title + " — ")
	}
	fmt.Fprintf(&b, "calendar of %s, times in %s", count(len(c.Events), "event"), c.Location())
	if len(c.Remind) > 0 {
		b.WriteString("; reminders " + leadsText(c.Remind) + ", unless an event says otherwise")
	}
	if c.RemindAt != "" {
		b.WriteString("; all-day reminders at " + c.RemindAt)
	}
	for i := range c.Events {
		b.WriteString("\n- " + EventText(&c.Events[i]))
	}
	for i := range c.Sources {
		b.WriteString("\n- " + SourceText(&c.Sources[i]))
	}
	text := b.String()
	if len(text) > maxText {
		cut := text[:maxText]
		for !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		text = cut + "…"
	}
	return text
}

// SourceText says a source in words: rows of p/plans on due to due_end,
// title name, where status = open; due exists.
func SourceText(s *Source) string {
	t := "rows of " + s.From + " on " + s.Date
	if s.End != "" {
		t += " to " + s.End
	}
	if s.Title != "" {
		t += ", title " + s.Title
	}
	if len(s.Where) > 0 {
		t += ", where " + strings.Join(s.Where, "; ")
	}
	return t
}

// Next is one of the next times, as a summary lists it.
type Next struct {
	When  string `json:"when"`
	Title string `json:"title"`
	ID    string `json:"id,omitempty"`
}

// Summary is a calendar of a note as an agent reads it.
type Summary struct {
	Title    string    `json:"title,omitempty"`
	Line     int       `json:"line"`
	Timezone string    `json:"timezone"`
	Events   int       `json:"events"`
	Text     string    `json:"text,omitempty"`
	Next     []Next    `json:"next,omitempty"`
	Problems []Problem `json:"problems,omitempty"`
}

// Summaries says the calendars of a note's body, with their next times
// from today; nil without any.
func Summaries(body []byte) []Summary {
	blocks := Find(body)
	if len(blocks) == 0 {
		return nil
	}
	out := make([]Summary, 0, len(blocks))
	for _, b := range blocks {
		c, problems := Parse(b.Src)
		s := Summary{Line: b.Line, Problems: problems}
		if c != nil {
			s.Title, s.Events, s.Text = c.Title, len(c.Events), Text(c)
			s.Timezone = c.Location().String()
			today := DateOf(clock.Now().In(c.Location()))
			occ, _ := c.Between(today, today.AddDays(nextDays-1), nextCount)
			for _, o := range occ {
				s.Next = append(s.Next, Next{When: When(o), Title: o.Title, ID: o.ID})
			}
		}
		out = append(out, s)
	}
	return out
}
