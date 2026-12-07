package main

import (
	"time"

	"github.com/gosidian/gosidian/internal/clock"
)

// The times the CLI shows a person (plugin, secret, pipeline and token
// listings) are in the server's zone, the one of the note times (TZ:
// package clock), with the zone's name; the state keeps them in UTC.

// cliTime is t to the minute, "2026-12-04 11:04 CET".
func cliTime(t time.Time) string { return t.In(clock.Location()).Format("2006-01-02 15:04 MST") }

// cliDate is the day of t, "2026-12-04".
func cliDate(t time.Time) string { return clock.NoteDate(t) }
