package mcp

import (
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/auth"
)

const ingestICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nX-WR-CALNAME:Turni\r\nX-WR-TIMEZONE:Europe/Rome\r\n" +
	"BEGIN:VEVENT\r\nUID:a@example.org\r\nSUMMARY:Riunione\r\nDTSTART;TZID=Europe/Rome:20261124T100000\r\nDTEND;TZID=Europe/Rome:20261124T110000\r\n" +
	"RRULE:FREQ=WEEKLY;COUNT=4\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\n" +
	"BEGIN:VALARM\r\nACTION:EMAIL\r\nTRIGGER:-P1D\r\nEND:VALARM\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:b@example.org\r\nSUMMARY:Ferie\r\nDTSTART;VALUE=DATE:20261228\r\nDTEND;VALUE=DATE:20270102\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestIngest_ICSMakesACalendarNote(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})

	// A dry run says what comes in and writes nothing.
	dry := ingestOut(t, s, ctx, map[string]any{"project": "team", "data": b64(ingestICS), "filename": "turni.ics", "dry_run": true})
	imp, _ := dry["import"].(map[string]any)
	if dry["kind"] != "calendar" || dry["dry_run"] != true || imp["added"] != float64(2) || dry["path"] != "team/turni.md" {
		t.Fatalf("dry run: %v", dry)
	}
	if left, _ := imp["left_out"].([]any); len(left) != 1 || left[0].(map[string]any)["code"] != "alarm_kind" {
		t.Errorf("left out: %v", imp["left_out"])
	}
	if _, err := s.vault.Load("team/turni.md"); err == nil {
		t.Fatal("a dry run wrote the note")
	}

	out := ingestOut(t, s, ctx, map[string]any{"project": "team", "data": b64(ingestICS), "filename": "turni.ics"})
	if out["created"] != true || out["etag"] == nil {
		t.Fatalf("import: %v", out)
	}
	note, err := s.vault.Load("team/turni.md")
	if err != nil {
		t.Fatal(err)
	}
	body := string(note.Content)
	for _, want := range []string{
		"---\ntitle: \"Turni\"\ntype: calendar\ntags: [team]\n---\n\n```calendar\ncalendar: 1\ntitle: Turni\ntimezone: Europe/Rome\n",
		"  - title: Riunione\n    id: riunione\n    date: 2026-11-24\n    time: 10:00-11:00\n    repeat: {every: week, times: 4}\n    remind: 15m\n",
		"  - title: Ferie\n    id: ferie\n    from: 2026-12-28\n    to: 2027-01-01\n```\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}

	// Again into the same note: nothing new.
	again := ingestOut(t, s, ctx, map[string]any{"project": "team", "data": b64(ingestICS), "filename": "turni.ics", "as": "calendar"})
	imp, _ = again["import"].(map[string]any)
	if again["created"] != false || imp["added"] != float64(0) || imp["already"] != float64(2) {
		t.Errorf("again: %v", again)
	}
}

func TestIngest_ICSIntoANoteWithoutCalendar(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	if err := s.vault.Save("team/meeting.md", []byte("---\ntitle: Meeting\n---\n\n# Meeting\n")); err != nil {
		t.Fatal(err)
	}
	out := ingestOut(t, s, ctx, map[string]any{"project": "team", "data": b64(ingestICS), "filename": "x.ics", "note_path": "team/meeting.md"})
	imp, _ := out["import"].(map[string]any)
	if out["created"] != false || imp["new_block"] != true || imp["block"] != float64(7) {
		t.Fatalf("%v", out)
	}
	note, _ := s.vault.Load("team/meeting.md")
	if !strings.HasPrefix(string(note.Content), "---\ntitle: Meeting\n---\n\n# Meeting\n\n```calendar\n") {
		t.Errorf("%s", note.Content)
	}
}

func TestIngest_ICSAsAttachmentAndErrors(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	out := ingestOut(t, s, ctx, map[string]any{"project": "team", "data": b64(ingestICS), "filename": "turni.ics", "as": "attachment"})
	if out["kind"] != "attachment" || !strings.HasSuffix(out["path"].(string), ".ics") {
		t.Errorf("attachment: %v", out)
	}
	for _, args := range []map[string]any{
		{"project": "team", "data": b64("not a calendar"), "filename": "x.ics"},
		{"project": "team", "data": b64(ingestICS), "filename": "x.ics", "note_path": "team/x.html"},
		{"project": "team", "data": b64("a,b\n"), "filename": "x.csv", "as": "calendar"},
	} {
		res, _ := s.handleIngest(ctx, call(args))
		if !res.IsError {
			t.Errorf("%v: %s", args, resultText(t, res))
		}
	}
}
