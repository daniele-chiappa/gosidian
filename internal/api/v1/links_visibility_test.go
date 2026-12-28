package v1

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
)

// A page's link by name reaches, for an account, the note it may read, even
// when one of a project it may not read answers the name first (BUG-179):
// the link left dangling told that the other note is there.
func TestPreviewLinkBehindAnUnreadableNote(t *testing.T) {
	f := newNotesFixture(t)
	_, bearer := f.memberUser(t, "mo")
	f.seedNote(t, "Team/x.md", "# x")
	f.seedNote(t, "Zoo/both.md", "---\ntitle: The other title\n---\n\n# Both\n")
	for project, visibility := range map[string]string{"Hr": projects.VisibilityPrivate, "Team": projects.VisibilityInternal, "Zoo": projects.VisibilityInternal} {
		f.setVisibility(t, project, visibility)
	}
	page := func(bearer string) string {
		t.Helper()
		rec := f.req(t, http.MethodPost, "/api/v1/preview", `{"markdown":"See [[both]] and [[Hr/both]].","path":"Team/x.md"}`, bearer)
		if rec.code != http.StatusOK {
			t.Fatalf("preview = %d %s", rec.code, rec.body)
		}
		return rec.body
	}
	gone := page(bearer)
	f.seedNote(t, "Hr/both.md", "# Both\n")
	if there := page(bearer); there != gone || !strings.Contains(there, "Zoo/both.md") {
		t.Errorf("with the note:    %s\nwithout the note: %s", there, gone)
	}
	if got := page(f.bearer); !strings.Contains(got, "Hr/both.md") {
		t.Errorf("the owner: %s", got)
	}
}

// A title with a "#", which a link reads as the start of a heading, is found
// by the search the resolver ends with: the notes of a project the reader may
// not read take no place in it, or five of them hid the one it may.
func TestPreviewTitleBehindUnreadableNotes(t *testing.T) {
	f := newNotesFixture(t)
	f.router.deps.Vault.SetMediaNotes(true)
	_, bearer := f.memberUser(t, "mo")
	f.setVisibility(t, "Team", projects.VisibilityInternal)
	f.setVisibility(t, "Hr", projects.VisibilityPrivate)
	f.seedNote(t, "Team/media/shot.md", "---\ntitle: \"Photo #1\"\ntype: image\nmedia: Team/attachments/shot.png\n---\n\nA long caption, so that a search ranks shorter notes before this one.\n")
	f.writeRaw(t, "Team/attachments/shot.png", "png")
	f.seedNote(t, "Team/rows/r.md", "---\ntitle: Row\nshot: \"[[Photo #1]]\"\n---\n")
	page := func(who, bearer string) {
		t.Helper()
		rec := f.req(t, http.MethodPost, "/api/v1/preview", "{\"path\":\"Team/x.md\",\"markdown\":\"![[Photo #1]]\\n\\n```view\\nfrom: Team/rows\\ncolumns: [title, shot]\\n```\\n\"}", bearer)
		if rec.code != http.StatusOK || !strings.Contains(rec.body, "/vault-files/Team/attachments/shot.png") || !strings.Contains(rec.body, `"path":"Team/media/shot.md"`) {
			t.Errorf("%s: preview = %d %s", who, rec.code, rec.body)
		}
	}
	page("alone", bearer)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		f.seedNote(t, "Hr/"+name+".md", "---\ntitle: \"Photo #1\"\n---\n\nPhoto 1.\n")
	}
	page("behind five unreadable notes", bearer)
}
