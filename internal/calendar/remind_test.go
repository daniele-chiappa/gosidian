package calendar

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseLead(t *testing.T) {
	for s, want := range map[string]string{
		"0": "0", "0m": "0", "15m": "15m", "2h": "2h", "1d": "1d", "1w": "1w", " 30m ": "30m",
	} {
		l, ok := ParseLead(s)
		if !ok || l.String() != want {
			t.Errorf("%q: %v %v, want %s", s, l, ok, want)
		}
	}
	for _, s := range []string{"", "15", "m", "1.5h", "1 d", "1y", "-1d", "123456m"} {
		if _, ok := ParseLead(s); ok {
			t.Errorf("%q reads", s)
		}
	}
}

const remindSrc = `calendar: 1
timezone: Europe/Rome
remind: 30m
remind_at: "08:00"
events:
  - title: Meeting
    id: meeting
    date: 2026-11-24
    time: 10:00-11:30
    repeat: {every: week, until: 2026-12-15}
    changes:
      - {date: 2026-12-01, move: 2026-12-02}
      - {date: 2026-12-08, cancel: true}
    remind: [1d, 15m, 60m, 1h]
  - title: Due
    id: due
    date: 2026-12-03
    remind: [1w, 0]
  - title: Call
    id: call
    date: 2026-11-26
    time: 09:30-10:00
  - title: Fair
    id: fair
    from: 2026-12-05
    to: 2026-12-06
  - title: Break
    id: break
    date: 2026-11-25
    time: "16:00"
    remind: []
`

func rome(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func stamps(rs []Reminder) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.ID + " " + r.Lead.String() + " " + r.At.Format("2006-01-02T15:04Z07:00")
	}
	return out
}

func TestReminders(t *testing.T) {
	c := mustParse(t, remindSrc)
	if got := remindFlow(c.Events[0].Remind); got != "[1d, 15m, 60m]" {
		t.Errorf("the same lead twice counts once: %s", got)
	}
	loc := rome(t)
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	got := stamps(c.Reminders(at("2026-11-23 00:00"), at("2026-12-10 00:00")))
	want := []string{
		"meeting 1d 2026-11-23T10:00+01:00",
		"meeting 60m 2026-11-24T09:00+01:00",
		"meeting 15m 2026-11-24T09:45+01:00",
		"due 1w 2026-11-26T08:00+01:00",
		"call 30m 2026-11-26T09:00+01:00",
		"meeting 1d 2026-12-01T10:00+01:00", // moved to the 2nd
		"meeting 60m 2026-12-02T09:00+01:00",
		"meeting 15m 2026-12-02T09:45+01:00",
		"due 0 2026-12-03T08:00+01:00",
		// the 8th is cancelled; the fair is all day and the calendar's 30m is not in days
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A window of a minute finds a reminder weeks ahead of its time.
	if got := stamps(c.Reminders(at("2026-11-26 08:00"), at("2026-11-26 08:01"))); !slices.Equal(got, []string{"due 1w 2026-11-26T08:00+01:00"}) {
		t.Errorf("one minute: %v", got)
	}
	// The times as the API gives them carry their reminders.
	occ, _ := c.Between(Date{2026, time.November, 24}, Date{2026, time.November, 24}, 0)
	if len(occ) != 1 {
		t.Fatalf("%d times on the 24th", len(occ))
	}
	if r := c.TimeOf(occ[0]).Reminders; !slices.Equal(r, []string{"2026-11-23T10:00:00+01:00", "2026-11-24T09:00:00+01:00", "2026-11-24T09:45:00+01:00"}) {
		t.Errorf("TimeOf: %v", r)
	}
	occ, _ = c.Between(Date{2026, time.November, 25}, Date{2026, time.November, 25}, 0)
	if len(occ) != 1 || c.TimeOf(occ[0]).Reminders != nil {
		t.Errorf("remind: [] has none: %+v", occ)
	}
}

// Across the change of hour: a lead in days keeps the hour, one in hours
// is the hours it says.
func TestRemindersDaylightSaving(t *testing.T) {
	c := mustParse(t, `timezone: Europe/Rome
events:
  - {title: Train, id: train, date: 2027-03-28, time: "03:30", remind: [1d, 2h]}
`)
	loc := rome(t)
	from := time.Date(2027, time.March, 26, 0, 0, 0, 0, loc)
	got := stamps(c.Reminders(from, from.AddDate(0, 0, 3)))
	want := []string{"train 1d 2027-03-27T03:30+01:00", "train 2h 2027-03-28T00:30+01:00"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRemindProblems(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"bad lead":      {"remind: 15\nevents: []\n", `remind "15" is a time before`},
		"too long":      {"remind: 5w\nevents: []\n", "more than 4 weeks"},
		"bad hour":      {"remind_at: \"25:00\"\nevents: []\n", "remind_at \"25:00\" is an hour"},
		"all day hours": {"events:\n  - {title: a, id: a, date: 2026-12-03, remind: 2h}\n", "its reminders are in days"},
		"too many":      {"events:\n  - {title: a, id: a, date: 2026-12-03, time: \"10:00\", remind: [1m, 2m, 3m, 4m, 5m]}\n", "at most 4"},
		"no id":         {"remind: 1d\nevents:\n  - {title: a, date: 2026-12-03}\n", "has reminders and no id"},
	} {
		_, problems := Parse(tc.src)
		var msgs []string
		for _, p := range problems {
			msgs = append(msgs, p.String())
		}
		if !strings.Contains(strings.Join(msgs, "\n"), tc.want) {
			t.Errorf("%s: %q, want %q", name, msgs, tc.want)
		}
	}
	// An event with reminders has its problem for the id once, the
	// calendar link's check leaves it out.
	c, _ := Parse("remind: 1d\nevents:\n  - {title: a, date: 2026-12-03}\n  - {title: b, date: 2026-12-04, remind: []}\n")
	if got := c.WithoutID(); len(got) != 1 || !strings.Contains(got[0].Msg, `"b"`) {
		t.Errorf("WithoutID: %v", got)
	}
}

func TestRemindWrittenAndText(t *testing.T) {
	c := mustParse(t, remindSrc)
	w := Write(c)
	for _, s := range []string{"remind: 30m\nremind_at: 08:00\n", "    remind: [1d, 15m, 60m]\n", "    remind: [1w, 0]\n", "    remind: []\n"} {
		if !strings.Contains(w, s) {
			t.Errorf("written without %q:\n%s", s, w)
		}
	}
	back := mustParse(t, w)
	for i := range c.Events {
		if !slices.Equal(c.Events[i].Remind, back.Events[i].Remind) || c.Events[i].OwnRemind != back.Events[i].OwnRemind {
			t.Errorf("event %d: %v, written %v", i, c.Events[i].Remind, back.Events[i].Remind)
		}
	}
	text := Text(c)
	for _, s := range []string{
		"; reminders 30m before, unless an event says otherwise; all-day reminders at 08:00",
		"; reminders 1d before, 15m before, 60m before",
		"; reminders 1w before, at the start",
		"; no reminders",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("text without %q:\n%s", s, text)
		}
	}
}
