package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/jobs"
)

// pruneDoc is the pipeline docs/pipelines.md gives to remove the chunks
// superseded for a number of months, as someone would copy it, with the
// setting set to months.
func pruneDoc(t *testing.T, months string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "pipelines.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(b), "\n### Versions of the chunks, and pruning them\n")
	if !ok {
		t.Fatal("docs/pipelines.md has no section on pruning")
	}
	_, block, _ := strings.Cut(section, "\n```pipeline\n")
	block, _, ok = strings.Cut(block, "\n```\n")
	const setting = "{prune_after_months: 0,"
	if !ok || strings.Count(block, setting) != 1 {
		t.Fatalf("the pipeline of docs/pipelines.md, or its default of 0: %s", block)
	}
	return strings.Replace(block, setting, "{prune_after_months: "+months+",", 1)
}

// pruneRun runs src, the documented pipeline, and gives what it asked the
// archive to delete, nil when it asked nothing, and the run's steps.
func pruneRun(t *testing.T, src string, input map[string]any) ([]map[string]any, map[string]StepView) {
	t.Helper()
	e, host := newEngine(t, Config{})
	calls := make(chan map[string]any, 4)
	e.Types().Register("database.delete", TypeFunc(func(_ context.Context, _ *Env, with map[string]any) (any, error) {
		calls <- with
		return map[string]any{"deleted": 0}, nil
	}))
	host.notes["p/pipelines/cut.md"] = pipelineNote(src)
	run, _, err := e.Start(StartRequest{Path: "p/pipelines/cut.md", Trigger: TriggerManual, Actor: "t", Input: input})
	if err != nil {
		t.Fatal(err)
	}
	// Whatever the setting, the cut's run does not fail.
	run = waitStatus(t, e, run.ID, jobs.Done)
	close(calls)
	var asked []map[string]any
	for c := range calls {
		asked = append(asked, c)
	}
	return asked, viewsOf(t, e, run)
}

// pruneAt is the documented pipeline run as if the run were made at now.
func pruneAt(t *testing.T, months string, now time.Time) ([]map[string]any, map[string]StepView) {
	t.Helper()
	src := pruneDoc(t, months)
	const created = "{{ run.created }}"
	if strings.Count(src, created) != 1 {
		t.Fatalf("the pipeline reads the day from the run once: %s", src)
	}
	return pruneRun(t, strings.Replace(src, created, "{{ trigger.at }}", 1), map[string]any{"at": now.Format(time.RFC3339)})
}

// pruneWith are the settings of the delete that keeps the chunks superseded
// from day on, with the hour left for a change of the clocks.
func pruneWith(day time.Time) string {
	return fmt.Sprint(map[string]any{"collection": "documents", "filter": map[string]any{"meta": map[string]any{
		"status": "superseded", "until": map[string]any{"gte": float64(946684800), "lt": float64(day.Add(-time.Hour).Unix())}}}})
}

// The day is the server's: a date given to a run by hand does not move it.
func TestPruneDoc_Today(t *testing.T) {
	defer clock.SetLocation(time.UTC)()
	cutoff := func() string {
		y, m, _ := time.Now().UTC().Date()
		first := time.Date(y, m-12, 1, 0, 0, 0, 0, time.UTC)
		day := min(time.Now().UTC().Day(), first.AddDate(0, 1, -1).Day())
		return pruneWith(first.AddDate(0, 0, day-1))
	}
	before := cutoff()
	asked, steps := pruneRun(t, pruneDoc(t, "12"), map[string]any{"date": 32503680000, "now": "2999-01-01T00:00:00Z"})
	if len(asked) != 1 {
		t.Fatalf("%d deletes, cutoff %+v", len(asked), steps["cutoff"])
	}
	// Midnight may pass while the run goes.
	if got := fmt.Sprint(asked[0]); got != before && got != cutoff() {
		t.Errorf("asked %s, want %s", got, before)
	}
}

func TestPruneDoc_Cutoff(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		months string
		now    time.Time
		want   string // the first day kept, with the offset of now
	}{
		{"12", time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC), "2025-12-24T00:00:00Z"},
		{"12", time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), "2025-12-24T00:00:00Z"},
		{"12", time.Date(2026, 12, 23, 23, 59, 59, 0, time.UTC), "2025-12-23T00:00:00Z"},
		// The day the month does not have is its last one.
		{"1", time.Date(2026, 3, 31, 12, 0, 0, 0, time.UTC), "2026-02-28T00:00:00Z"},
		{"1", time.Date(2028, 3, 31, 12, 0, 0, 0, time.UTC), "2028-02-29T00:00:00Z"},
		{"12", time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC), "2027-02-28T00:00:00Z"},
		// Across the new year, and many years.
		{"1", time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC), "2026-12-15T00:00:00Z"},
		{"13", time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC), "2025-12-15T00:00:00Z"},
		{"240", time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), "2006-12-24T00:00:00Z"},
		// The server's midnight, east and west of UTC.
		{"6", time.Date(2026, 12, 24, 0, 10, 0, 0, rome), "2026-06-24T00:00:00+01:00"},
		{"6", time.Date(2026, 12, 23, 23, 0, 0, 0, newYork), "2026-06-23T00:00:00-05:00"},
	} {
		name := tc.months + " months at " + tc.now.Format(time.RFC3339)
		asked, steps := pruneAt(t, tc.months, tc.now)
		want, err := time.Parse(time.RFC3339, tc.want)
		if err != nil {
			t.Fatal(err)
		}
		if len(asked) != 1 {
			t.Errorf("%s: %d deletes, cutoff %+v", name, len(asked), steps["cutoff"])
			continue
		}
		if got := fmt.Sprint(asked[0]); got != pruneWith(want) {
			t.Errorf("%s: asked %s, want %s", name, got, pruneWith(want))
		}
		// That day began when its own offset says: nothing of it goes.
		began := time.Date(want.Year(), want.Month(), want.Day(), 0, 0, 0, 0, tc.now.Location())
		if want.Add(-time.Hour).After(began) {
			t.Errorf("%s: a chunk superseded at %s goes", name, began)
		}
	}
}

// Every other setting leaves the archive as it is: 0, or none, on purpose,
// the rest because it is no number of months, which the step says.
func TestPruneDoc_NeverPrunes(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC)
	for months, cutoff := range map[string]jobs.Status{
		"0": jobs.Done, "null": jobs.Done, "0.0": jobs.Done,
		// Before 2000, where no date of a chunk is.
		"324": jobs.Done, "1000000": jobs.Done, "9007199254740991": jobs.Done,
		"-1": jobs.Failed, "-12": jobs.Failed, "0.5": jobs.Failed, "12.5": jobs.Failed, "1e300": jobs.Failed,
		`"12"`: jobs.Failed, `"0"`: jobs.Failed, `""`: jobs.Failed, "twelve": jobs.Failed, "12 months": jobs.Failed,
		"true": jobs.Failed, "false": jobs.Failed, "[12]": jobs.Failed, "{months: 12}": jobs.Failed,
	} {
		asked, steps := pruneAt(t, months, now)
		if len(asked) != 0 {
			t.Errorf("%s: asked to delete %v", months, asked)
		}
		if c, p := steps["cutoff"], steps["prune"]; c.Status != cutoff || p.Status != jobs.Skipped {
			t.Errorf("%s: cutoff %s (%s), prune %s", months, c.Status, c.Error, p.Status)
		}
		if c := steps["cutoff"]; cutoff == jobs.Failed && !strings.Contains(c.Error, "a whole number of months") {
			t.Errorf("%s: the step does not say why: %s", months, c.Error)
		}
	}
}
