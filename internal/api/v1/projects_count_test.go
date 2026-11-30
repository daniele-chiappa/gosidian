package v1

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/webauth"
)

// countsFixture is a vault of three private projects, alpha (3 notes, a
// base and a hidden folder that do not count), beta (1) and gamma (2), and
// a restricted member, bob, who writes alpha and reads beta.
func countsFixture(t *testing.T) (*notesFixture, string) {
	t.Helper()
	f := newNotesFixture(t)
	for _, rel := range []string{"alpha/a.md", "alpha/sub/b.md", "alpha/sub/deep/c.md", "beta/b.md", "gamma/g1.md", "gamma/g2.md"} {
		f.seedNote(t, rel, "# "+rel+"\n")
	}
	for rel, body := range map[string]string{"alpha/board.base": "views: []\n", "alpha/.hidden/h.md": "# h\n"} {
		p := filepath.Join(f.vaultRoot, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"alpha", "beta", "gamma"} {
		if err := f.projects.Set(p, projects.Flags{Visibility: projects.VisibilityPrivate}); err != nil {
			t.Fatal(err)
		}
	}
	bob, err := f.webauth.AddUser("bob", "bob-Pass123!", webauth.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.projects.SetMember("alpha", bob.ID, projects.LevelWrite); err != nil {
		t.Fatal(err)
	}
	if err := f.projects.SetMember("beta", bob.ID, projects.LevelRead); err != nil {
		t.Fatal(err)
	}
	bearer, _, err := f.spaTokens.Create(bob.ID, "bob-agent")
	if err != nil {
		t.Fatal(err)
	}
	return f, bearer
}

func getJSON(t *testing.T, f *notesFixture, bearer, method, path, body string, into any) {
	t.Helper()
	w := f.request(method, path, body, map[string]string{"Authorization": "Bearer " + bearer})
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
}

// The routes that show projects count the notes of each project they show,
// at any depth, and only the notes; a member sees the projects they may read.
func TestProjects_NoteCountsPerRoute(t *testing.T) {
	f, bob := countsFixture(t)
	type item struct {
		Name      string `json:"name"`
		NoteCount int    `json:"note_count"`
	}
	counts := func(items []item) map[string]int {
		m := map[string]int{}
		for _, it := range items {
			m[it.Name] = it.NoteCount
		}
		return m
	}
	want := func(t *testing.T, what string, got, want map[string]int) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
			return
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %v, want %v", what, got, want)
				return
			}
		}
	}

	var list struct {
		Items []item `json:"items"`
	}
	getJSON(t, f, f.bearer, http.MethodGet, "/api/v1/projects", "", &list)
	want(t, "owner's list", counts(list.Items), map[string]int{"alpha": 3, "beta": 1, "gamma": 2})
	list.Items = nil
	getJSON(t, f, bob, http.MethodGet, "/api/v1/projects", "", &list)
	want(t, "member's list", counts(list.Items), map[string]int{"alpha": 3, "beta": 1})

	var one item
	getJSON(t, f, bob, http.MethodGet, "/api/v1/projects/alpha", "", &one)
	want(t, "member's get", counts([]item{one}), map[string]int{"alpha": 3})
	one = item{}
	getJSON(t, f, f.bearer, http.MethodPut, "/api/v1/projects/gamma", `{"skip_git_sync":true}`, &one)
	want(t, "owner's update", counts([]item{one}), map[string]int{"gamma": 2})

	var palette struct {
		Projects []struct {
			Name      string `json:"name"`
			NoteCount int    `json:"noteCount"`
		} `json:"projects"`
	}
	getJSON(t, f, bob, http.MethodGet, "/api/v1/command-palette", "", &palette)
	got := map[string]int{}
	for _, p := range palette.Projects {
		got[p.Name] = p.NoteCount
	}
	want(t, "member's palette", got, map[string]int{"alpha": 3, "beta": 1})

	var access struct {
		Projects []item `json:"projects"`
	}
	getJSON(t, f, bob, http.MethodGet, "/api/v1/me/access", "", &access)
	want(t, "member's access", counts(access.Projects), map[string]int{"alpha": 0, "beta": 0})

	var users struct {
		Items []struct {
			Username string `json:"username"`
			Readable *int   `json:"projects_readable"`
			Writable *int   `json:"projects_writable"`
		} `json:"items"`
	}
	getJSON(t, f, f.bearer, http.MethodGet, "/api/v1/admin/users", "", &users)
	for _, u := range users.Items {
		if u.Username == "bob" && (u.Readable == nil || *u.Readable != 2 || u.Writable == nil || *u.Writable != 1) {
			t.Errorf("bob in the users' list: readable %v writable %v, want 2 and 1", u.Readable, u.Writable)
		}
	}
}
