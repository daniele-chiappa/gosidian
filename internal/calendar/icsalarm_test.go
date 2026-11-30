package calendar

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// valarms are the TRIGGERs of the VALARMs of each VEVENT of an .ics, by
// its SUMMARY and RECURRENCE-ID.
func valarms(t *testing.T, ics []byte) map[string][]string {
	t.Helper()
	tops, err := parseICS(ics)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, ev := range tops[0].Subs {
		if ev.Name != "VEVENT" {
			continue
		}
		name := ev.Text("SUMMARY")
		if rid := ev.Get("RECURRENCE-ID"); rid != nil {
			name += "@" + rid.Value
		}
		for _, a := range ev.Subs {
			if a.Name != "VALARM" {
				continue
			}
			if a.Text("ACTION") != "DISPLAY" || a.Text("DESCRIPTION") == "" {
				t.Errorf("%s: an alarm without ACTION:DISPLAY and its DESCRIPTION", name)
			}
			out[name] = append(out[name], a.Get("TRIGGER").Value)
		}
		if out[name] == nil {
			out[name] = []string{}
		}
	}
	return out
}

// Each lead is a VALARM: days as days of the calendar, minutes and hours
// exact, an all-day event's from its midnight at remind_at, a time moved
// with its own; an event with remind: [] has none.
func TestExportAlarms(t *testing.T) {
	c := mustParse(t, `calendar: 1
timezone: Europe/Rome
remind: 15m
remind_at: "08:30"
events:
  - {title: Call, id: call, date: 2026-11-24, time: "10:00"}
  - {title: Many, id: many, date: 2026-11-24, time: "10:00", remind: [0, 90m, 24h, 1d]}
  - {title: Week, id: week, date: 2026-11-24, time: "10:00", remind: 2w}
  - {title: Due, id: due, date: 2026-12-03, remind: [1w, 1d, 0]}
  - {title: Quiet, id: quiet, date: 2026-11-24, time: "16:00", remind: []}
  - title: Course
    id: course
    date: 2026-11-23
    time: "18:00"
    repeat: {every: week, times: 3}
    changes: [{date: 2026-11-30, time: "19:00"}]
    remind: 1h`)
	got := valarms(t, ExportICS([]*Calendar{c}, ExportOptions{Stamp: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}))
	want := map[string][]string{
		"Call":                   {"-PT15M"},
		"Many":                   {"PT0S", "-PT1H30M", "-PT24H", "-P1D"},
		"Week":                   {"-P2W"},
		"Due":                    {"-P6DT15H30M", "-PT15H30M", "PT8H30M"},
		"Quiet":                  {},
		"Course":                 {"-PT1H"},
		"Course@20261130T180000": {"-PT1H"},
	}
	for name, w := range want {
		if g, ok := got[name]; !ok || !slices.Equal(g, w) {
			t.Errorf("%s: %q, want %q", name, g, w)
		}
	}
}

const alarmsICS = `
BEGIN:VCALENDAR
VERSION:2.0
X-WR-TIMEZONE:Europe/Rome
BEGIN:VEVENT
UID:a
SUMMARY:A
DTSTART;TZID=Europe/Rome:20261124T100000
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT15M
END:VALARM
BEGIN:VALARM
ACTION:AUDIO
TRIGGER;RELATED=START:-P1D
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT0H15M
END:VALARM
BEGIN:VALARM
ACTION:EMAIL
TRIGGER:-P2D
END:VALARM
BEGIN:VALARM
ACTION:NONE
TRIGGER;VALUE=DATE-TIME:19760401T005545Z
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:b
SUMMARY:B
DTSTART;TZID=Europe/Rome:20261124T100000
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT24H
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:PT0S
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-P1DT2H
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-P14D
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT5M
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:c
SUMMARY:C
DTSTART;TZID=Europe/Rome:20261124T100000
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER;VALUE=DATE-TIME:20261124T080000Z
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER;RELATED=END:-PT5M
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT10M
REPEAT:2
DURATION:PT5M
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:PT10M
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-P5W
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:d
SUMMARY:D
DTSTART;VALUE=DATE:20261203
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT15H
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:PT9H
END:VALARM
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-P6DT15H
END:VALARM
END:VEVENT
BEGIN:VEVENT
UID:e
SUMMARY:E
DTSTART;VALUE=DATE:20261204
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-PT16H
END:VALARM
END:VEVENT
END:VCALENDAR
`

// The VALARMs an app shows or sounds before the start come in as leads,
// the others stay out each with its code; an all-day event's go at the
// calendar's hour.
func TestImportAlarms(t *testing.T) {
	res, err := ImportICS(crlf(alarmsICS), nil)
	if err != nil {
		t.Fatal(err)
	}
	leads := map[string]string{}
	for i := range res.Calendar.Events {
		e := &res.Calendar.Events[i]
		if e.OwnRemind {
			leads[e.Title] = remindFlow(e.Remind)
		}
	}
	want := map[string]string{"A": "[15m, 1d]", "B": "[24h, 0, 26h, 2w]", "D": "[1d, 0, 1w]"}
	if len(leads) != len(want) {
		t.Errorf("reminders %v, want %v", leads, want)
	}
	for k, v := range want {
		if leads[k] != v {
			t.Errorf("%s: %s, want %s", k, leads[k], v)
		}
	}
	if res.Calendar.RemindAt != "" {
		t.Errorf("remind_at %q: the file's all-day reminders are at 09:00", res.Calendar.RemindAt)
	}
	codes := map[string]string{}
	for _, n := range res.LeftOut {
		codes[n.Code] = n.Detail + "/" + strings.Join(n.Events, ",")
	}
	for code, w := range map[string]string{
		"alarm_kind": "ACTION:EMAIL/A", "alarm_many": "4/B", "alarm_absolute": "/C", "alarm_end": "/C",
		"alarm_repeat": "/C", "alarm_after": "/C", "alarm_far": "/C", "alarm_hour": "09:00/E",
	} {
		if codes[code] != w {
			t.Errorf("left out %s: %q, want %q", code, codes[code], w)
		}
	}
	if len(codes) != 8 || len(res.Changed) != 0 {
		t.Errorf("left out %v, changed %v", res.LeftOut, res.Changed)
	}
	if res.Added != 5 {
		t.Errorf("added %d", res.Added)
	}

	// The first all-day reminder of a file sets the hour of a calendar that
	// has none; one into a calendar whose all-day events remind does not.
	one := "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:x\nSUMMARY:X\nDTSTART;VALUE=DATE:20261210\nBEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT16H\nEND:VALARM\nEND:VEVENT\nEND:VCALENDAR\n"
	res, err = ImportICS(crlf(one), nil)
	if err != nil || res.Calendar.RemindAt != "08:00" || remindFlow(res.Calendar.Events[0].Remind) != "1d" {
		t.Errorf("a new calendar: %v %+v", err, res)
	}
	into := mustParse(t, "calendar: 1\nevents:\n  - {title: Y, id: y, date: 2026-12-01, remind: 1d}\n")
	res, err = ImportICS(crlf(one), into)
	if err != nil || res.Calendar.RemindAt != "" || len(res.LeftOut) != 1 || res.LeftOut[0].Code != "alarm_hour" {
		t.Errorf("into a calendar with all-day reminders: %v %+v", err, res)
	}
}

// A calendar's reminders go out and come back the same, the hour of its
// all-day ones too.
func TestICSRoundTripAlarms(t *testing.T) {
	c := mustParse(t, `calendar: 1
timezone: Europe/Rome
remind: 15m
remind_at: "07:45"
events:
  - {title: Call, id: call, date: 2026-11-24, time: "10:00"}
  - {title: Many, id: many, date: 2026-11-25, time: "10:00", remind: [0, 90m, 24h, 1d]}
  - {title: Due, id: due, date: 2026-12-03, remind: [2w, 1d, 0]}
  - {title: Quiet, id: quiet, date: 2026-11-26, time: "16:00", remind: []}`)
	res, err := ImportICS(ExportICS([]*Calendar{c}, ExportOptions{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	back := res.Calendar
	if back.RemindAt != "07:45" {
		t.Errorf("remind_at %q", back.RemindAt)
	}
	for i := range c.Events {
		j := slices.IndexFunc(back.Events, func(e Event) bool { return e.Title == c.Events[i].Title })
		if j < 0 {
			t.Fatalf("%s did not come back", c.Events[i].Title)
		}
		want, got := remindFlow(c.leadsOf(&c.Events[i])), remindFlow(back.leadsOf(&back.Events[j]))
		if got != want {
			t.Errorf("%s: %s, want %s", c.Events[i].Title, got, want)
		}
	}
}
