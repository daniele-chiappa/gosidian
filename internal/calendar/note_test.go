package calendar

import (
	"strings"
	"testing"
)

const oneEventICS = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:x\r\nSUMMARY:Board\r\nDTSTART;VALUE=DATE:20261201\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestImportIntoNote(t *testing.T) {
	note := "---\ntitle: Shifts\n---\n\nBefore.\n\n```calendar\ncalendar: 1\ntimezone: UTC\n# the shifts\nevents:\n  - title: Shift\n    date: 2026-11-30\n```\n\nAfter.\n"
	got, err := ImportIntoNote([]byte(note), []byte(oneEventICS))
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: Shifts\n---\n\nBefore.\n\n```calendar\ncalendar: 1\ntimezone: UTC\nevents:\n  - title: Shift\n    date: 2026-11-30\n  - title: Board\n    id: board\n    date: 2026-12-01\n```\n\nAfter.\n"
	if string(got.Content) != want {
		t.Errorf("got\n%s", got.Content)
	}
	if got.Block != 7 || got.NewBlock || !got.Comments || got.Added != 1 || got.Events != 2 {
		t.Errorf("%+v", got)
	}
	// A note without a calendar gets one at its end.
	plain, err := ImportIntoNote([]byte("# Notes\nText"), []byte(oneEventICS))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(plain.Content), "# Notes\nText\n\n```calendar\ncalendar: 1\nevents:\n  - title: Board\n") || plain.Block != 4 || !plain.NewBlock {
		t.Errorf("%+v\n%s", plain, plain.Content)
	}
	// A calendar that does not read is not written over.
	if _, err := ImportIntoNote([]byte("```calendar\ncalendar: 2\n```\n"), []byte(oneEventICS)); err == nil || !strings.Contains(err.Error(), "correct it first") {
		t.Errorf("%v", err)
	}
	if _, err := ImportIntoNote(nil, []byte("not ics")); err == nil {
		t.Error("not ics imported")
	}
}

func TestHasComments(t *testing.T) {
	for src, want := range map[string]bool{
		"calendar: 1\nevents: []\n": false,
		"calendar: 1 # one\n":       true,
		"# head\ncalendar: 1\n":     true,
		"calendar: 1\nevents:\n  - title: \"A #1\"\n    date: 2026-01-01\n": false,
	} {
		if got := HasComments(src); got != want {
			t.Errorf("%q: %v", src, got)
		}
	}
}
