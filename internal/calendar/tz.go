package calendar

import (
	"fmt"
	"time"
)

// The VTIMEZONE of a feed (RFC 5545 §3.6.5): a client that does not know
// the zone by its IANA name, as Outlook, reads its changes of hour there.
// They are said as yearly rules (the last Sunday of March), as the zone
// has them in the year of the feed; a zone whose changes follow no such
// rule has them one by one, from the year before to three years on.

type tzChange struct {
	// At is the instant of the change, From and To the offsets before and
	// after it, in seconds; Name the abbreviation after it.
	At       int64
	From, To int
	Name     string
}

// tzChanges are the changes of hour of loc in year y.
func tzChanges(loc *time.Location, y int) []tzChange {
	var out []tzChange
	t := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	end := time.Date(y+1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	_, off := time.Unix(t, 0).In(loc).Zone()
	for ; t < end; t += 86400 {
		next := t + 86400
		_, noff := time.Unix(next, 0).In(loc).Zone()
		if noff == off {
			continue
		}
		lo, hi := t, next
		for hi-lo > 1 {
			mid := lo + (hi-lo)/2
			if _, o := time.Unix(mid, 0).In(loc).Zone(); o == off {
				lo = mid
			} else {
				hi = mid
			}
		}
		name, _ := time.Unix(hi, 0).In(loc).Zone()
		out = append(out, tzChange{At: hi, From: off, To: noff, Name: name})
		off = noff
	}
	return out
}

// wall is the clock time before a change: what the zone's clocks show when
// it comes.
func (c tzChange) wall() time.Time { return time.Unix(c.At+int64(c.From), 0).UTC() }

// nthWeekday is the day of the month of the n-th wd (n -1 the last).
func nthWeekday(y int, m time.Month, n int, wd time.Weekday) int {
	lead := int(time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Weekday())
	first := 1 + (int(wd)-lead+7)%7
	if n < 0 {
		return first + 7*((daysIn(y, m)-first)/7)
	}
	return first + 7*(n-1)
}

// ruleOf is the yearly rule that gives a change: its week of the month,
// checked on the two years after.
func ruleOf(loc *time.Location, y int, c tzChange) (int, bool) {
	w := c.wall()
	cands := []int{(w.Day()-1)/7 + 1}
	if w.Day()+7 > daysIn(w.Year(), w.Month()) {
		cands = append([]int{-1}, cands...)
	}
	for _, n := range cands {
		ok := true
		for dy := 1; dy <= 2 && ok; dy++ {
			day := nthWeekday(y+dy, w.Month(), n, w.Weekday())
			want := time.Date(y+dy, w.Month(), day, w.Hour(), w.Minute(), w.Second(), 0, time.UTC)
			found := false
			for _, o := range tzChanges(loc, y+dy) {
				if o.From == c.From && o.To == c.To && o.wall().Equal(want) {
					found = true
				}
			}
			ok = found
		}
		if ok {
			return n, true
		}
	}
	return 0, false
}

func tzOffset(s int) string {
	sign := "+"
	if s < 0 {
		sign, s = "-", -s
	}
	if s%60 != 0 {
		return fmt.Sprintf("%s%02d%02d%02d", sign, s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%s%02d%02d", sign, s/3600, s/60%60)
}

// writeVTimezone writes the VTIMEZONE of loc, named tzid, as it is in year.
func writeVTimezone(w *icsWriter, loc *time.Location, tzid string, year int) {
	w.prop("BEGIN", "VTIMEZONE")
	w.prop("TZID", tzid)
	changes := tzChanges(loc, year)
	observance := func(c tzChange, start time.Time, rrule string) {
		kind := "STANDARD"
		if c.To > c.From {
			kind = "DAYLIGHT"
		}
		w.prop("BEGIN", kind)
		w.prop("DTSTART", start.Format("20060102T150405"))
		w.prop("TZOFFSETFROM", tzOffset(c.From))
		w.prop("TZOFFSETTO", tzOffset(c.To))
		if c.Name != "" {
			w.prop("TZNAME", c.Name)
		}
		if rrule != "" {
			w.prop("RRULE", rrule)
		}
		w.prop("END", kind)
	}
	if len(changes) == 0 {
		name, off := time.Date(year, 1, 1, 12, 0, 0, 0, loc).Zone()
		observance(tzChange{From: off, To: off, Name: name}, time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), "")
		w.prop("END", "VTIMEZONE")
		return
	}
	rules := make([]int, len(changes))
	yearly := true
	for i, c := range changes {
		n, ok := ruleOf(loc, year, c)
		rules[i], yearly = n, yearly && ok
	}
	if yearly {
		for i, c := range changes {
			wl := c.wall()
			day := nthWeekday(1970, wl.Month(), rules[i], wl.Weekday())
			start := time.Date(1970, wl.Month(), day, wl.Hour(), wl.Minute(), wl.Second(), 0, time.UTC)
			observance(c, start, fmt.Sprintf("FREQ=YEARLY;BYMONTH=%d;BYDAY=%d%s", int(wl.Month()), rules[i], icsDays[wl.Weekday()]))
		}
	} else {
		for y := year - 1; y <= year+3; y++ {
			for _, c := range tzChanges(loc, y) {
				observance(c, c.wall(), "")
			}
		}
	}
	w.prop("END", "VTIMEZONE")
}
