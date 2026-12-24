package v1

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
)

// An account learns nothing of a file in a project it may not read from an
// image or table note that points there, nor from a page that embeds one
// (BUG-177): both answer as for a file that is not there.
func TestMediaOfAnotherProject(t *testing.T) {
	f := newNotesFixture(t)
	f.router.deps.Vault.SetMediaNotes(true)
	f.router.deps.Vault.SetTableNotes(true)
	_, bearer := f.memberUser(t, "mo")
	f.seedNote(t, "Secret/x.md", "# x")
	f.seedNote(t, "Team/x.md", "# x")
	f.setVisibility(t, "Secret", projects.VisibilityPrivate)
	f.setVisibility(t, "Team", projects.VisibilityInternal)
	for _, file := range []string{"Secret/attachments/there.png", "Secret/attachments/there.csv"} {
		full := filepath.Join(f.vaultRoot, file)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(bearer, method, path, body string) string {
		t.Helper()
		rec := f.req(t, method, path, body, bearer)
		if rec.code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, path, rec.code, rec.body)
		}
		return rec.body
	}
	media := func(bearer, kind, target string) string {
		t.Helper()
		f.seedNote(t, "Team/pic.md", "---\ntype: "+kind+"\nmedia: "+target+"\n---\n")
		var got struct {
			Kind  string          `json:"kind"`
			Media json.RawMessage `json:"media"`
		}
		if err := json.Unmarshal([]byte(ask(bearer, http.MethodGet, "/api/v1/notes/Team/pic.md", "")), &got); err != nil {
			t.Fatal(err)
		}
		if got.Kind != kind {
			t.Errorf("%s: kind %q", target, got.Kind)
		}
		return strings.ReplaceAll(string(got.Media), "/gone.", "/there.")
	}
	page := func(bearer string) string {
		t.Helper()
		return ask(bearer, http.MethodPost, "/api/v1/preview", `{"markdown":"See ![[Team/pic]] here.","path":"Team/x.md"}`)
	}

	for kind, ext := range map[string]string{"image": ".png", "table": ".csv"} {
		there, gone := media(bearer, kind, "Secret/attachments/there"+ext), media(bearer, kind, "Secret/attachments/gone"+ext)
		if there != gone || !strings.Contains(there, `"broken":true`) {
			t.Errorf("%s: a file that is there %s, one that is not %s", kind, there, gone)
		}
	}
	media(bearer, "image", "Secret/attachments/there.png")
	there := page(bearer)
	media(bearer, "image", "Secret/attachments/gone.png")
	if gone := page(bearer); there != gone {
		t.Errorf("embedded: a file that is there %s, one that is not %s", there, gone)
	}

	// The owner sees it as before.
	if got := media(f.bearer, "image", "Secret/attachments/there.png"); strings.Contains(got, "broken") || !strings.Contains(got, `"size":5`) {
		t.Errorf("the owner: %s", got)
	}
	if got := page(f.bearer); !strings.Contains(got, "/vault-files/Secret/attachments/there.png") {
		t.Errorf("the owner's page: %s", got)
	}
}
