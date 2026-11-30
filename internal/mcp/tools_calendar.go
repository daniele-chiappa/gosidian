package mcp

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/views"
)

// The calendars' times for the agents (IMP-240, ADR-041): the days of the
// events of the notes type: calendar, or of the notes named, computed by
// the server, so that an agent never works a repeat out by itself.

const (
	calendarDefaultDays  = 14
	calendarDefaultLimit = 200
	calendarMaxLimit     = 2000
	// calendarMaxNotes caps the notes one call reads.
	calendarMaxNotes = 200
	// calendarMaxProblems caps the problems a call lists.
	calendarMaxProblems = 20
)

func (s *Server) registerCalendarTool() {
	s.impl.AddTool(mcp.NewTool("memory_calendar",
		mcp.WithDescription("The times of the calendars' events from one day to another, in order, the days of the repeated ones computed by the server (rules, days and periods skipped, cycles, times changed): never work a repeat out yourself. "+
			"It reads the notes type: calendar you can read (of project, if given), or the notes you name; their ```calendar blocks hold the events (bootstrap capabilities.calendars). "+
			"Each time: note, line (of its block), title, id, start and end (a day YYYY-MM-DD for an event without hours, end its last day; otherwise the time with the calendar's offset), all_day, place, link, text, tags, repeats, changed_from (the day the rule gave a time moved or changed), reminders (when they go); "+
			"a row of a database a calendar's sources bring has row (its note), source, field and end_field (of its days) instead of an event. "+
			"To change an event, edit its YAML in the note: a single time is changed with changes: [{date: <the day the rule gives>, move, time, cancel}]; a row, its field."),
		mcp.WithString("from", mcp.Description("First day, YYYY-MM-DD; default today, in the instance's zone.")),
		mcp.WithString("to", mcp.Description("Last day, included, YYYY-MM-DD; default from plus 13 days (two weeks). At most ten years after from.")),
		mcp.WithString("project", mcp.Description("Only the notes type: calendar of this project. "+scopedProjectNote)),
		mcp.WithArray("notes", mcp.Description("Vault paths of the notes to read instead, of any type (a ```calendar block may live in any note); at most 200."), mcp.WithStringItems()),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("Most times returned, the first ones (default %d, max %d); truncated says when there were more.", calendarDefaultLimit, calendarMaxLimit))),
	), s.handleCalendar)
}

type calendarTime struct {
	Note string `json:"note"`
	Line int    `json:"line"`
	calendar.Time
}

type calendarProblem struct {
	Note string `json:"note"`
	Line int    `json:"line"`
	Msg  string `json:"message"`
}

func (s *Server) handleCalendar(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	tok, errRes := s.authorizeRead(ctx)
	if errRes != nil {
		return errRes, nil
	}
	from := calendar.DateOf(clock.Now())
	if v := strings.TrimSpace(req.GetString("from", "")); v != "" {
		d, ok := calendar.ParseDate(v)
		if !ok {
			return mcp.NewToolResultErrorf("from %q is a day, YYYY-MM-DD", v), nil
		}
		from = d
	}
	to := from.AddDays(calendarDefaultDays - 1)
	if v := strings.TrimSpace(req.GetString("to", "")); v != "" {
		d, ok := calendar.ParseDate(v)
		if !ok {
			return mcp.NewToolResultErrorf("to %q is a day, YYYY-MM-DD", v), nil
		}
		to = d
	}
	if to.Before(from) {
		return mcp.NewToolResultErrorf("to (%s) is before from (%s)", to, from), nil
	}
	if from.DaysTo(to) >= calendar.MaxRangeDays {
		return mcp.NewToolResultError("from and to are at most ten years apart: ask for a shorter range"), nil
	}
	limit := limitArg(ctx, req, calendarDefaultLimit, calendarMaxLimit)
	paths, more, errRes := s.calendarNotes(tok, req)
	if errRes != nil {
		return errRes, nil
	}
	times := []calendarTime{}
	var problems []calendarProblem
	truncated := false
	for _, p := range paths {
		note, err := s.vault.Load(p)
		if err != nil {
			problems = append(problems, calendarProblem{Note: p, Msg: "the note does not read: " + err.Error()})
			continue
		}
		var rows calendar.Rows
		if s.index != nil {
			rows = views.CalendarRows(s.viewContext(tok, p, note.Content), s.viewQuery(tok))
		}
		for _, bt := range calendar.NoteTimes(note.Content, from, to, limit, rows) {
			truncated = truncated || bt.Truncated
			for _, pr := range bt.Problems {
				line := bt.Line
				if pr.Line > 0 {
					line += pr.Line
				}
				problems = append(problems, calendarProblem{Note: p, Line: line, Msg: pr.Msg})
			}
			for _, t := range bt.Times {
				t.Event = nil // the index in its block is the web UI editor's (IMP-246)
				times = append(times, calendarTime{Note: p, Line: bt.Line, Time: t})
			}
		}
	}
	// sort.SliceStable: a generic sort of a struct this large is 7 KB of code.
	sort.SliceStable(times, func(i, j int) bool {
		a, b := &times[i], &times[j]
		if c := a.At.Compare(b.At); c != 0 {
			return c < 0
		}
		if a.AllDay != b.AllDay {
			return a.AllDay // a day without hours first, as in a calendar (IMP-246)
		}
		return a.Note < b.Note
	})
	if len(times) > limit {
		times, truncated = times[:limit], true
	}
	out := map[string]any{
		"from": from.String(), "to": to.String(),
		"times": times, "count": len(times), "truncated": truncated,
		"notes": len(paths),
	}
	if more {
		out["notes_truncated"] = true
	}
	if len(problems) > calendarMaxProblems {
		out["problems_more"] = len(problems) - calendarMaxProblems
		problems = problems[:calendarMaxProblems]
	}
	if len(problems) > 0 {
		out["problems"] = problems
	}
	if len(paths) == 0 {
		out["hint"] = "no note type: calendar here: pass notes to read the ```calendar blocks of other notes"
	}
	return mcp.NewToolResultJSON(out)
}

// calendarNotes is the notes a call reads: those named, each within the
// token's scope, or the notes type: calendar the token may read; true when
// there were more than calendarMaxNotes.
func (s *Server) calendarNotes(tok *auth.Token, req mcp.CallToolRequest) ([]string, bool, *mcp.CallToolResult) {
	if named := req.GetStringSlice("notes", nil); len(named) > 0 {
		if len(named) > calendarMaxNotes {
			return nil, false, mcp.NewToolResultErrorf("at most %d notes in one call", calendarMaxNotes)
		}
		out, hidden := make([]string, 0, len(named)), s.hiddenPaths()
		for _, p := range named {
			p = strings.TrimSpace(p)
			if !tok.AllowsPath(p) || hidden(p) {
				return nil, false, mcp.NewToolResultErrorf("path %q is outside the token's project scope", p)
			}
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
		return out, false, nil
	}
	var requested []string
	if project := strings.TrimSpace(req.GetString("project", "")); project != "" {
		if res := s.rejectIfHidden(project); res != nil {
			return nil, false, res
		}
		requested = []string{project}
	}
	hits, total, err := s.calendarNoteHits(tok, requested, calendarMaxNotes)
	if err != nil {
		return nil, false, mcp.NewToolResultErrorFromErr("the calendars' notes", err)
	}
	return hits, total > len(hits), nil
}

// calendarNoteHits is the notes type: calendar of the projects requested
// (all, when none) that tok may read, at most limit, and how many matched.
func (s *Server) calendarNoteHits(tok *auth.Token, requested []string, limit int) ([]string, int, error) {
	if s.index == nil {
		return nil, 0, nil
	}
	filter, hidden := buildProjectsFilter(requested, tok.ProjectList()), s.hiddenProjects()
	opts := index.QueryOptions{
		Exclude: hidden,
		Where:   []index.FieldCond{{Field: "type", Op: "eq", Values: []string{calendar.NoteType}}},
		Sort:    "path",
		Limit:   limit,
	}
	if filter.active {
		opts.Projects = append([]string{}, filter.allowed...) // non-nil: empty matches nothing
	}
	hits, total, err := s.index.Query(opts)
	if err != nil {
		return nil, 0, err
	}
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		if !tok.AllowsPath(h.Path) || !filter.matches(h.Path) || inProjects(hidden, h.Path) {
			total--
			continue
		}
		out = append(out, h.Path)
	}
	return out, total, nil
}

// calendarVisible says tok can read a note type: calendar: without one,
// memory_calendar costs no schema (ADR-040).
func (s *Server) calendarVisible(tok *auth.Token) bool {
	if tok == nil {
		return false
	}
	hits, _, err := s.calendarNoteHits(tok, nil, 1)
	return err == nil && len(hits) > 0
}
