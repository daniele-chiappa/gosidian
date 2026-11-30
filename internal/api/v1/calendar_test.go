package v1

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
)

// POST /api/v1/calendar gives the times of a note's calendars, or of a
// calendar not saved yet, the repeats computed by the server (IMP-240).
func TestCalendar_Times(t *testing.T) {
	f := newNotesFixture(t)
	f.seedNote(t, "Alpha/courses.md", "---\ntype: calendar\n---\n\n```calendar\ntimezone: Europe/Rome\nevents:\n"+
		"  - {title: Lesson, date: 2026-11-23, time: 18:00-19:30, repeat: week, skip: [2026-11-30]}\n```\n")
	read := func(body string) (int, calendarResponse) {
		t.Helper()
		w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar", body, nil)
		var out calendarResponse
		if w.code == http.StatusOK {
			if err := json.NewDecoder(strings.NewReader(w.body)).Decode(&out); err != nil {
				t.Fatalf("decode: %v (%s)", err, w.body)
			}
		}
		return w.code, out
	}
	code, out := read(`{"path": "Alpha/courses.md", "from": "2026-11-23", "to": "2026-12-07"}`)
	if code != http.StatusOK || len(out.Calendars) != 1 || out.Calendars[0].Line != 5 || out.Calendars[0].Timezone != "Europe/Rome" {
		t.Fatalf("status %d, %+v", code, out)
	}
	var starts []string
	for _, tm := range out.Calendars[0].Times {
		starts = append(starts, tm.Start)
	}
	if got := strings.Join(starts, " "); got != "2026-11-23T18:00:00+01:00 2026-12-07T18:00:00+01:00" {
		t.Errorf("times: %s", got)
	}

	// The editor's YAML, not saved: its problems come back with the times.
	code, out = read(`{"yaml": "events:\n  - {title: Draft, date: 2026-11-25, repeat: {every: week, on: mon}}\n", "line": 9, "from": "2026-11-23", "to": "2026-12-07"}`)
	if code != http.StatusOK || len(out.Calendars) != 1 || out.Calendars[0].Line != 9 || len(out.Calendars[0].Problems) != 1 || len(out.Calendars[0].Times) != 2 {
		t.Errorf("unsaved: status %d, %+v", code, out)
	}

	for body, want := range map[string]int{
		`{"path": "Alpha/courses.md", "from": "2026-11-32", "to": "2026-12-07"}`: http.StatusBadRequest,
		`{"path": "Alpha/courses.md", "from": "2026-12-07", "to": "2026-11-23"}`: http.StatusBadRequest,
		`{"path": "Alpha/courses.md", "from": "2026-01-01", "to": "2040-01-01"}`: http.StatusBadRequest,
		`{"from": "2026-11-23", "to": "2026-12-07"}`:                             http.StatusBadRequest,
		`{"path": "Alpha/none.md", "from": "2026-11-23", "to": "2026-12-07"}`:    http.StatusNotFound,
	} {
		if code, _ := read(body); code != want {
			t.Errorf("%s: status %d, want %d", body, code, want)
		}
	}
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/calendar", "", nil); w.code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", w.code)
	}
}

// The rows a calendar's sources bring come with its times (IMP-240, F4),
// read with the reader's scope: a row of a project the reader cannot see
// is not there. this is the note the calendar is of, the YAML not saved
// too; a row the reader may write is movable.
func TestCalendar_Rows(t *testing.T) {
	f := newNotesFixture(t)
	f.seedNote(t, "Alpha/plans/a.md", "---\ntitle: Plan A\ncal: \"[[Alpha/cal]]\"\ndue: 2026-11-24\nuntil: 2026-11-26\n---\n")
	f.seedNote(t, "Alpha/plans/x.md", "---\ntitle: Plan X\ndue: 2026-11-25\n---\n")
	f.seedNote(t, "Beta/plans/b.md", "---\ntitle: Plan B\ndue: 2026-11-25\n---\n")
	yaml := "calendar: 1\nevents: []\nsources:\n  - {from: Alpha/plans, date: due, end: until, where: [cal contains this]}\n  - {from: Beta/plans, date: due}\n"
	f.seedNote(t, "Alpha/cal.md", "---\ntype: calendar\n---\n\n```calendar\n"+yaml+"```\n")
	rows := func(bearer, body string) (string, []string) {
		t.Helper()
		var w *recorder
		if bearer == "" {
			w = f.doAuthRecorder(http.MethodPost, "/api/v1/calendar", body, nil)
		} else {
			w = f.req(t, http.MethodPost, "/api/v1/calendar", body, bearer)
		}
		var out calendarResponse
		if w.code != http.StatusOK || json.Unmarshal([]byte(w.body), &out) != nil || len(out.Calendars) != 1 {
			t.Fatalf("%s: %d %s", body, w.code, w.body)
		}
		var got []string
		for _, tm := range out.Calendars[0].Times {
			s := tm.Row + "@" + tm.Start + ".." + tm.End + ":" + tm.Field + "/" + tm.EndField
			if tm.Movable {
				s += " movable " + tm.DateValue + "/" + tm.EndValue
			}
			got = append(got, s)
		}
		var problems []string
		for _, p := range out.Calendars[0].Problems {
			problems = append(problems, p.Msg)
		}
		return strings.Join(got, " "), problems
	}
	const range_ = `"from": "2026-11-23", "to": "2026-11-29"`
	got, problems := rows("", `{"path": "Alpha/cal.md", `+range_+`}`)
	if want := "Alpha/plans/a.md@2026-11-24..2026-11-26:due/until movable 2026-11-24/2026-11-26 Beta/plans/b.md@2026-11-25..:due/ movable 2026-11-25/"; got != want || len(problems) > 0 {
		t.Errorf("owner:\n got %s %v\nwant %s", got, problems, want)
	}
	// The editor's YAML of the note: this is the note.
	quoted, _ := json.Marshal(yaml)
	if got2, _ := rows("", `{"yaml": `+string(quoted)+`, "path": "Alpha/cal.md", `+range_+`}`); got2 != got {
		t.Errorf("unsaved, with its note: %s", got2)
	}
	// Without its note, this is nothing: the source says so.
	if _, problems := rows("", `{"yaml": `+string(quoted)+`, `+range_+`}`); len(problems) != 1 || !strings.Contains(problems[0], "this") {
		t.Errorf("unsaved, without a note: %v", problems)
	}
	// A member who reads Alpha only sees none of Beta's rows.
	f.setVisibility(t, "Alpha", projects.VisibilityInternal)
	f.setVisibility(t, "Beta", projects.VisibilityPrivate)
	_, bobBearer := f.memberUser(t, "bob")
	if got, _ := rows(bobBearer, `{"path": "Alpha/cal.md", `+range_+`}`); strings.Contains(got, "Beta") || !strings.Contains(got, "Alpha/plans/a.md") {
		t.Errorf("bob: %s", got)
	}
}
