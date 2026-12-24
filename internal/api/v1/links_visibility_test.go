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
