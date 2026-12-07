package main

import (
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock/clocktest"
)

// The CLI's times follow TZ, as the note times do: plugin show printed an
// acceptance at 11:04 in Rome as 10:04, with no zone.
func TestCLITime(t *testing.T) {
	clocktest.Rome(t)
	for _, c := range []struct {
		at        time.Time
		time, day string
	}{
		{time.Date(2026, 12, 4, 10, 4, 0, 0, time.UTC), "2026-12-04 11:04 CET", "2026-12-04"},
		{time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC), "2026-07-01 12:00 CEST", "2026-07-01"},
		{time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC), "2026-12-05 00:30 CET", "2026-12-05"},
	} {
		if got := cliTime(c.at); got != c.time {
			t.Errorf("cliTime(%v) = %q, want %q", c.at, got, c.time)
		}
		if got := cliDate(c.at); got != c.day {
			t.Errorf("cliDate(%v) = %q, want %q", c.at, got, c.day)
		}
	}
	clocktest.Zone(t, "UTC")
	if got := cliTime(time.Date(2026, 12, 4, 10, 4, 0, 0, time.UTC)); got != "2026-12-04 10:04 UTC" {
		t.Errorf("in UTC: %q", got)
	}
}
