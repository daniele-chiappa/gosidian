package main

import (
	"path/filepath"
	"testing"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/calfeed"
)

// The calendar links follow their notes through the audit log (IMP-240):
// a note, a folder or a project renamed takes them along, deleted closes
// them.
func TestFollowNotes_CalendarLinks(t *testing.T) {
	dir := t.TempDir()
	al, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := calfeed.Open(filepath.Join(dir, "calendar-feeds.json"))
	if err != nil {
		t.Fatal(err)
	}
	followNotes("calendar links", f, al)
	for _, p := range []string{"p/a.md", "p/docs/b.md", "q/c.md", "r/d.md"} {
		if _, _, err := f.Create(p, "u1"); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []audit.Entry{
		{Action: audit.ActionRename, Path: "p/a.md", To: "p/a2.md"},
		{Action: audit.ActionRename, Path: "p/docs", To: "p/manuals"},
		{Action: audit.ActionRenameProject, Path: "q", To: "q2"},
		{Action: audit.ActionDeleteProject, Path: "r"},
		// A read of a link is no write: it moves nothing.
		{Action: audit.ActionCalendarFeedRead, Path: "p/a2.md"},
	} {
		if err := al.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]bool{"p/a.md": false, "p/a2.md": true, "p/docs/b.md": false, "p/manuals/b.md": true, "q/c.md": false, "q2/c.md": true, "r/d.md": false} {
		if f.Has(p) != want {
			t.Errorf("%s: link %v, want %v", p, !want, want)
		}
	}
	if err := al.Write(audit.Entry{Action: audit.ActionDelete, Path: "p/a2.md"}); err != nil {
		t.Fatal(err)
	}
	if f.Has("p/a2.md") {
		t.Error("a deleted note kept its link")
	}
}
