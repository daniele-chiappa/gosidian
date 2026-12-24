package calendar

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The lines of iCalendar (RFC 5545 §3.1): the reader and the writer of
// the .ics files an import reads and a feed gives. Only what the format of
// the calendars says goes through: the meaning of the rules is this
// package's (expand.go), not a library's.

const (
	// MaxICSBytes caps an .ics file read.
	MaxICSBytes = 10 << 20
	// maxICSComponents caps the components of a file, maxICSDepth their
	// nesting.
	maxICSComponents = 50000
	maxICSDepth      = 8
)

// icsProp is one content line: NAME;PARAM=VALUE,VALUE:VALUE.
type icsProp struct {
	Name   string
	Params map[string][]string
	// Value is as written, with its escapes.
	Value string
}

// Param is the first value of a parameter, "" when it is not there.
func (p *icsProp) Param(name string) string {
	if v := p.Params[name]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// icsComp is a component: BEGIN:NAME … END:NAME.
type icsComp struct {
	Name  string
	Props []icsProp
	Subs  []*icsComp
}

// Get is the first property named name, nil when there is none.
func (c *icsComp) Get(name string) *icsProp {
	for i := range c.Props {
		if c.Props[i].Name == name {
			return &c.Props[i]
		}
	}
	return nil
}

// All is every property named name.
func (c *icsComp) All(name string) []*icsProp {
	var out []*icsProp
	for i := range c.Props {
		if c.Props[i].Name == name {
			out = append(out, &c.Props[i])
		}
	}
	return out
}

// Text is the value of the first property named name, unescaped.
func (c *icsComp) Text(name string) string {
	if p := c.Get(name); p != nil {
		return unescapeText(p.Value)
	}
	return ""
}

// CheckICSSize refuses an .ics file of size bytes past MaxICSBytes, for who
// has the size before the bytes.
func CheckICSSize(size int64) error {
	if size > MaxICSBytes {
		return fmt.Errorf("the file is %d bytes, at most %d", size, MaxICSBytes)
	}
	return nil
}

// parseICS reads an .ics file into its top components (VCALENDAR).
func parseICS(data []byte) ([]*icsComp, error) {
	if err := CheckICSSize(int64(len(data))); err != nil {
		return nil, err
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("the file is not UTF-8 text")
	}
	var top []*icsComp
	var stack []*icsComp
	count := 0
	for n, line := range unfold(string(data)) {
		if line == "" {
			continue
		}
		p, ok := parseContentLine(line)
		if !ok {
			return nil, fmt.Errorf("line %d is not an iCalendar property (NAME:VALUE)", n+1)
		}
		switch p.Name {
		case "BEGIN":
			if len(stack) >= maxICSDepth {
				return nil, fmt.Errorf("line %d: components nested more than %d deep", n+1, maxICSDepth)
			}
			if count++; count > maxICSComponents {
				return nil, fmt.Errorf("the file has more than %d components", maxICSComponents)
			}
			c := &icsComp{Name: strings.ToUpper(strings.TrimSpace(p.Value))}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Subs = append(parent.Subs, c)
			} else {
				top = append(top, c)
			}
			stack = append(stack, c)
		case "END":
			name := strings.ToUpper(strings.TrimSpace(p.Value))
			if len(stack) == 0 || stack[len(stack)-1].Name != name {
				return nil, fmt.Errorf("line %d: END:%s without its BEGIN", n+1, name)
			}
			stack = stack[:len(stack)-1]
		default:
			if len(stack) == 0 {
				return nil, fmt.Errorf("line %d: a property outside BEGIN:VCALENDAR", n+1)
			}
			c := stack[len(stack)-1]
			c.Props = append(c.Props, p)
		}
	}
	if len(stack) > 0 {
		return nil, fmt.Errorf("BEGIN:%s has no END", stack[len(stack)-1].Name)
	}
	if len(top) == 0 {
		return nil, fmt.Errorf("the file has no BEGIN:VCALENDAR")
	}
	return top, nil
}

// unfold joins the lines folded with a space or a tab (§3.1); a line ends
// with CRLF, or LF alone as many files are written. A line and its folds
// are joined once, not one fold at a time: an attachment in base64 folds
// into thousands of lines.
func unfold(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	raw := strings.Split(s, "\n")
	out := make([]string, 0, len(raw))
	for i := 0; i < len(raw); {
		j := i + 1
		for j < len(raw) && (strings.HasPrefix(raw[j], " ") || strings.HasPrefix(raw[j], "\t")) {
			j++
		}
		if j == i+1 {
			out = append(out, raw[i])
		} else {
			var b strings.Builder
			b.WriteString(raw[i])
			for _, l := range raw[i+1 : j] {
				b.WriteString(l[1:])
			}
			out = append(out, b.String())
		}
		i = j
	}
	return out
}

// parseContentLine reads NAME *(;PARAM=VALUE[,VALUE]) : VALUE, the values
// of a parameter between double quotes when they have ; : or ,.
func parseContentLine(line string) (icsProp, bool) {
	i := strings.IndexAny(line, ";:")
	if i <= 0 {
		return icsProp{}, false
	}
	p := icsProp{Name: strings.ToUpper(line[:i])}
	for line[i] == ';' {
		rest := line[i+1:]
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 {
			return icsProp{}, false
		}
		name := strings.ToUpper(rest[:eq])
		j := i + 1 + eq + 1
		var vals []string
		for {
			if j >= len(line) {
				return icsProp{}, false
			}
			if line[j] == '"' {
				end := strings.IndexByte(line[j+1:], '"')
				if end < 0 {
					return icsProp{}, false
				}
				vals = append(vals, line[j+1:j+1+end])
				j += end + 2
			} else {
				end := strings.IndexAny(line[j:], ",;:")
				if end < 0 {
					return icsProp{}, false
				}
				vals = append(vals, line[j:j+end])
				j += end
			}
			if j >= len(line) {
				return icsProp{}, false
			}
			if line[j] != ',' {
				break
			}
			j++
		}
		if p.Params == nil {
			p.Params = map[string][]string{}
		}
		p.Params[name] = append(p.Params[name], vals...)
		i = j
	}
	if line[i] != ':' {
		return icsProp{}, false
	}
	p.Value = line[i+1:]
	return p, true
}

// unescapeText reads a TEXT value: \\ \; \, and \n or \N for a new line.
func unescapeText(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n', 'N':
			b.WriteByte('\n')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// splitText splits a TEXT list at the commas not escaped.
func splitText(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case ',':
			out = append(out, unescapeText(s[start:i]))
			start = i + 1
		}
	}
	return append(out, unescapeText(s[start:]))
}

var textEscaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)

func escapeText(s string) string { return textEscaper.Replace(s) }

// icsWriter writes content lines folded at 75 octets, with CRLF.
type icsWriter struct{ b bytes.Buffer }

func (w *icsWriter) prop(name, value string, params ...string) {
	line := name
	for i := 0; i+1 < len(params); i += 2 {
		v := params[i+1]
		if strings.ContainsAny(v, ";:,") {
			v = `"` + strings.ReplaceAll(v, `"`, "") + `"`
		}
		line += ";" + params[i] + "=" + v
	}
	line += ":" + value
	// Folded at 75 octets, 74 after a fold's space, never inside a
	// character; with no character start to cut at (not UTF-8), one octet in.
	for limit := 75; len(line) > limit; limit = 74 {
		cut := limit
		for cut > 1 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		w.b.WriteString(line[:cut])
		w.b.WriteString("\r\n ")
		line = line[cut:]
	}
	w.b.WriteString(line)
	w.b.WriteString("\r\n")
}

// maxExdates caps the dates of one event an import reads from EXDATE,
// RDATE and RECURRENCE-ID, and an export writes as EXDATE for one pause.
const maxExdates = 1000

// icsDays are the weekdays as a rule says them, by time.Weekday.
var icsDays = [...]string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}

// icsWeekday reads a weekday of a rule: MO, TU...
func icsWeekday(s string) (time.Weekday, bool) {
	i := slices.Index(icsDays[:], s)
	return time.Weekday(i), i >= 0
}

// icsTime is a DATE or DATE-TIME value read.
type icsTime struct {
	Date Date
	// Minute and Second of the day; HasTime says it is a DATE-TIME.
	Minute, Second int
	HasTime        bool
	// UTC says it ends with Z; Loc is its TZID's zone; neither, a time
	// floating, in the calendar's zone.
	UTC bool
	Loc *time.Location
}

// parseICSTime reads YYYYMMDD or YYYYMMDDTHHMMSS[Z].
func parseICSTime(v string) (icsTime, bool) {
	v = strings.TrimSpace(v)
	var t icsTime
	if len(v) < 8 {
		return t, false
	}
	d, err := time.Parse("20060102", v[:8])
	if err != nil {
		return t, false
	}
	t.Date = dateOf(d)
	rest := v[8:]
	if rest == "" {
		return t, true
	}
	if rest[0] != 'T' && rest[0] != 't' {
		return t, false
	}
	rest = rest[1:]
	if strings.HasSuffix(rest, "Z") || strings.HasSuffix(rest, "z") {
		t.UTC, rest = true, rest[:len(rest)-1]
	}
	if len(rest) < 4 {
		return t, false
	}
	if len(rest) == 4 {
		rest += "00"
	}
	hms, err := time.Parse("150405", rest)
	if err != nil {
		return t, false
	}
	t.HasTime = true
	t.Minute, t.Second = hms.Hour()*60+hms.Minute(), hms.Second()
	return t, true
}

// instant is the moment of a DATE-TIME, a time floating read in loc.
func (t icsTime) instant(loc *time.Location) time.Time {
	switch {
	case t.UTC:
		return time.Date(t.Date.Y, t.Date.M, t.Date.D, t.Minute/60, t.Minute%60, t.Second, 0, time.UTC)
	case t.Loc != nil:
		loc = t.Loc
	}
	return Instant(t.Date, t.Minute, loc).Add(time.Duration(t.Second) * time.Second)
}

// in is the day and the minute of t in loc.
func (t icsTime) in(loc *time.Location) (Date, int) {
	if !t.HasTime {
		return t.Date, 0
	}
	if !t.UTC && (t.Loc == nil || t.Loc.String() == loc.String()) {
		return t.Date, t.Minute
	}
	u := t.instant(loc).In(loc)
	return dateOf(u), u.Hour()*60 + u.Minute()
}

// parseDuration reads a DURATION: [+-]P[nW] or P[nD][T[nH][nM][nS]].
func parseDuration(v string) (time.Duration, bool) {
	neg, days, secs, ok := durationParts(v)
	if !ok {
		return 0, false
	}
	d := time.Duration(days)*24*time.Hour + time.Duration(secs)*time.Second
	if neg {
		d = -d
	}
	return d, true
}

// durationParts reads a duration as its days, weeks counted in, and the
// seconds of its time, apart: a day is a day of the calendar, 23 or 25
// hours across a change of hour, its hours exact (RFC 5545, 3.3.6).
func durationParts(v string) (neg bool, days, secs int, ok bool) {
	v = strings.ToUpper(strings.TrimSpace(v))
	neg = strings.HasPrefix(v, "-")
	v = strings.TrimLeft(v, "+-")
	if !strings.HasPrefix(v, "P") || len(v) < 3 {
		return false, 0, 0, false
	}
	v = v[1:]
	inTime := false
	num := 0
	digits := false
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			num, digits = num*10+int(r-'0'), true
			if num > 1e6 {
				return false, 0, 0, false
			}
			continue
		case r == 'T' && !inTime:
			inTime = true
			continue
		}
		if !digits {
			return false, 0, 0, false
		}
		switch {
		case r == 'W' && !inTime:
			days += num * 7
		case r == 'D' && !inTime:
			days += num
		case r == 'H' && inTime:
			secs += num * 3600
		case r == 'M' && inTime:
			secs += num * 60
		case r == 'S' && inTime:
			secs += num
		default:
			return false, 0, 0, false
		}
		num, digits = 0, false
	}
	if digits {
		return false, 0, 0, false
	}
	return neg, days, secs, true
}

// zoneOf is the zone a TZID names: an IANA name, one at the end of a path
// (/mozilla.org/20050126_1/Europe/Rome), or a zone of Windows.
func zoneOf(tzid string) (*time.Location, bool) {
	tzid = strings.TrimSpace(strings.Trim(tzid, `"`))
	if tzid == "" || tzid == "Local" {
		return nil, false
	}
	if loc, err := time.LoadLocation(tzid); err == nil {
		return loc, true
	}
	if name, ok := windowsZones[tzid]; ok {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, true
		}
	}
	parts := strings.Split(strings.Trim(tzid, "/"), "/")
	for i := 1; i < len(parts); i++ {
		if loc, err := time.LoadLocation(strings.Join(parts[i:], "/")); err == nil {
			return loc, true
		}
	}
	return nil, false
}
