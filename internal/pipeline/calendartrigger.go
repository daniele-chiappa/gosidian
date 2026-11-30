package pipeline

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/i18n"
)

// The calendar trigger (IMP-240's reminders, P1). A calendar note says when
// its events remind (remind and remind_at, internal/calendar's remind.go),
// and a pipeline on: calendar says to whom and how, most often with a
// plugin's notify.send: who writes an event, an agent too, does not choose
// who is told.
//
// The minute ticker of the schedules starts one run per reminder that came
// within the last window, keyed by the reminder: its note, its event's id,
// the start of its time in UTC and its lead. The runs' store keeps the keys,
// so a reminder starts once, after a restart too, and a time moved is
// another reminder. One older than the window (the server was down) is not
// sent late, as a schedule's slot is not run late.

const (
	// MaxCalendars is how many notes a calendar trigger names at most.
	MaxCalendars = 20
	// maxCalendarNotes is how many notes type: calendar of its project a
	// trigger without calendars reads, the first by path.
	maxCalendarNotes = 200
	// maxRemindersPerTick is how many runs a pipeline starts in a tick: the
	// others start in the next ticks, while they are within the window.
	maxRemindersPerTick = 100
)

// calendarNote is a note's calendars with reminders, as a tick read them.
type calendarNote struct {
	path   string
	blocks []calendarBlock
}

type calendarBlock struct {
	line int // the fence's, in the note
	cal  *calendar.Calendar
}

// calendarTick is what a tick read, shared by the pipelines of a project.
type calendarTick struct {
	notes map[string]*calendarNote // by path; nil: it does not read
	typed map[string][]string      // the notes type: calendar of a project
}

// TickCalendars starts the runs of the calendar pipelines for the
// reminders that went within the last window, up to now.
func (e *Engine) TickCalendars(window time.Duration) {
	ps, err := e.host.Pipelines("")
	if err != nil {
		e.log.Warn("pipeline: listing the pipelines for the calendars", "err", err)
		return
	}
	e.tickCalendars(ps, window)
}

func (e *Engine) tickCalendars(ps []Pipeline, window time.Duration) {
	now := e.now()
	from, to := now.Add(-window), now.Add(time.Nanosecond)
	tick := calendarTick{notes: map[string]*calendarNote{}, typed: map[string][]string{}}
	lang := i18n.Lang()
	for _, p := range ps {
		if p.Err != nil || p.Spec == nil || p.Spec.Trigger.On != TriggerCalendar {
			continue
		}
		started, waiting := 0, 0
		for _, n := range e.calendarNotes(p, &tick) {
			for _, b := range n.blocks {
				loc := b.cal.Location()
				for _, r := range b.cal.Reminders(from, to) {
					// One without an id has no key that lasts; Parse says so.
					if r.ID == "" {
						continue
					}
					key := reminderKey(n.path, r, loc)
					if _, err := e.runner.Store().RunByIdem(p.Path, key); err == nil {
						continue
					}
					if started == maxRemindersPerTick {
						waiting++
						continue
					}
					input := reminderInput(p.Project, n.path, b, r, key, now, lang)
					_, existing, err := e.Start(StartRequest{Path: p.Path, Trigger: TriggerCalendar, Input: input, Actor: "calendar", IdemKey: key})
					if err != nil {
						e.log.Warn("pipeline: a reminder's run", "pipeline", p.Path, "reminder", key, "err", err)
						continue
					}
					if !existing {
						started++
					}
				}
			}
		}
		if waiting > 0 {
			e.log.Warn("pipeline: more reminders than a tick starts, the others start in the next minutes",
				"pipeline", p.Path, "started", started, "waiting", waiting, "window", window)
		}
	}
}

// calendarNotes are the notes whose reminders p takes: those it names, or
// the notes type: calendar of its project.
func (e *Engine) calendarNotes(p Pipeline, tick *calendarTick) []*calendarNote {
	paths := p.Spec.Trigger.CalendarPaths
	if len(paths) == 0 {
		var ok bool
		if paths, ok = tick.typed[p.Project]; !ok {
			paths = e.typedCalendars(p.Project)
			tick.typed[p.Project] = paths
		}
	}
	out := make([]*calendarNote, 0, len(paths))
	for _, path := range paths {
		n, ok := tick.notes[path]
		if !ok {
			n = e.readCalendarNote(p.Project, path)
			tick.notes[path] = n
		}
		if n != nil && len(n.blocks) > 0 {
			out = append(out, n)
		}
	}
	return out
}

// typedCalendars are the notes type: calendar of project, the first
// maxCalendarNotes by path.
func (e *Engine) typedCalendars(project string) []string {
	lister, ok := e.host.(NoteLister)
	if !ok {
		return nil
	}
	rows, _, err := lister.ListNotes(project, NoteQuery{Folder: project, Recursive: true, Sort: "path", Limit: maxCalendarNotes,
		Where: []any{map[string]any{"field": "type", "op": "eq", "value": calendar.NoteType}}})
	if err != nil {
		e.log.Warn("pipeline: listing the calendars of a project", "project", project, "err", err)
		return nil
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Path
	}
	return out
}

// readCalendarNote reads the calendars of a note that have reminders; nil
// when the note does not read.
func (e *Engine) readCalendarNote(project, path string) *calendarNote {
	nd, err := e.host.ReadNote(project, path)
	if err != nil {
		if !errors.Is(err, ErrNoNote) {
			e.log.Warn("pipeline: reading a calendar for its reminders", "note", path, "err", err)
		}
		return nil
	}
	n := &calendarNote{path: path}
	for _, b := range calendar.Find(nd.Raw) {
		if c, _ := calendar.Parse(b.Src); c.HasReminders() {
			n.blocks = append(n.blocks, calendarBlock{line: b.Line, cal: c})
		}
	}
	return n
}

// reminderKey keys the run of reminder r of note: a time moved, or a lead
// changed, is another reminder.
func reminderKey(note string, r calendar.Reminder, loc *time.Location) string {
	start := r.Start.String()
	if !r.AllDay {
		start = r.StartTime(loc).UTC().Format(time.RFC3339)
	}
	return "calendar:" + note + "#" + r.ID + "@" + start + "/" + r.Lead.String()
}

// reminderInput is the trigger of a reminder's run: its time as
// memory_calendar gives it, the reminder, and when the time comes in words.
func reminderInput(project, note string, b calendarBlock, r calendar.Reminder, key string, now time.Time, lang string) map[string]any {
	t := b.cal.TimeOf(r.Occurrence)
	loc := b.cal.Location()
	in := map[string]any{
		"project": project, "note": note, "line": b.line,
		"event": r.ID, "title": t.Title, "start": t.Start, "all_day": t.AllDay,
		"before": r.Lead.String(), "at": r.At.In(loc).Format(time.RFC3339),
		"when": reminderWhen(r.Occurrence, loc, now, lang), "key": key,
	}
	for k, v := range map[string]string{"end": t.End, "place": t.Place, "link": t.Link, "text": t.Text, "changed_from": t.ChangedFrom} {
		if v != "" {
			in[k] = v
		}
	}
	if len(t.Tags) > 0 {
		in["tags"] = slices.Clone(t.Tags)
	}
	return in
}

// reminderWhen says when time o comes, from now, in lang: "in 15 minutes",
// "tomorrow at 10:00", "in 3 days".
func reminderWhen(o calendar.Occurrence, loc *time.Location, now time.Time, lang string) string {
	text := func(key string, n int) string {
		return i18n.Text("reminders", lang, key, map[string]string{"n": strconv.Itoa(n), "time": calendar.Clock(o.From)})
	}
	days := calendar.DateOf(now.In(loc)).DaysTo(o.Start)
	if o.AllDay {
		switch {
		case days <= 0:
			return text("today", 0)
		case days == 1:
			return text("tomorrow", 0)
		}
		return text("in_days", days)
	}
	switch mins := int(math.Ceil(o.StartTime(loc).Sub(now).Minutes())); {
	case mins <= 0:
		return text("now", 0)
	case mins == 1:
		return text("in_a_minute", 0)
	case mins < 60:
		return text("in_minutes", mins)
	case days <= 0:
		return text("today_at", 0)
	case days == 1:
		return text("tomorrow_at", 0)
	}
	return text("in_days_at", days)
}

// CalendarPipelines are the pipelines on calendar of project that take the
// reminders of note: those naming it and, for a note type: calendar
// (typed), those naming none. on is false when the project runs no
// pipelines.
func (e *Engine) CalendarPipelines(project, note string, typed bool) (paths []string, on bool, err error) {
	if !e.host.Enabled(project) {
		return nil, false, nil
	}
	ps, err := e.host.Pipelines(project)
	if err != nil {
		return nil, true, err
	}
	for _, p := range ps {
		if p.Err != nil || p.Spec == nil || p.Spec.Trigger.On != TriggerCalendar {
			continue
		}
		if names := p.Spec.Trigger.CalendarPaths; slices.Contains(names, note) || (len(names) == 0 && typed) {
			paths = append(paths, p.Path)
		}
	}
	return paths, true, nil
}
