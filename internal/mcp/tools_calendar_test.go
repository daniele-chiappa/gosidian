package mcp

import (
	"context"
	"slices"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/calendar"
)

const calendarNote = "---\ntitle: Courses\ntype: calendar\n---\n\n```calendar\ntimezone: Europe/Rome\nevents:\n" +
	"  - title: Lesson\n    id: lesson\n    date: 2026-11-23\n    time: 18:00-19:30\n" +
	"    repeat: {every: week, on: [mon, thu]}\n    skip: [2026-11-26]\n    note: \"[[p/programme]]\"\n" +
	"    changes:\n      - {date: 2026-11-30, move: 2026-12-01}\n" +
	"  - title: Festival\n    from: 2026-12-03\n    to: 2026-12-06\n```\n"

// memory_calendar shows only to a token that can read a note type:
// calendar (ADR-040), and gives the times of the calendars in order, the
// repeats computed; memory_get says them; a block with problems leaves a
// notice on the write.
func TestCalendar_ToolGetAndNotices(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	write := func(path, content string) *mcplib.CallToolResult {
		t.Helper()
		req := call(map[string]any{"path": path, "content": content})
		req.Params.Name = "memory_create"
		res, err := callNotesMiddleware(s.handleCreate)(ctx, req)
		if err != nil || res == nil || res.IsError {
			t.Fatalf("create %s: %v %+v", path, err, res)
		}
		return res
	}
	listed := func() bool {
		var names []string
		for _, tl := range s.filterToolsByProfile(ctx, []mcplib.Tool{{Name: "memory_calendar"}, {Name: "memory_get"}}) {
			names = append(names, tl.Name)
		}
		return slices.Contains(names, "memory_calendar")
	}
	if listed() {
		t.Error("memory_calendar is listed without any note type: calendar")
	}
	write("p/programme.md", "# Programme\n")
	if res := write("p/courses.md", calendarNote); len(resultNoticesOrNil(t, res)) != 0 {
		t.Errorf("a valid calendar got notices: %v", resultNoticesOrNil(t, res))
	}
	if !listed() {
		t.Error("memory_calendar is not listed with a note type: calendar")
	}
	// A calendar in a note of another type, read when named.
	write("p/diary.md", "# Diary\n\n```calendar\nevents:\n  - {title: Dentist, date: 2026-12-02, time: \"09:00\"}\n```\n")

	res, err := s.handleCalendar(ctx, call(map[string]any{"from": "2026-11-23", "to": "2026-12-04"}))
	if err != nil || res.IsError {
		t.Fatalf("calendar: %v %+v", err, res)
	}
	var got struct {
		Times []struct {
			Note, Title, Start, End string
			Line                    int
			AllDay                  bool   `json:"all_day"`
			Changed                 string `json:"changed_from"`
		} `json:"times"`
		Count int `json:"count"`
		Notes int `json:"notes"`
	}
	decodeResult(t, res, &got)
	var lines []string
	for _, tm := range got.Times {
		lines = append(lines, tm.Title+" "+tm.Start+" "+tm.End+" "+tm.Changed)
	}
	want := []string{
		"Lesson 2026-11-23T18:00:00+01:00 2026-11-23T19:30:00+01:00 ",
		// 11-26 skipped, 11-30 moved to 12-01
		"Lesson 2026-12-01T18:00:00+01:00 2026-12-01T19:30:00+01:00 2026-11-30",
		// A day without hours comes first on its day.
		"Festival 2026-12-03 2026-12-06 ",
		"Lesson 2026-12-03T18:00:00+01:00 2026-12-03T19:30:00+01:00 ",
	}
	if !slices.Equal(lines, want) || got.Notes != 1 {
		t.Errorf("times (%d notes):\n%s\nwant\n%s", got.Notes, strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if got.Times[0].Note != "p/courses.md" || got.Times[0].Line != 6 {
		t.Errorf("first time's note and line: %+v", got.Times[0])
	}

	res, _ = s.handleCalendar(ctx, call(map[string]any{"from": "2026-12-02", "to": "2026-12-02", "notes": []any{"p/diary.md"}}))
	got.Times = nil
	decodeResult(t, res, &got)
	if len(got.Times) != 1 || got.Times[0].Title != "Dentist" || got.Times[0].End != "" {
		t.Errorf("named note: %+v", got.Times)
	}
	for _, bad := range []map[string]any{{"from": "2026-12-32"}, {"from": "2026-12-05", "to": "2026-12-01"}, {"from": "2026-01-01", "to": "2040-01-01"}} {
		if res, _ := s.handleCalendar(ctx, call(bad)); !res.IsError {
			t.Errorf("%v is not refused", bad)
		}
	}

	// memory_get says the calendar; the link of the event is a backlink.
	res, _ = s.handleGet(ctx, call(map[string]any{"path": "p/courses.md"}))
	var note struct {
		Calendars []struct {
			Line   int    `json:"line"`
			Events int    `json:"events"`
			Text   string `json:"text"`
		} `json:"calendars"`
	}
	decodeResult(t, res, &note)
	if len(note.Calendars) != 1 || note.Calendars[0].Events != 2 || !strings.Contains(note.Calendars[0].Text, "Lesson [lesson] — every week on Mon, Thu") {
		t.Errorf("calendars = %+v", note.Calendars)
	}
	back, err := s.index.Backlinks("p/programme.md", nil)
	if err != nil || len(back) != 1 || back[0].Path != "p/courses.md" {
		t.Errorf("backlinks of the event's note: %+v %v", back, err)
	}

	bad := write("p/bad.md", "# Bad\n\n```calendar\nevents:\n  - title: Lesson\n    date: 2026-11-25\n    repeat: {every: week, on: [mon]}\n```\n")
	if n := strings.Join(resultNoticesOrNil(t, bad), " "); !strings.Contains(n, "block at line 3") || !strings.Contains(n, "line 7:") {
		t.Errorf("notice %q", n)
	}
}

// resultNoticesOrNil is the call's notices, nil without any.
func resultNoticesOrNil(t *testing.T, res *mcplib.CallToolResult) []string {
	t.Helper()
	if obj, ok := structuredObject(res.StructuredContent); !ok || obj[noticesField] == nil {
		return nil
	}
	return resultNotices(t, res)
}

// memory_calendar gives the rows a calendar's sources bring among its
// times, each with its note, source and field, and no event (IMP-240, F4).
func TestCalendar_ToolRows(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	for path, content := range map[string]string{
		"p/plans/a.md": "---\ntitle: Plan A\nstatus: open\ndue: 2026-11-24\n---\n",
		"p/plans/b.md": "---\ntitle: Plan B\nstatus: done\ndue: 2026-11-25\n---\n",
		"p/dates.md":   "---\ntitle: Dates\ntype: calendar\n---\n\n```calendar\ntimezone: Europe/Rome\nevents:\n  - {title: Review, date: 2026-11-24, time: \"09:00\"}\nsources:\n  - {from: p/plans, date: due, where: [status = open]}\n```\n",
	} {
		req := call(map[string]any{"path": path, "content": content})
		req.Params.Name = "memory_create"
		if res, err := callNotesMiddleware(s.handleCreate)(ctx, req); err != nil || res.IsError {
			t.Fatalf("create %s: %v %+v", path, err, res)
		}
	}
	res, err := s.handleCalendar(ctx, call(map[string]any{"from": "2026-11-23", "to": "2026-11-29"}))
	if err != nil || res.IsError {
		t.Fatalf("calendar: %v %+v", err, res)
	}
	var got struct {
		Times []map[string]any `json:"times"`
	}
	decodeResult(t, res, &got)
	if len(got.Times) != 2 {
		t.Fatalf("times: %+v", got.Times)
	}
	row, ev := got.Times[0], got.Times[1]
	if row["row"] != "p/plans/a.md" || row["source"] != float64(0) || row["field"] != "due" || row["start"] != "2026-11-24" || row["title"] != "Plan A" || row["note"] != "p/dates.md" {
		t.Errorf("row: %+v", row)
	}
	if _, has := row["event"]; has {
		t.Errorf("a row with an event: %+v", row)
	}
	if _, has := row["movable"]; has {
		t.Errorf("movable is for the web UI: %+v", row)
	}
	if ev["title"] != "Review" || ev["start"] != "2026-11-24T09:00:00+01:00" {
		t.Errorf("event: %+v", ev)
	}
	// The index of an event in its block is the web UI editor's (IMP-246).
	if _, has := ev["event"]; has {
		t.Errorf("an event with its index: %+v", ev)
	}
}

// Across notes the times keep a calendar's order: a day without hours
// before an hour at 00:00 of that day, whatever the notes' paths (IMP-246).
func TestCalendar_ToolDayFirstAcrossNotes(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	for path, event := range map[string]string{
		"p/a.md": "{title: Midnight, date: 2026-11-24, time: \"00:00\"}",
		"p/b.md": "{title: Fair, date: 2026-11-24}",
	} {
		req := call(map[string]any{"path": path, "content": "---\ntype: calendar\n---\n\n```calendar\ntimezone: Europe/Rome\nevents:\n  - " + event + "\n```\n"})
		req.Params.Name = "memory_create"
		if res, err := callNotesMiddleware(s.handleCreate)(ctx, req); err != nil || res.IsError {
			t.Fatalf("create %s: %v %+v", path, err, res)
		}
	}
	res, err := s.handleCalendar(ctx, call(map[string]any{"from": "2026-11-24", "to": "2026-11-24"}))
	if err != nil || res.IsError {
		t.Fatalf("calendar: %v %+v", err, res)
	}
	var got struct {
		Times []struct{ Title string } `json:"times"`
	}
	decodeResult(t, res, &got)
	if len(got.Times) != 2 || got.Times[0].Title != "Fair" || got.Times[1].Title != "Midnight" {
		t.Errorf("times: %+v", got.Times)
	}
}

// The example the bootstrap gives an agent reads without a problem.
func TestCalendarCapabilityExampleReads(t *testing.T) {
	if _, problems := calendar.Parse(calendarCapability().Example); len(problems) > 0 {
		t.Errorf("the example: %v", problems)
	}
}
