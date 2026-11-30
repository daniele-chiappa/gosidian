package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/views"
)

// maxCalendarIssues caps the issues of one calendar.
const maxCalendarIssues = 10

// checkCalendars reports the ```calendar blocks (IMP-240) that do not read
// as a calendar of the format, on the line of their problem, and the notes
// type: calendar without exactly one block; in a note with a calendar
// link, the events without an id.
func checkCalendars(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	issue := func(path string, line int, msg string) {
		issues = append(issues, Issue{
			Severity: SeverityWarning, File: path, Line: line, Rule: "calendar-invalid", Message: msg,
			FixHint: "the format and its examples: docs/calendars.md; the problem's line is in the note",
		})
	}
	for _, n := range notes {
		if !strings.HasSuffix(strings.ToLower(n.Path), ".md") {
			continue
		}
		blocks := calendar.Find(n.Content)
		raw := rawFrontmatter(n)
		fm := parser.ParseFrontmatterFields(raw)
		// type: calendar as memory_calendar finds it, by the index's rule
		// (IMP-246, every type since IMP-247).
		if noteHasType(raw, calendar.NoteType) && len(blocks) != 1 {
			issue(n.Path, 0, fmt.Sprintf("a note type: calendar holds one ```calendar block, this one %d", len(blocks)))
		}
		if len(blocks) == 0 {
			continue
		}
		linked := l.hasCalendarLink != nil && l.hasCalendarLink(n.Path)
		this := views.Context{This: views.ThisFields(n.Path, fm)}
		for _, b := range blocks {
			c, problems := calendar.Parse(b.Src)
			problems = append(problems, views.SourceProblems(c, this)...)
			if linked {
				problems = append(problems, c.WithoutID()...)
			}
			for i, p := range problems {
				if i == maxCalendarIssues {
					issue(n.Path, b.Line, fmt.Sprintf("the calendar at line %d has %d more problems", b.Line, len(problems)-i))
					break
				}
				line := b.Line
				if p.Line > 0 {
					line += p.Line
				}
				issue(n.Path, line, fmt.Sprintf("the calendar at line %d: %s", b.Line, p.Msg))
			}
		}
	}
	return issues, nil
}
