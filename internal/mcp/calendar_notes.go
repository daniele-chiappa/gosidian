package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/views"
)

// maxCalendarProblemsNoted caps the problems of one calendar in a call's
// note.
const maxCalendarProblemsNoted = 5

// noteCalendarProblems leaves a note on the current tool call for each
// ```calendar block of the note just written that does not read (IMP-240),
// with the problems on the note's own lines. Like the diagrams' notes, it
// warns and does not refuse: the lint rule calendar-invalid lists the
// block until it is fixed. Then, when a calendar writes reminders,
// noteUnsentReminders.
func (s *Server) noteCalendarProblems(ctx context.Context, rel string, content []byte) {
	if !strings.HasSuffix(strings.ToLower(rel), ".md") {
		return
	}
	blocks := calendar.Find(content)
	if len(blocks) == 0 {
		return
	}
	linked := s.calendarLinks != nil && s.calendarLinks(rel)
	this := views.Context{This: views.ThisFields(rel, parser.ParseFrontmatterFields(parser.FrontmatterRawForPath(rel, content)))}
	reminders := false
	for _, b := range blocks {
		c, problems := calendar.Parse(b.Src)
		reminders = reminders || c.HasReminders()
		problems = append(problems, views.SourceProblems(c, this)...)
		if linked {
			problems = append(problems, c.WithoutID()...)
		}
		if len(problems) == 0 {
			continue
		}
		msgs := make([]string, 0, maxCalendarProblemsNoted+1)
		for i, p := range problems {
			if i == maxCalendarProblemsNoted {
				msgs = append(msgs, fmt.Sprintf("%d more", len(problems)-i))
				break
			}
			if p.Line > 0 {
				msgs = append(msgs, fmt.Sprintf("line %d: %s", b.Line+p.Line, p.Msg))
			} else {
				msgs = append(msgs, p.Msg)
			}
		}
		addCallNote(ctx, fmt.Sprintf(
			"%s: the ```calendar block at line %d has problems (%s). The note is saved as written; fix the block with memory_edit (the format: bootstrap capabilities.calendars).",
			rel, b.Line, strings.Join(msgs, "; ")))
	}
	if reminders {
		s.noteUnsentReminders(ctx, rel, content)
	}
}

// noteCalendarReminders is noteUnsentReminders for a note read, when one of
// its calendars writes reminders.
func (s *Server) noteCalendarReminders(ctx context.Context, rel string, content []byte) {
	for _, b := range calendar.Find(content) {
		if c, _ := calendar.Parse(b.Src); c.HasReminders() {
			s.noteUnsentReminders(ctx, rel, content)
			return
		}
	}
}

// noteUnsentReminders leaves a note on the current tool call when the
// calendars of note rel write reminders that nothing sends (IMP-240's
// reminders): the server runs no pipelines, its project does not, or no
// pipeline on: calendar of the project takes the note. An agent then does
// not promise a message that never comes.
func (s *Server) noteUnsentReminders(ctx context.Context, rel string, content []byte) {
	project, _, _ := strings.Cut(rel, "/")
	why := ""
	if s.pipelines == nil {
		why = "this server runs no pipelines"
	} else {
		typed := parser.HasType(parser.FrontmatterRawForPath(rel, content), calendar.NoteType)
		ps, on, err := s.pipelines.CalendarPipelines(project, rel, typed)
		switch {
		case err != nil:
			return
		case !on:
			why = fmt.Sprintf("project %s runs no pipelines", project)
		case len(ps) > 0:
			return
		default:
			why = fmt.Sprintf("no pipeline on: calendar of project %s takes this note", project)
		}
	}
	addCallNote(ctx, fmt.Sprintf("%s: its calendar writes reminders, and %s: nobody is told when they come. memory_calendar still gives them; do not promise a message.", rel, why))
}

// SetCalendarLinks tells the server which notes have a calendar link
// (IMP-240): a write of one, and the lint, ask for the ids of its events.
func (s *Server) SetCalendarLinks(has func(path string) bool) { s.calendarLinks = has }
