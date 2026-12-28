package pipeline

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

// What a run leaves in the vault besides its results (ADR-035): one line
// a day in a note beside the pipeline, `<name>-runs.md`, with how many
// runs ended, how many failed and the last one. The detail stays in the
// jobs database, shown by the web UI.

// RunsNote is the path of a pipeline's runs note.
func RunsNote(pipelinePath string) string {
	return strings.TrimSuffix(pipelinePath, ".md") + "-runs.md"
}

var dayLineRe = regexp.MustCompile(`^- (\d{4}-\d{2}-\d{2}): (\d+) runs?, (\d+) failed`)

// countMark begins what count saves before it writes the note: the runs the
// day's line is going to say.
const countMark = endCount + "="

// count adds a run that ended to its pipeline's runs note, once. The number
// is saved before the note is written, so that the next process can tell by
// the note whether a run whose end was cut short is in it.
func (e *Engine) count(run jobs.Run, end *jobs.Ending) {
	e.summaries.Lock()
	defer e.summaries.Unlock()
	e.settleCounts()
	end.Do(endCount, func() {
		if err := e.summarize(run, func(runs int) { end.Save(countMark + strconv.Itoa(runs)) }); err != nil {
			e.log.Warn("pipeline: the runs note", "run", run.ID, "pipeline", run.Ref, "err", err)
		}
	})
}

// settleCounts finds, before this process counts its first run, which of the
// runs whose end is not all told the last one counted: those whose number the
// day's line reached, as they were counted one at a time. A run counted since
// would move it. Call it with summaries held.
func (e *Engine) settleCounts() {
	if e.settled {
		return
	}
	store := e.runner.Store()
	runs, err := store.Untold()
	if err != nil {
		e.log.Error("pipeline: reading the runs not counted", "err", err)
		return
	}
	e.settled = true
	for _, run := range runs {
		told, _, err := store.Told(run.ID)
		if err != nil || run.Kind != Kind || slices.Contains(told, endCount) {
			continue
		}
		n := 0
		for _, mark := range told {
			if s, ok := strings.CutPrefix(mark, countMark); ok {
				n, _ = strconv.Atoi(s)
			}
		}
		if n == 0 {
			continue
		}
		if runs, _, _, err := e.dayCount(run); err == nil && runs >= n {
			if err := store.Tell(run.ID, endCount); err != nil {
				e.log.Error("pipeline: a run already counted", "run", run.ID, "err", err)
			}
		}
	}
}

// endDay is the day a run counts in.
func (e *Engine) endDay(run jobs.Run) time.Time {
	day := run.Finished
	if day.IsZero() {
		day = e.now()
	}
	return day.In(e.cfg.Location)
}

// dayCount reads the runs note of run's pipeline: the runs and the failures
// of the day it ended, and the lines of the other days.
func (e *Engine) dayCount(run jobs.Run) (runs, failed int, others []string, err error) {
	note, err := e.host.ReadNote(run.Project, RunsNote(run.Ref))
	if errors.Is(err, ErrNoNote) {
		return 0, 0, nil, nil
	}
	if err != nil {
		return 0, 0, nil, err
	}
	date := e.endDay(run).Format(time.DateOnly)
	for _, l := range strings.Split(note.Body, "\n") {
		if m := dayLineRe.FindStringSubmatch(l); m != nil {
			if m[1] == date {
				runs, _ = strconv.Atoi(m[2])
				failed, _ = strconv.Atoi(m[3])
				continue
			}
			others = append(others, l)
		}
	}
	return runs, failed, others, nil
}

// summarize writes run in its runs note, after saving the runs of the day it
// says. Call it with summaries held.
func (e *Engine) summarize(run jobs.Run, saving func(runs int)) error {
	day := e.endDay(run)
	date := day.Format(time.DateOnly)
	runs, failed, lines, err := e.dayCount(run)
	if err != nil {
		return err
	}
	runs++
	if run.Status == jobs.Failed {
		failed++
	}
	last := fmt.Sprintf("last at %s, %s", day.Format("15:04"), run.Status)
	if run.Error != "" {
		last += ": " + oneLine(run.Error, 120)
	}
	plural := "s"
	if runs == 1 {
		plural = ""
	}
	today := fmt.Sprintf("- %s: %d run%s, %d failed (%s)", date, runs, plural, failed, last)
	// Newest day first.
	lines = append([]string{today}, lines...)
	name := strings.TrimSuffix(run.Ref[strings.LastIndex(run.Ref, "/")+1:], ".md")
	body := "# Runs of " + name + "\n\nOne line a day, written by the pipeline when a run ends. The runs themselves are in the web UI (Runs).\n\n" + strings.Join(lines, "\n") + "\n"
	fm := map[string]any{
		"title":    "Runs of " + name,
		"type":     "pipeline-runs",
		"pipeline": "[[" + strings.TrimSuffix(run.Ref, ".md") + "]]",
		"updated":  day.Format(time.DateOnly),
	}
	content, err := withFrontmatter(fm, body)
	if err != nil {
		return err
	}
	saving(runs)
	_, err = e.host.WriteNote(run.Project, RunsNote(run.Ref), content, WriteUpsert, Actor(run.Ref))
	return err
}

// ErrNoNote is what Host.ReadNote returns for a note that does not exist.
var ErrNoNote = errors.New("no such note")

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > n {
		return string([]rune(s)[:n-1]) + "…"
	}
	return s
}
