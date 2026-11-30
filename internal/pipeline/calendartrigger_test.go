package pipeline

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/jobs"
)

// calendarNoteOf is a note type: calendar with one ```calendar block, its
// fence on line 5.
func calendarNoteOf(yaml string) string {
	return "---\ntype: calendar\n---\n\n```calendar\n" + yaml + "\n```\n"
}

const remindPipeline = `
trigger: {on: calendar}
nodes: [{id: a, use: starlark, with: {code: "output = 1"}}]
`

// reminderRuns are the runs of pipeline ref, the first started first, with
// their trigger.
func reminderRuns(t *testing.T, e *Engine, ref string) []map[string]any {
	t.Helper()
	runs, err := e.Runner().Store().Runs(jobs.RunFilter{Ref: ref, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]any, 0, len(runs))
	for i := len(runs) - 1; i >= 0; i-- {
		var in map[string]any
		if err := json.Unmarshal(runs[i].Input, &in); err != nil {
			t.Fatal(err)
		}
		if runs[i].Trigger != TriggerCalendar || runs[i].IdemKey != in["key"] {
			t.Fatalf("run %s: trigger %s, key %q, input key %v", runs[i].ID, runs[i].Trigger, runs[i].IdemKey, in["key"])
		}
		out = append(out, in)
	}
	return out
}

// tickClocks are the clocks tickAt moves, by engine.
var tickClocks sync.Map

// tickAt runs a tick of the calendars at at, the engine's clock moved
// there: the runs of the tick before may still be reading it.
func tickAt(e *Engine, at time.Time) {
	if move, ok := tickClocks.Load(e); ok {
		move.(func(time.Time))(at)
	} else {
		tickClocks.Store(e, moveClock(e, at))
	}
	e.TickCalendars(10 * time.Minute)
}

// A reminder starts one run, in its minute and not before, with the time
// as memory_calendar gives it and when it comes in words.
func TestCalendarTrigger_OnceInItsMinute(t *testing.T) {
	e, host := newEngine(t, Config{Location: time.UTC})
	host.notes["p/cal.md"] = calendarNoteOf(`calendar: 1
timezone: Europe/Rome
events:
  - {title: Riunione, id: riunione, date: 2026-11-24, time: "10:00-11:30", remind: [1d, 15m], place: Sala 2, tags: [redazione]}`)
	host.notes["p/pipelines/remind.md"] = pipelineNote(remindPipeline)
	const ref = "p/pipelines/remind.md"

	tickAt(e, time.Date(2026, 11, 23, 8, 59, 59, 0, time.UTC)) // 09:59:59 in Rome, the day before
	if runs := reminderRuns(t, e, ref); len(runs) != 0 {
		t.Fatalf("%d runs before the reminder's minute", len(runs))
	}
	tickAt(e, time.Date(2026, 11, 23, 9, 0, 1, 0, time.UTC))
	tickAt(e, time.Date(2026, 11, 23, 9, 1, 1, 0, time.UTC))
	tickAt(e, time.Date(2026, 11, 24, 8, 45, 1, 0, time.UTC))
	tickAt(e, time.Date(2026, 11, 24, 8, 46, 1, 0, time.UTC))
	runs := reminderRuns(t, e, ref)
	if len(runs) != 2 {
		t.Fatalf("%d runs for two reminders, ticked twice each", len(runs))
	}
	day, quarter := runs[0], runs[1]
	if day["before"] != "1d" || day["when"] != "tomorrow at 10:00" || day["at"] != "2026-11-23T10:00:00+01:00" {
		t.Errorf("the day's reminder: %v", day)
	}
	want := map[string]any{
		"project": "p", "note": "p/cal.md", "line": 5.0, "event": "riunione", "title": "Riunione",
		"start": "2026-11-24T10:00:00+01:00", "end": "2026-11-24T11:30:00+01:00", "all_day": false,
		"place": "Sala 2", "tags": []any{"redazione"},
		"before": "15m", "at": "2026-11-24T09:45:00+01:00", "when": "in 15 minutes",
		"key": "calendar:p/cal.md#riunione@2026-11-24T09:00:00Z/15m",
	}
	for k, v := range want {
		if got := quarter[k]; fmt.Sprint(got) != fmt.Sprint(v) {
			t.Errorf("trigger.%s = %v, want %v", k, got, v)
		}
	}
	for _, k := range []string{"link", "text", "changed_from"} {
		if _, ok := quarter[k]; ok {
			t.Errorf("trigger.%s is there, the event has none", k)
		}
	}
}

// A time cancelled reminds of nothing, a time moved reminds at its new
// hour with a key of its own, and a reminder older than the window does
// not start late.
func TestCalendarTrigger_CancelledMovedAndLate(t *testing.T) {
	e, host := newEngine(t, Config{Location: time.UTC})
	host.notes["p/corso.md"] = calendarNoteOf(`calendar: 1
timezone: Europe/Rome
events:
  - title: Corso
    id: corso
    date: 2026-11-02
    time: "18:00"
    repeat: {every: week}
    changes: [{date: 2026-11-09, cancel: true}, {date: 2026-11-16, time: "19:00"}]
    remind: 30m`)
	host.notes["p/pipelines/remind.md"] = pipelineNote(remindPipeline)
	const ref = "p/pipelines/remind.md"

	tickAt(e, time.Date(2026, 11, 9, 16, 30, 1, 0, time.UTC))  // 17:30 in Rome: cancelled
	tickAt(e, time.Date(2026, 11, 16, 16, 30, 1, 0, time.UTC)) // the rule's 17:30, the time moved
	if runs := reminderRuns(t, e, ref); len(runs) != 0 {
		t.Fatalf("%d runs for a time cancelled and the old hour of one moved: %v", len(runs), runs)
	}
	tickAt(e, time.Date(2026, 11, 16, 17, 30, 1, 0, time.UTC)) // 18:30 in Rome
	runs := reminderRuns(t, e, ref)
	if len(runs) != 1 || runs[0]["start"] != "2026-11-16T19:00:00+01:00" || runs[0]["changed_from"] != "2026-11-16" ||
		runs[0]["key"] != "calendar:p/corso.md#corso@2026-11-16T18:00:00Z/30m" || runs[0]["when"] != "in 30 minutes" {
		t.Fatalf("the time moved: %v", runs)
	}

	tickAt(e, time.Date(2026, 11, 23, 16, 40, 1, 0, time.UTC)) // 10 minutes and a second after
	if runs := reminderRuns(t, e, ref); len(runs) != 1 {
		t.Fatal("a reminder older than the window started late")
	}
	tickAt(e, time.Date(2026, 11, 30, 16, 39, 59, 0, time.UTC)) // within the window
	if runs := reminderRuns(t, e, ref); len(runs) != 2 || runs[1]["start"] != "2026-11-30T18:00:00+01:00" {
		t.Fatalf("a reminder within the window: %v", runs)
	}
}

// Across the end of summer time a lead of days keeps the hour of the
// calendar's zone, and an all-day event reminds at remind_at.
func TestCalendarTrigger_SummerTimeAndAllDay(t *testing.T) {
	e, host := newEngine(t, Config{Location: time.UTC})
	host.notes["p/cal.md"] = calendarNoteOf(`calendar: 1
timezone: Europe/Rome
remind_at: "08:30"
events:
  - {title: Volo, id: volo, date: 2026-10-26, time: "10:00", remind: 2d}
  - {title: Consegna, id: consegna, date: 2026-12-03, remind: [1w, 1d]}`)
	host.notes["p/pipelines/remind.md"] = pipelineNote(remindPipeline)
	const ref = "p/pipelines/remind.md"

	// Two days before 10:00 CET is 10:00 CEST, 08:00 UTC; 48 hours before
	// would be 09:00 UTC.
	tickAt(e, time.Date(2026, 10, 24, 7, 59, 59, 0, time.UTC))
	if runs := reminderRuns(t, e, ref); len(runs) != 0 {
		t.Fatalf("a run before 10:00 in Rome: %v", runs)
	}
	tickAt(e, time.Date(2026, 10, 24, 8, 0, 1, 0, time.UTC))
	runs := reminderRuns(t, e, ref)
	if len(runs) != 1 || runs[0]["at"] != "2026-10-24T10:00:00+02:00" || runs[0]["start"] != "2026-10-26T10:00:00+01:00" ||
		runs[0]["when"] != "in 2 days, at 10:00" {
		t.Fatalf("the lead across summer time: %v", runs)
	}

	tickAt(e, time.Date(2026, 11, 26, 7, 30, 1, 0, time.UTC)) // 08:30 in Rome, a week before
	tickAt(e, time.Date(2026, 12, 2, 7, 30, 1, 0, time.UTC))  // the day before
	runs = reminderRuns(t, e, ref)
	if len(runs) != 3 {
		t.Fatalf("%d runs, want 3", len(runs))
	}
	week, day := runs[1], runs[2]
	if week["when"] != "in 7 days" || week["before"] != "1w" || week["at"] != "2026-11-26T08:30:00+01:00" {
		t.Errorf("a week before: %v", week)
	}
	if day["when"] != "tomorrow" || day["start"] != "2026-12-03" || day["all_day"] != true ||
		day["key"] != "calendar:p/cal.md#consegna@2026-12-03/1d" {
		t.Errorf("the day before: %v", day)
	}
}

// A pipeline that names no calendar takes the notes type: calendar of its
// project; one that names them takes those; an event without an id
// starts nothing; a calendar of another project is refused.
func TestCalendarTrigger_TheNotesItTakes(t *testing.T) {
	e, host := newEngine(t, Config{Location: time.UTC})
	event := `calendar: 1
timezone: UTC
events:
  - {title: Con id, id: con-id, date: 2026-11-24, time: "10:00", remind: 0}
  - {title: Senza id, date: 2026-11-24, time: "10:00", remind: 0}`
	host.notes["p/cal.md"] = calendarNoteOf(event)
	host.notes["p/other.md"] = "# Not a calendar note\n\n```calendar\n" + event + "\n```\n"
	host.notes["p/pipelines/all.md"] = pipelineNote(remindPipeline)
	host.notes["p/pipelines/named.md"] = pipelineNote(`
trigger: {on: calendar, calendars: ["[[other]]"]}
nodes: [{id: a, use: starlark, with: {code: "output = 1"}}]
`)
	tickAt(e, time.Date(2026, 11, 24, 10, 0, 1, 0, time.UTC))
	all, named := reminderRuns(t, e, "p/pipelines/all.md"), reminderRuns(t, e, "p/pipelines/named.md")
	if len(all) != 1 || all[0]["note"] != "p/cal.md" || all[0]["when"] != "now" {
		t.Errorf("the pipeline of every calendar: %v", all)
	}
	if len(named) != 1 || named[0]["note"] != "p/other.md" {
		t.Errorf("the pipeline of one calendar: %v", named)
	}

	for _, c := range []struct {
		note  string
		typed bool
		want  []string
	}{
		{"p/cal.md", true, []string{"p/pipelines/all.md"}},
		{"p/other.md", false, []string{"p/pipelines/named.md"}},
		{"p/elsewhere.md", false, nil},
	} {
		got, on, err := e.CalendarPipelines("p", c.note, c.typed)
		slices.Sort(got)
		if err != nil || !on || !slices.Equal(got, c.want) {
			t.Errorf("CalendarPipelines(%s) = %v, %v, %v; want %v", c.note, got, on, err, c.want)
		}
	}
	if _, on, _ := e.CalendarPipelines("q", "q/cal.md", true); on {
		t.Error("project q runs no pipelines")
	}

	p := FromNote("q/pipelines/x.md", "q", "x", []byte(pipelineNote(`
trigger: {on: calendar, calendars: ["[[p/cal]]"]}
nodes: [{id: a, use: starlark, with: {code: "output = 1"}}]
`)), nil)
	if p.Err == nil || !strings.Contains(p.Err.Error(), "is not a note of project q") {
		t.Errorf("a calendar of another project: %v", p.Err)
	}
}

// A tick starts at most maxRemindersPerTick runs of a pipeline; the
// others start at the next tick, within the window.
func TestCalendarTrigger_TheRestAtTheNextTick(t *testing.T) {
	e, host := newEngine(t, Config{Location: time.UTC})
	var b strings.Builder
	b.WriteString("calendar: 1\ntimezone: UTC\nremind: 15m\nevents:\n")
	n := maxRemindersPerTick + 5
	for i := range n {
		fmt.Fprintf(&b, "  - {title: E%d, id: e%d, date: 2026-11-24, time: \"10:00\"}\n", i, i)
	}
	host.notes["p/cal.md"] = calendarNoteOf(b.String())
	host.notes["p/pipelines/remind.md"] = pipelineNote(remindPipeline)
	tickAt(e, time.Date(2026, 11, 24, 9, 45, 1, 0, time.UTC))
	if runs := reminderRuns(t, e, "p/pipelines/remind.md"); len(runs) != maxRemindersPerTick {
		t.Fatalf("%d runs in a tick, want %d", len(runs), maxRemindersPerTick)
	}
	tickAt(e, time.Date(2026, 11, 24, 9, 46, 1, 0, time.UTC))
	if runs := reminderRuns(t, e, "p/pipelines/remind.md"); len(runs) != n {
		t.Fatalf("%d runs after the next tick, want %d", len(runs), n)
	}
}

// The words of when, in the instance's language.
func TestReminderWhen(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	at := func(d string, from int, allDay bool) calendar.Occurrence {
		day, _ := calendar.ParseDate(d)
		return calendar.Occurrence{Start: day, End: day, From: from, AllDay: allDay}
	}
	now := time.Date(2026, 11, 24, 9, 45, 1, 0, rome)
	for _, c := range []struct {
		o          calendar.Occurrence
		lang, want string
	}{
		{at("2026-11-24", 10*60, false), "it", "tra 15 minuti"},
		{at("2026-11-24", 9*60+46, false), "it", "tra un minuto"},
		{at("2026-11-24", 9*60+45, false), "it", "adesso"},
		{at("2026-11-24", 18*60, false), "it", "oggi alle 18:00"},
		{at("2026-11-25", 8*60, false), "it", "domani alle 08:00"},
		{at("2026-11-27", 10*60, false), "it", "tra 3 giorni, alle 10:00"},
		{at("2026-11-24", 0, true), "it", "oggi"},
		{at("2026-11-25", 0, true), "de", "morgen"},
		{at("2026-12-01", 0, true), "fr", "dans 7 jours"},
		{at("2026-11-24", 10*60, false), "es", "en 15 minutos"},
	} {
		if got := reminderWhen(c.o, rome, now, c.lang); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.lang, c.o.Start, got, c.want)
		}
	}
}

// The trigger's calendars: links of the project's notes, only for the
// calendar trigger.
func TestParse_CalendarTrigger(t *testing.T) {
	s, err := Parse(`
trigger: {on: calendar, calendars: ["[[redazione/calendario]]", " [[redazione/calendario]] ", corsi]}
nodes: [{id: a, use: starlark, with: {code: "output = 1"}}]
`, nil)
	if err != nil || !slices.Equal(s.Trigger.Calendars, []string{"[[redazione/calendario]]", "corsi"}) {
		t.Fatalf("%v, %v", s, err)
	}
	if paths, err := calendarPaths(s.Trigger.Calendars, "redazione"); err != nil ||
		!slices.Equal(paths, []string{"redazione/calendario.md", "redazione/corsi.md"}) {
		t.Errorf("the paths: %v, %v", paths, err)
	}
	many := make([]string, MaxCalendars+1)
	for i := range many {
		many[i] = fmt.Sprintf("c%d", i)
	}
	for src, want := range map[string]string{
		`{on: schedule, every: "day 09:00", calendars: [x]}`:            "calendars is for the calendar trigger",
		`{on: calendar, calendars: ["../x"]}`:                           "is a calendar note of the project",
		`{on: calendar, calendars: ["{{ trigger.x }}"]}`:                "is a calendar note of the project",
		`{on: calendar, calendars: [` + strings.Join(many, ", ") + `]}`: "at most 20 notes",
	} {
		_, err := Parse("trigger: "+src+"\nnodes: [{id: a, use: starlark, with: {code: \"output = 1\"}}]\n", nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
}
