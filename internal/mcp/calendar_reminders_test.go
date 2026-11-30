package mcp

import (
	"context"
	"strings"
	"testing"
)

// callNotesOf runs do in a call's context and gives the notes it left.
func callNotesOf(do func(ctx context.Context)) []string {
	notes := &callNotes{}
	do(context.WithValue(context.Background(), callNotesKey{}, notes))
	return notes.list
}

// reminderNotes are the notes about reminders nobody sends.
func reminderNotes(list []string) []string {
	var out []string
	for _, n := range list {
		if strings.Contains(n, "writes reminders") {
			out = append(out, n)
		}
	}
	return out
}

const remindCalendar = "---\ntype: calendar\n---\n\n```calendar\ncalendar: 1\nevents:\n" +
	"  - {title: Riunione, id: riunione, date: 2026-11-24, time: \"10:00\", remind: 15m}\n```\n"

// A calendar whose reminders no pipeline sends says so when it is written
// and read, so that an agent does not promise a message; once a pipeline
// on: calendar takes it, it no longer does.
func TestCalendarReminders_SaidWhenNobodySendsThem(t *testing.T) {
	s, _ := pipelineServer(t)
	create := func(path, content string) []string {
		return callNotesOf(func(ctx context.Context) {
			if res, err := s.handleCreate(ctx, call(map[string]any{"path": path, "content": content})); err != nil || res.IsError {
				t.Fatalf("create %s: %v %+v", path, err, res)
			}
		})
	}
	get := func(path string) []string {
		return callNotesOf(func(ctx context.Context) {
			if res, err := s.handleGet(ctx, call(map[string]any{"path": path})); err != nil || res.IsError {
				t.Fatalf("get %s: %v %+v", path, err, res)
			}
		})
	}
	const nobody = "no pipeline on: calendar of project p takes this note"
	if got := reminderNotes(create("p/cal.md", remindCalendar)); len(got) != 1 || !strings.Contains(got[0], nobody) {
		t.Errorf("the write: %q", got)
	}
	if got := reminderNotes(get("p/cal.md")); len(got) != 1 || !strings.Contains(got[0], nobody) {
		t.Errorf("the read: %q", got)
	}
	if got := reminderNotes(create("q/cal.md", remindCalendar)); len(got) != 1 || !strings.Contains(got[0], "project q runs no pipelines") {
		t.Errorf("a project without pipelines: %q", got)
	}
	if got := reminderNotes(create("p/quiet.md", strings.ReplaceAll(remindCalendar, ", remind: 15m", ""))); len(got) != 0 {
		t.Errorf("a calendar without reminders: %q", got)
	}

	create("p/pipelines/remind.md", "---\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: calendar}\n"+
		"nodes: [{id: a, use: note.read, with: {path: cal.md}}]\n```\n")
	if got := reminderNotes(get("p/cal.md")); len(got) != 0 {
		t.Errorf("a calendar a pipeline takes: %q", got)
	}
	// One that is not type: calendar is taken only when a pipeline names it.
	plain := strings.Replace(remindCalendar, "type: calendar", "title: Plain", 1)
	if got := reminderNotes(create("p/plain-cal.md", plain)); len(got) != 1 {
		t.Errorf("a note not type: calendar: %q", got)
	}
	// A tag type:calendar without the key is the type, as for the trigger,
	// which finds the note with the index (IMP-246).
	tagged := strings.Replace(remindCalendar, "type: calendar", "tags: [type:calendar]", 1)
	if got := reminderNotes(create("p/tagged-cal.md", tagged)); len(got) != 0 {
		t.Errorf("a note tagged type:calendar: %q", got)
	}

	off, _, _ := newTestServer(t)
	if got := reminderNotes(callNotesOf(func(ctx context.Context) {
		off.handleCreate(ctx, call(map[string]any{"path": "p/cal.md", "content": remindCalendar}))
	})); len(got) != 1 || !strings.Contains(got[0], "this server runs no pipelines") {
		t.Errorf("a server without pipelines: %q", got)
	}
}

// BenchmarkWriteCalendarNotes is what a write of a note without a calendar
// pays for the calendars' notes: a note of 20 KB with a frontmatter.
func BenchmarkWriteCalendarNotes(b *testing.B) {
	s := &Server{}
	content := []byte("---\ntitle: Plain\ntags: [a, b]\nstatus: open\n---\n\n" + strings.Repeat("A line of text, with [[a link]] and `code`.\n", 480))
	ctx := context.Background()
	for b.Loop() {
		s.noteCalendarProblems(ctx, "p/plain.md", content)
	}
}
