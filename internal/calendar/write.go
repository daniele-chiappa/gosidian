package calendar

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Write is the YAML of a calendar in its full form, as plancia-calendar's
// editor writes it: the fields in a fixed order, the small mappings and
// lists on one line ({every: 2 weeks, on: [mon, thu]}), the pauses and the
// changes one to a line. An import writes a block so; the web UI's editor
// writes it again the same way.
func Write(c *Calendar) string {
	var b strings.Builder
	b.WriteString("calendar: " + strconv.Itoa(Version) + "\n")
	if c.Title != "" {
		b.WriteString("title: " + blockValue(c.Title, "") + "\n")
	}
	if c.Description != "" {
		b.WriteString("description: " + blockValue(c.Description, "") + "\n")
	}
	if c.Timezone != "" {
		b.WriteString("timezone: " + yamlScalar(c.Timezone, false) + "\n")
	}
	if len(c.Remind) > 0 {
		b.WriteString("remind: " + remindFlow(c.Remind) + "\n")
	}
	if c.RemindAt != "" {
		b.WriteString("remind_at: " + yamlScalar(c.RemindAt, false) + "\n")
	}
	if len(c.Events) == 0 {
		b.WriteString("events: []\n")
	} else {
		b.WriteString("events:\n")
		for i := range c.Events {
			writeEvent(&b, &c.Events[i])
		}
	}
	if len(c.Sources) > 0 {
		b.WriteString("sources:\n")
		for i := range c.Sources {
			writeSource(&b, &c.Sources[i])
		}
	}
	return b.String()
}

// writeSource writes a source, its conditions on one line.
func writeSource(b *strings.Builder, s *Source) {
	const in = "    "
	b.WriteString("  - from: " + yamlScalar(s.From, false) + "\n")
	for _, kv := range [][2]string{{"date", s.Date}, {"end", s.End}, {"title", s.Title}} {
		if kv[1] != "" {
			b.WriteString(in + kv[0] + ": " + yamlScalar(kv[1], false) + "\n")
		}
	}
	if len(s.Where) > 0 {
		conds := make([]string, len(s.Where))
		for i, w := range s.Where {
			conds[i] = yamlScalar(w, true)
		}
		b.WriteString(in + "where: [" + strings.Join(conds, ", ") + "]\n")
	}
}

func writeEvent(b *strings.Builder, e *Event) {
	const in = "    "
	b.WriteString("  - title: " + blockValue(e.Title, in) + "\n")
	field := func(k, v string) { b.WriteString(in + k + ": " + v + "\n") }
	if e.ID != "" {
		field("id", yamlScalar(e.ID, false))
	}
	for _, kv := range whenOf(e) {
		field(kv[0], yamlScalar(kv[1], false))
	}
	if e.Repeat != nil {
		field("repeat", repeatFlow(e.Repeat))
		if len(e.Skip) > 0 {
			days := make([]string, len(e.Skip))
			for i, d := range e.Skip {
				days[i] = d.String()
			}
			field("skip", "["+strings.Join(days, ", ")+"]")
		}
		if len(e.Pause) > 0 {
			b.WriteString(in + "pause:\n")
			for _, p := range e.Pause {
				b.WriteString(in + "  - {from: " + p.From.String() + ", to: " + p.To.String() + "}\n")
			}
		}
		if len(e.Changes) > 0 {
			b.WriteString(in + "changes:\n")
			for i := range e.Changes {
				b.WriteString(in + "  - " + changeFlow(&e.Changes[i]) + "\n")
			}
		}
	}
	if e.OwnRemind {
		field("remind", remindFlow(e.Remind))
	}
	if e.Place != "" {
		field("place", blockValue(e.Place, in))
	}
	if e.Note != "" {
		field("note", yamlScalar(e.Note, false))
	}
	if len(e.Tags) > 0 {
		tags := make([]string, len(e.Tags))
		for i, t := range e.Tags {
			tags[i] = yamlScalar(t, true)
		}
		field("tags", "["+strings.Join(tags, ", ")+"]")
	}
	if e.Text != "" {
		field("text", blockValue(e.Text, in))
	}
}

func hoursText(from, to int, hasEnd bool) string {
	if hasEnd {
		return Clock(from) + "-" + Clock(to)
	}
	return Clock(from)
}

// whenOf is the days and hours of an event in the shortest form that says
// them.
func whenOf(e *Event) [][2]string {
	if e.AllDay {
		if e.Start == e.End {
			return [][2]string{{"date", e.Start.String()}}
		}
		return [][2]string{{"from", e.Start.String()}, {"to", e.End.String()}}
	}
	pastMidnight := e.HasEnd && e.To <= e.From && e.End == e.Start.AddDays(1)
	if e.End == e.Start || pastMidnight {
		return [][2]string{{"date", e.Start.String()}, {"time", hoursText(e.From, e.To, e.HasEnd)}}
	}
	// 24:00 does not go with a day: it is the next one's 00:00.
	end, to := e.End, e.To
	if to == 1440 {
		end, to = end.AddDays(1), 0
	}
	return [][2]string{{"from", e.Start.String() + " " + Clock(e.From)}, {"to", end.String() + " " + Clock(to)}}
}

func repeatFlow(rp *Repeat) string {
	parts := []string{"every: " + plural(rp.Every, string(rp.Unit))}
	var on []string
	for _, wd := range rp.Weekdays {
		on = append(on, weekdayName(wd))
	}
	for _, md := range rp.MonthDays {
		on = append(on, strconv.Itoa(md))
	}
	for _, n := range rp.Nths {
		w := "last"
		if n.N > 0 {
			w = ordinal(n.N)
		}
		on = append(on, w+" "+weekdayName(n.Day))
	}
	if len(on) > 0 {
		parts = append(parts, "on: ["+strings.Join(on, ", ")+"]")
	}
	switch {
	case !rp.Until.IsZero():
		parts = append(parts, "until: "+rp.Until.String())
	case rp.Times > 0:
		parts = append(parts, "times: "+strconv.Itoa(rp.Times))
	}
	if len(rp.Cycle) > 0 {
		parts = append(parts, "cycle: "+cycleFlow(rp.Cycle))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// cycleFlow is {on: N, off: M} for a run on then a run off, else the list.
func cycleFlow(c []bool) string {
	if on, simple := cycleRun(c); simple {
		return fmt.Sprintf("{on: %d, off: %d}", on, len(c)-on)
	}
	items := make([]string, len(c))
	for i, v := range c {
		items[i] = "0"
		if v {
			items[i] = "1"
		}
	}
	return "[" + strings.Join(items, ", ") + "]"
}

func changeFlow(ch *Change) string {
	parts := []string{"date: " + ch.Date.String()}
	if ch.Cancel {
		return "{" + parts[0] + ", cancel: true}"
	}
	if !ch.Move.IsZero() {
		parts = append(parts, "move: "+ch.Move.String())
	}
	if ch.HasTime {
		parts = append(parts, "time: "+hoursText(ch.From, ch.To, ch.HasEnd))
	}
	for _, kv := range [][2]string{{"title", ch.Title}, {"place", ch.Place}, {"note", ch.Note}, {"text", ch.Text}} {
		if kv[1] != "" {
			parts = append(parts, kv[0]+": "+yamlScalar(kv[1], true))
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func weekdayName(wd time.Weekday) string { return strings.ToLower(weekday(wd)) }

// notString is what a plain scalar reads as other than a text, in YAML 1.2
// or 1.1: a number, a truth value, a null.
var notString = regexp.MustCompile(`^(?:[-+]?(?:[0-9][0-9_]*(?:\.[0-9_]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?|0[xX][0-9a-fA-F_]+|0o[0-7]+|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN)|~|null|Null|NULL|true|True|TRUE|false|False|FALSE|y|Y|yes|Yes|YES|n|N|no|No|NO|on|On|ON|off|Off|OFF)$`)

// yamlScalar is s as a plain scalar where it reads back as the same text,
// else double-quoted. flow is inside [ ] or { }, where , [ ] { } end it.
func yamlScalar(s string, flow bool) string {
	if plainOK(s, flow) {
		return s
	}
	return quoted(s)
}

func plainOK(s string, flow bool) bool {
	if s == "" || notString.MatchString(s) || strings.TrimSpace(s) != s {
		return false
	}
	if strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(s[0])) {
		return false
	}
	if strings.Contains(s, ": ") || strings.Contains(s, " #") || strings.HasSuffix(s, ":") {
		return false
	}
	return !(flow && strings.ContainsAny(s, ",[]{}")) && !strings.ContainsFunc(s, unsafeRune)
}

// unsafeRune is a character YAML does not keep as written: a control one,
// a byte order mark, a line or paragraph separator.
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || r == '\uFEFF' || r == '\u2028' || r == '\u2029'
}

func quoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if unsafeRune(r) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// blockValue is a text of a block mapping: a literal block (|) for one of
// more lines, indented under the key at indent, else a scalar.
func blockValue(s, indent string) string {
	if !strings.Contains(s, "\n") || !literalOK(s) {
		return yamlScalar(s, false)
	}
	chomp := "-"
	switch {
	case strings.HasSuffix(s, "\n\n"):
		chomp = "+"
	case strings.HasSuffix(s, "\n"):
		chomp = ""
	}
	body := strings.TrimSuffix(s, "\n")
	var b strings.Builder
	b.WriteString("|" + chomp)
	for _, line := range strings.Split(body, "\n") {
		b.WriteString("\n")
		if line != "" {
			b.WriteString(indent + "  " + line)
		}
	}
	return b.String()
}

// literalOK says a text of more lines can be a literal block: no control
// character but the tab, no space or tab first (it would read as the
// block's indentation), no line of spaces alone (it would be lost).
func literalOK(s string) bool {
	if s[0] == ' ' || s[0] == '\t' || s[0] == '\n' {
		return false
	}
	for _, line := range strings.Split(s, "\n") {
		if line != "" && strings.TrimSpace(line) == "" {
			return false
		}
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && unsafeRune(r) })
}
