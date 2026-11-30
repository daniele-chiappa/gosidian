package calendar

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
)

func crlf(s string) []byte {
	return []byte(strings.ReplaceAll(strings.TrimLeft(s, "\n"), "\n", "\r\n"))
}

func TestICSLines(t *testing.T) {
	src := "BEGIN:VCALENDAR\nX-WR-CALNAME:Lun\n ghissimo\nBEGIN:VEVENT\nSUMMARY;LANGUAGE=it:Riunione\\, poi\\; cena\\nfine\n" +
		"ATTENDEE;CN=\"Rossi, Mario\";ROLE=REQ-PARTICIPANT:mailto:m@example.org\nCATEGORIES:a\\,b,c\nEND:VEVENT\nEND:VCALENDAR\n"
	tops, err := parseICS([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	cal := tops[0]
	if got := cal.Text("X-WR-CALNAME"); got != "Lunghissimo" {
		t.Errorf("unfolded %q", got)
	}
	ev := cal.Subs[0]
	if got := ev.Text("SUMMARY"); got != "Riunione, poi; cena\nfine" {
		t.Errorf("unescaped %q", got)
	}
	if p := ev.Get("ATTENDEE"); p.Param("CN") != "Rossi, Mario" || p.Value != "mailto:m@example.org" {
		t.Errorf("params %+v", p)
	}
	if got := splitText(ev.Get("CATEGORIES").Value); !reflect.DeepEqual(got, []string{"a,b", "c"}) {
		t.Errorf("categories %q", got)
	}
	for _, bad := range []string{"", "BEGIN:VCALENDAR\n", "BEGIN:VCALENDAR\nnot a line\nEND:VCALENDAR\n", "BEGIN:VCALENDAR\nEND:VEVENT\n"} {
		if _, err := parseICS([]byte(bad)); err == nil {
			t.Errorf("%q reads", bad)
		}
	}
}

func TestUnfold(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"A\r\nB\r\n", []string{"A", "B", ""}},
		{"A\n b\n\tc\nD", []string{"Abc", "D"}},
		{"A\rB\r c", []string{"A", "Bc"}},
		// A first line folded stays as it is; a fold after an empty line joins it.
		{" A\n b\nC\n\n \td", []string{" Ab", "C", "\td"}},
		{"A\n\n\n b", []string{"A", "", "b"}},
		{"A\n \n  ", []string{"A "}},
	} {
		if got := unfold(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("unfold(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// BenchmarkParseICSFolded reads a file with a property of 1 MB folded at 75
// octets, as an attachment in base64 is.
func BenchmarkParseICSFolded(b *testing.B) {
	w := &icsWriter{}
	w.prop("BEGIN", "VCALENDAR")
	w.prop("ATTACH", strings.Repeat("QUJD", 1<<18), "ENCODING", "BASE64")
	w.prop("END", "VCALENDAR")
	data := w.b.Bytes()
	for b.Loop() {
		if _, err := parseICS(data); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkICSWriterLong writes a DESCRIPTION of 200 KB.
func BenchmarkICSWriterLong(b *testing.B) {
	long := escapeText(strings.Repeat("àbc, ", 40_000))
	for b.Loop() {
		w := &icsWriter{}
		w.prop("DESCRIPTION", long)
	}
}

func TestICSWriterFolds(t *testing.T) {
	w := &icsWriter{}
	long := strings.Repeat("àbc ", 40)
	w.prop("DESCRIPTION", escapeText(long+"\n, ;"))
	out := w.b.String()
	for _, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("a line of %d octets", len(l))
		}
	}
	tops, err := parseICS([]byte("BEGIN:VCALENDAR\r\n" + out + "END:VCALENDAR\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := tops[0].Text("DESCRIPTION"); got != long+"\n, ;" {
		t.Errorf("read back %q", got)
	}
	// Not UTF-8: no character starts in a fold, which is cut anyway.
	w = &icsWriter{}
	w.prop("X-A", strings.Repeat("\x80", 300))
	if n := strings.Count(w.b.String(), "\x80"); n != 300 {
		t.Errorf("%d octets of 300 written", n)
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"PT1H30M": 90 * time.Minute, "P1D": 24 * time.Hour, "P2W": 14 * 24 * time.Hour,
		"-PT15M": -15 * time.Minute, "P1DT12H": 36 * time.Hour,
	} {
		if got, ok := parseDuration(in); !ok || got != want {
			t.Errorf("%s: %v %v", in, got, ok)
		}
	}
	for _, bad := range []string{"P", "PT", "1H", "PH", "P1H", "PT1D"} {
		if _, ok := parseDuration(bad); ok {
			t.Errorf("%s reads", bad)
		}
	}
}

func TestZoneOf(t *testing.T) {
	for in, want := range map[string]string{
		"Europe/Rome": "Europe/Rome", "W. Europe Standard Time": "Europe/Berlin",
		"/mozilla.org/20050126_1/Europe/Rome": "Europe/Rome", `"America/New_York"`: "America/New_York",
	} {
		if loc, ok := zoneOf(in); !ok || loc.String() != want {
			t.Errorf("%s: %v %v", in, loc, ok)
		}
	}
	for _, bad := range []string{"", "Local", "Nowhere/Town", "../etc/passwd"} {
		if _, ok := zoneOf(bad); ok {
			t.Errorf("%s is a zone", bad)
		}
	}
}

const googleICS = `
BEGIN:VCALENDAR
PRODID:-//Google Inc//Google Calendar 70.9054//EN
VERSION:2.0
CALSCALE:GREGORIAN
METHOD:PUBLISH
X-WR-CALNAME:Corsi
X-WR-TIMEZONE:Europe/Rome
BEGIN:VTIMEZONE
TZID:Europe/Rome
BEGIN:STANDARD
TZOFFSETFROM:+0200
TZOFFSETTO:+0100
DTSTART:19701025T030000
RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU
END:STANDARD
END:VTIMEZONE
BEGIN:VEVENT
DTSTART;TZID=Europe/Rome:20261123T180000
DTEND;TZID=Europe/Rome:20261123T193000
RRULE:FREQ=WEEKLY;WKST=SU;UNTIL=20270630T215959Z;INTERVAL=2;BYDAY=MO,TH
EXDATE;TZID=Europe/Rome:20261224T180000
EXDATE;TZID=Europe/Rome:20261225T180000
DTSTAMP:20261122T100000Z
UID:abc123@google.com
SUMMARY:Lezione
LOCATION:Sala grande
DESCRIPTION:Porta il libro\, e il quaderno\nSeconda riga
BEGIN:VALARM
ACTION:DISPLAY
TRIGGER:-P0DT0H30M0S
END:VALARM
END:VEVENT
BEGIN:VEVENT
DTSTART;TZID=Europe/Rome:20270108T190000
DTEND;TZID=Europe/Rome:20270108T203000
DTSTAMP:20261122T100000Z
UID:abc123@google.com
RECURRENCE-ID;TZID=Europe/Rome:20270107T180000
SUMMARY:Lezione
LOCATION:Sala grande
DESCRIPTION:Porta il libro\, e il quaderno\nSeconda riga
END:VEVENT
BEGIN:VEVENT
DTSTAMP:20261122T100000Z
UID:abc123@google.com
RECURRENCE-ID;TZID=Europe/Rome:20270121T180000
STATUS:CANCELLED
SUMMARY:Lezione
DTSTART;TZID=Europe/Rome:20270121T180000
END:VEVENT
BEGIN:VEVENT
DTSTART;VALUE=DATE:20261203
DTEND;VALUE=DATE:20261207
UID:fest@google.com
SUMMARY:Festival
CATEGORIES:festival
URL:https://example.org/festival
END:VEVENT
END:VCALENDAR
`

func TestImportGoogle(t *testing.T) {
	res, err := ImportICS(crlf(googleICS), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `calendar: 1
title: Corsi
timezone: Europe/Rome
events:
  - title: Lezione
    id: lezione
    date: 2026-11-23
    time: 18:00-19:30
    repeat: {every: 2 weeks, on: [mon, thu], until: 2027-06-30}
    skip: [2026-12-24]
    changes:
      - {date: 2027-01-07, move: 2027-01-08, time: 19:00-20:30}
      - {date: 2027-01-21, cancel: true}
    remind: 30m
    place: Sala grande
    text: |-
      Porta il libro, e il quaderno
      Seconda riga
  - title: Festival
    id: festival
    from: 2026-12-03
    to: 2026-12-06
    note: https://example.org/festival
    tags: [festival]
`
	if got := Write(res.Calendar); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if res.Added != 2 || len(res.LeftOut) != 0 || len(res.Changed) != 0 {
		t.Errorf("result %+v", res)
	}
	// The same file again adds nothing.
	again, err := ImportICS(crlf(googleICS), res.Calendar)
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 || again.Already != 2 || len(again.Calendar.Events) != 2 {
		t.Errorf("again %+v", again)
	}
}

const outlookICS = `
BEGIN:VCALENDAR
PRODID:-//Microsoft Corporation//Outlook 16.0 MIMEDIR//EN
VERSION:2.0
METHOD:PUBLISH
BEGIN:VTIMEZONE
TZID:W. Europe Standard Time
BEGIN:STANDARD
DTSTART:16011028T030000
RRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=10
TZOFFSETFROM:+0200
TZOFFSETTO:+0100
END:STANDARD
BEGIN:DAYLIGHT
DTSTART:16010325T020000
RRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=3
TZOFFSETFROM:+0100
TZOFFSETTO:+0200
END:DAYLIGHT
END:VTIMEZONE
BEGIN:VEVENT
ORGANIZER;CN=Anna:mailto:anna@example.org
ATTENDEE;CN=Bruno;RSVP=TRUE:mailto:bruno@example.org
DTSTART;TZID=W. Europe Standard Time:20261110T090000
DTEND;TZID=W. Europe Standard Time:20261110T100000
RRULE:FREQ=MONTHLY;BYDAY=2TU
SUMMARY:Comitato
UID:040000008200E00074C5B7101A82E0080000000010
END:VEVENT
BEGIN:VEVENT
DTSTART;TZID=W. Europe Standard Time:20261126T120000
DURATION:PT2H
RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=4TH
SUMMARY:Pranzo
UID:pranzo
END:VEVENT
BEGIN:VEVENT
DTSTART;VALUE=DATE:20261201
SUMMARY:Annullato
STATUS:CANCELLED
UID:annullato
END:VEVENT
BEGIN:VTODO
SUMMARY:Da fare
UID:todo
END:VTODO
END:VCALENDAR
`

func TestImportOutlook(t *testing.T) {
	res, err := ImportICS(crlf(outlookICS), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Calendar
	if c.Timezone != "Europe/Berlin" || len(c.Events) != 2 {
		t.Fatalf("%s %d events\n%s", c.Timezone, len(c.Events), Write(c))
	}
	if got := Write(&Calendar{Events: c.Events[:1]}); !strings.Contains(got, "repeat: {every: month, on: [2nd tue]}") {
		t.Errorf("monthly rule:\n%s", got)
	}
	// The rule the format does not say: its first time only, two hours.
	p := c.Events[1]
	if p.Repeat != nil || p.Start != (Date{2026, 11, 26}) || p.From != 720 || p.To != 840 {
		t.Errorf("first time %+v", p)
	}
	codes := map[string]ImportNote{}
	for _, n := range res.LeftOut {
		codes[n.Code] = n
	}
	for _, code := range []string{"attendees", "rule", "cancelled", "todo"} {
		if _, ok := codes[code]; !ok {
			t.Errorf("no note %s in %+v", code, res.LeftOut)
		}
	}
	if n := codes["rule"]; n.Detail != "BYDAY or BYSETPOS in a yearly rule" || !strings.Contains(n.Message, "only their first time") {
		t.Errorf("rule note %+v", n)
	}
}

func TestImportIntoAnotherZone(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	into := &Calendar{Timezone: "Europe/Rome", Loc: rome}
	src := `
BEGIN:VCALENDAR
BEGIN:VEVENT
UID:a
SUMMARY:Call
DTSTART:20261124T090000Z
DTEND:20261124T100000Z
END:VEVENT
BEGIN:VEVENT
UID:b
SUMMARY:Standup
DTSTART;TZID=America/New_York:20261123T090000
DTEND;TZID=America/New_York:20261123T091500
RRULE:FREQ=DAILY;BYDAY=MO,TU,WE,TH,FR
END:VEVENT
BEGIN:VEVENT
UID:c
SUMMARY:Off rule
DTSTART;VALUE=DATE:20261124
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=3
END:VEVENT
BEGIN:VEVENT
UID:d
SUMMARY:Seconds
DTSTART;TZID=Europe/Rome:20261125T100030
DTEND;TZID=Europe/Rome:20261125T110000
END:VEVENT
END:VCALENDAR
`
	res, err := ImportICS(crlf(src), into)
	if err != nil {
		t.Fatal(err)
	}
	if len(into.Events) != 0 {
		t.Error("the calendar given changed")
	}
	got := Write(res.Calendar)
	for _, want := range []string{
		"  - title: Call\n    id: call\n    date: 2026-11-24\n    time: 10:00-11:00\n",
		"  - title: Standup\n    id: standup\n    date: 2026-11-23\n    time: 15:00-15:15\n    repeat: {every: week, on: [mon, tue, wed, thu, fri]}\n",
		"  - title: Off rule\n    id: off-rule\n    date: 2026-11-24\n",
		"  - title: Off rule\n    id: off-rule-2\n    date: 2026-11-30\n    repeat: {every: week, on: [mon], times: 2}\n",
		"  - title: Seconds\n    id: seconds\n    date: 2026-11-25\n    time: 10:00-11:00\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing\n%s\nin\n%s", want, got)
		}
	}
	var codes []string
	for _, n := range res.Changed {
		codes = append(codes, n.Code+":"+n.Detail)
	}
	slices.Sort(codes)
	if want := []string{"seconds:", "split_first:", "zone_rule:America/New_York"}; !reflect.DeepEqual(codes, want) {
		t.Errorf("changed %v, want %v", codes, want)
	}
}

// RFC 5545 §3.8.5.3: the examples the format says, read from their
// RRULE, give the dates the norm lists; the one it does not say is noted.
// A rule whose BYHOUR, BYMINUTE and BYSECOND all differ from DTSTART says
// the first, every time.
func TestImportRuleHoursInOrder(t *testing.T) {
	src := crlf(`
BEGIN:VCALENDAR
BEGIN:VEVENT
UID:a
SUMMARY:A
DTSTART:20261123T101500Z
RRULE:FREQ=DAILY;BYSECOND=5;BYMINUTE=30;BYHOUR=9
END:VEVENT
END:VCALENDAR
`)
	for range 20 {
		res, err := ImportICS(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		var details []string
		for _, n := range res.LeftOut {
			if n.Code == "rule" {
				details = append(details, n.Detail)
			}
		}
		if !reflect.DeepEqual(details, []string{"BYHOUR=9"}) {
			t.Fatalf("the rule's notes: %q", details)
		}
	}
}

func TestImportRFCExamples(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	for _, tc := range []struct {
		name, start, rule string
		want              []string // the first dates
		left              bool
	}{
		{"daily, 10 times", "19970902T090000", "FREQ=DAILY;COUNT=10", []string{"1997-09-02", "1997-09-03", "1997-09-04", "1997-09-05", "1997-09-06", "1997-09-07", "1997-09-08", "1997-09-09", "1997-09-10", "1997-09-11"}, false},
		{"every other week on Monday, Wednesday and Friday", "19970901T090000", "FREQ=WEEKLY;INTERVAL=2;UNTIL=19971224T000000Z;WKST=SU;BYDAY=MO,WE,FR",
			[]string{"1997-09-01", "1997-09-03", "1997-09-05", "1997-09-15", "1997-09-17", "1997-09-19", "1997-09-29", "1997-10-01", "1997-10-03", "1997-10-13", "1997-10-15", "1997-10-17", "1997-10-27", "1997-10-29", "1997-10-31", "1997-11-10", "1997-11-12", "1997-11-14", "1997-11-24", "1997-11-26", "1997-11-28", "1997-12-08", "1997-12-10", "1997-12-12", "1997-12-22"}, false},
		{"monthly on the first Friday, 10 times", "19970905T090000", "FREQ=MONTHLY;COUNT=10;BYDAY=1FR", []string{"1997-09-05", "1997-10-03", "1997-11-07", "1997-12-05", "1998-01-02", "1998-02-06", "1998-03-06", "1998-04-03", "1998-05-01", "1998-06-05"}, false},
		{"every Tuesday, every other month", "19970902T090000", "FREQ=MONTHLY;INTERVAL=2;BYDAY=TU;COUNT=9", []string{"1997-09-02", "1997-09-09", "1997-09-16", "1997-09-23", "1997-09-30", "1997-11-04", "1997-11-11", "1997-11-18", "1997-11-25"}, false},
		{"weeks from Monday", "19970805T090000", "FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=MO", []string{"1997-08-05", "1997-08-10", "1997-08-19", "1997-08-24"}, false},
		{"weeks from Sunday", "19970805T090000", "FREQ=WEEKLY;INTERVAL=2;COUNT=4;BYDAY=TU,SU;WKST=SU", nil, true},
		{"the second to last Monday", "19970922T090000", "FREQ=MONTHLY;COUNT=6;BYDAY=-2MO", nil, true},
		{"the last work day", "19970930T090000", "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", nil, true},
	} {
		src := fmt.Sprintf("BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:x\nSUMMARY:X\nDTSTART;TZID=America/New_York:%s\nDURATION:PT1H\nRRULE:%s\nEND:VEVENT\nEND:VCALENDAR\n", tc.start, tc.rule)
		res, err := ImportICS([]byte(src), nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		c := res.Calendar
		if c.Location().String() != ny.String() {
			t.Errorf("%s: zone %s", tc.name, c.Location())
		}
		if tc.left {
			if len(res.LeftOut) != 1 || res.LeftOut[0].Code != "rule" || c.Events[0].Repeat != nil {
				t.Errorf("%s: %+v", tc.name, res.LeftOut)
			}
			continue
		}
		occ, _ := c.Between(Date{1997, 1, 1}, Date{1998, 12, 31}, 0)
		var got []string
		for _, o := range occ {
			got = append(got, o.Start.String())
			if c.TimeOf(o).Start[11:16] != "09:00" {
				t.Errorf("%s: %s", tc.name, c.TimeOf(o).Start)
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %v\nwant %v", tc.name, got, tc.want)
		}
	}
}

func TestExportICS(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "calendars", "examples", "valid", "weekly.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := Parse(string(src))
	out := string(ExportICS([]*Calendar{c}, ExportOptions{Name: "Courses", UIDSuffix: "f1@gosidian", Stamp: time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)}))
	for _, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("a line of %d octets: %s", len(l), l)
		}
	}
	if strings.Count(out, "\n") != strings.Count(out, "\r\n") {
		t.Error("a line without CRLF")
	}
	for _, want := range []string{
		"X-WR-CALNAME:Courses\r\n", "X-WR-TIMEZONE:Europe/Rome\r\n",
		"BEGIN:DAYLIGHT\r\nDTSTART:19700329T020000\r\nTZOFFSETFROM:+0100\r\nTZOFFSETTO:+0200\r\nTZNAME:CEST\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU\r\n",
		"BEGIN:STANDARD\r\nDTSTART:19701025T030000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nTZNAME:CET\r\nRRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU\r\n",
		"UID:lesson.f1@gosidian\r\nDTSTAMP:20261122T090000Z\r\nDTSTART;TZID=Europe/Rome:20261123T180000\r\nDTEND;TZID=Europe/Rome:20261123T193000\r\n",
		"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,TH;UNTIL=20270228T170000Z;WKST=MO\r\n",
		"RECURRENCE-ID;TZID=Europe/Rome:20270118T180000\r\nDTSTART;TZID=Europe/Rome:20270118T190000\r\nDTEND;TZID=Europe/Rome:20270118T203000\r\n",
		"RECURRENCE-ID;TZID=Europe/Rome:20270121T180000\r\nDTSTART;TZID=Europe/Rome:20270122T180000\r\n",
		"LOCATION:Room 2\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The pause and the skip are dates skipped, the cancelled time too.
	if !strings.Contains(out, "EXDATE;TZID=Europe/Rome:20261210T180000,20261221T180000,20261224T180000,") ||
		!strings.Contains(strings.ReplaceAll(out, "\r\n ", ""), "20270201T180000\r\n") {
		t.Errorf("exdates:\n%s", out)
	}
}

func TestVTimezones(t *testing.T) {
	for zone, want := range map[string][]string{
		"Asia/Tokyo":       {"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900\r\nTZNAME:JST\r\nEND:STANDARD"},
		"America/New_York": {"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU", "RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU", "TZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400"},
		"Australia/Sydney": {"RRULE:FREQ=YEARLY;BYMONTH=4;BYDAY=1SU", "RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=1SU"},
	} {
		loc, _ := time.LoadLocation(zone)
		w := &icsWriter{}
		writeVTimezone(w, loc, zone, 2026)
		for _, s := range want {
			if !strings.Contains(w.b.String(), s) {
				t.Errorf("%s: missing %q in\n%s", zone, s, w.b.String())
			}
		}
	}
}

// From the YAML to .ics and back: the same times, for every example.
func TestICSRoundTrip(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	defer clock.SetLocation(rome)()
	files, _ := filepath.Glob(filepath.Join("..", "..", "docs", "calendars", "examples", "valid", "*.yaml"))
	from, to := Date{2026, 11, 1}, Date{2028, 12, 31}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		c, problems := Parse(string(src))
		if len(problems) > 0 {
			t.Fatal(f, problems)
		}
		ics := ExportICS([]*Calendar{c}, ExportOptions{UIDSuffix: "rt@gosidian"})
		res, err := ImportICS(ics, nil)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if len(res.LeftOut) > 0 {
			t.Errorf("%s: left out %+v", f, res.LeftOut)
		}
		if a, b := timesOf(c, from, to), timesOf(res.Calendar, from, to); !reflect.DeepEqual(a, b) {
			t.Errorf("%s: the times differ\n got %v\nwant %v\n%s", filepath.Base(f), b, a, Write(res.Calendar))
		}
	}
}

func timesOf(c *Calendar, from, to Date) []string {
	occ, _ := c.Between(from, to, 0)
	var out []string
	for _, o := range occ {
		tm := c.TimeOf(o)
		if strings.HasPrefix(tm.Link, "[[") {
			tm.Link = "" // a feed gives a note's address only
		}
		out = append(out, strings.Join([]string{tm.Start, tm.End, tm.Title, tm.Place, tm.Link, tm.Text, strings.Join(tm.Tags, ",")}, "|"))
	}
	slices.Sort(out)
	return out
}

// A file's thousands of dates skipped: an event keeps maxExdates, the rest
// is noted, and the import does not walk the rule for each.
func TestImportCapsExceptions(t *testing.T) {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Daily\r\nDTSTART;VALUE=DATE:20260101\r\nRRULE:FREQ=DAILY;COUNT=900000\r\n")
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&b, "EXDATE;VALUE=DATE:%s\r\n", icsDate(Date{2026, 1, 2}.AddDays(i)))
	}
	b.WriteString("END:VEVENT\r\nEND:VCALENDAR\r\n")
	start := time.Now()
	res, err := ImportICS([]byte(b.String()), nil)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
	if len(res.LeftOut) != 1 || res.LeftOut[0].Code != "exceptions" || res.LeftOut[0].Detail != "1000" || len(res.Calendar.Events[0].Skip) != maxExdates {
		t.Errorf("%+v, %d skipped", res.LeftOut, len(res.Calendar.Events[0].Skip))
	}
}
