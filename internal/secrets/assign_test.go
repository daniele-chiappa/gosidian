package secrets

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fixture197 is a copy of a file v2.197.0 wrote (gosidian secret set), its
// key 32 bytes of 1.
func fixture197(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "v2.197.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path, key(1))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustAssign(t *testing.T, s *Store, name string, projects ...string) {
	t.Helper()
	if _, err := s.Assign(name, "cli", projects...); err != nil {
		t.Fatal(err)
	}
}

func entry(t *testing.T, s *Store, name string) Entry {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		t.Fatalf("no %s in %+v", name, list)
	}
	return list[i]
}

// refused checks that project may not use name, and that the error says how
// to give it and nothing of other projects or of the value.
func refused(t *testing.T, s *Store, project, name string) {
	t.Helper()
	v, err := s.GetFor(project, name, time.Time{})
	if !errors.Is(err, ErrRefused) || v != "" {
		t.Errorf("%s for %s: %q, %v, want it refused", name, project, v, err)
		return
	}
	if cerr := s.CheckFor(project, name); cerr == nil || cerr.Error() != err.Error() {
		t.Errorf("the check says %v, the use %v", cerr, err)
	}
	if strings.Contains(err.Error(), "invented") {
		t.Errorf("the refusal prints a value: %v", err)
	}
}

// The secrets of v2.197.0 open, and are of no project until an owner says
// whose they are; the configuration's names go on.
func TestStore_AFileOfV2197(t *testing.T) {
	s := openStore(t, fixture197(t))
	refused(t, s, "p", "mail-api")
	if v, err := s.Get("llm-key"); err != nil || v != "invented-llm-key" {
		t.Errorf("a name of the configuration: %q, %v", v, err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var waiting []string
	for _, e := range list {
		if e.Unassigned() {
			waiting = append(waiting, e.Name)
		}
	}
	if want := []string{"llm-key", "mail-api", "news-api"}; !slices.Equal(waiting, want) {
		t.Errorf("waiting %v, want %v: gosidian's own wait for nobody", waiting, want)
	}
	mustAssign(t, s, "mail-api", "p")
	if v, err := s.GetFor("p", "mail-api", time.Time{}); err != nil || v != "invented-mail-key" {
		t.Errorf("assigned: %q, %v", v, err)
	}
}

// v2.197.0 reads a file with projects, and drops them when it writes one:
// the secrets are nobody's again, and no value is lost.
func TestStore_ADowngradeAndBack(t *testing.T) {
	path := fixture197(t)
	s := openStore(t, path)
	mustAssign(t, s, "mail-api", "p")
	if _, err := s.AssignAll("news-api", "cli"); err != nil {
		t.Fatal(err)
	}
	// The types of v2.197.0, which read with json.Unmarshal.
	var old struct {
		Version int `json:"version"`
		Secrets map[string]struct {
			Nonce   string    `json:"nonce"`
			Data    string    `json:"data"`
			Updated time.Time `json:"updated"`
		} `json:"secrets"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &old); err != nil || old.Version != 1 || len(old.Secrets) != 4 {
		t.Fatalf("v2.197.0 reads version %d, %d secrets: %v", old.Version, len(old.Secrets), err)
	}
	if b, err = json.Marshal(old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	refused(t, s, "p", "mail-api")
	refused(t, s, "p", "news-api")
	if v, err := s.Get("mail-api"); err != nil || v != "invented-mail-key" {
		t.Errorf("the value: %q, %v", v, err)
	}
}

func TestStore_OnlyItsProjects(t *testing.T) {
	path := fixture197(t)
	s := openStore(t, path)
	added, err := s.Assign("mail-api", "cli", "p", "q", "p")
	if err != nil || !slices.Equal(added, []string{"p", "q"}) {
		t.Fatalf("added %v, %v", added, err)
	}
	if added, _ := s.Assign("mail-api", "cli", "p"); len(added) != 0 {
		t.Errorf("given again: %v", added)
	}
	for _, p := range []string{"p", "q"} {
		if _, err := s.GetFor(p, "mail-api", time.Now()); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	refused(t, s, "r", "mail-api")
	refused(t, s, "P", "mail-api")
	refused(t, s, "", "mail-api")
	if e := entry(t, s, "mail-api"); !slices.Equal(e.Projects, []string{"p", "q"}) || e.All || e.Unassigned() {
		t.Errorf("listed as %+v", e)
	}
	// A new value keeps the projects.
	if err := s.Set("mail-api", "invented-new"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetFor("p", "mail-api", time.Time{}); err != nil || v != "invented-new" {
		t.Errorf("after a new value: %q, %v", v, err)
	}
	if removed, all, err := s.Unassign("mail-api", "p", "r"); err != nil || all || !slices.Equal(removed, []string{"p"}) {
		t.Errorf("unassign: %v %v %v", removed, all, err)
	}
	refused(t, s, "p", "mail-api")
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v, %v", st.Mode(), err)
	}
	// Deleted and saved again, it is another secret.
	if err := s.Delete("mail-api"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("mail-api", "invented-other"); err != nil {
		t.Fatal(err)
	}
	refused(t, s, "q", "mail-api")
}

func TestStore_AllProjects(t *testing.T) {
	s := openStore(t, fixture197(t))
	mustAssign(t, s, "mail-api", "p")
	for i, want := range []bool{true, false} {
		if changed, err := s.AssignAll("mail-api", "cli"); err != nil || changed != want {
			t.Errorf("time %d: changed %v, %v", i, changed, err)
		}
	}
	if _, err := s.GetFor("any", "mail-api", time.Time{}); err != nil {
		t.Error(err)
	}
	if e := entry(t, s, "mail-api"); !e.All || len(e.Projects) > 0 || e.Unassigned() {
		t.Errorf("listed as %+v", e)
	}
	if _, err := s.Assign("mail-api", "cli", "q"); err == nil {
		t.Error("given to one project, while of all")
	}
	if _, _, err := s.Unassign("mail-api", "q"); err == nil {
		t.Error("taken from one project, while of all")
	}
	if removed, all, err := s.Unassign("mail-api"); err != nil || !all || len(removed) != 0 {
		t.Errorf("unassign: %v %v %v", removed, all, err)
	}
	refused(t, s, "p", "mail-api")
}

// gosidian's own names are refused in every note, there or not.
func TestStore_ReservedNames(t *testing.T) {
	s := openStore(t, fixture197(t))
	for _, name := range []string{"chat.run.00112233aabbccdd", "chat.none"} {
		refused(t, s, "p", name)
		if _, err := s.Assign(name, "cli", "p"); err == nil {
			t.Errorf("%s given to a project", name)
		}
		if _, err := s.AssignAll(name, "cli"); err == nil {
			t.Errorf("%s given to all", name)
		}
	}
	// Even with a grant written into the file by hand.
	path := fixture197(t)
	b, _ := os.ReadFile(path)
	b = []byte(strings.ReplaceAll(string(b), `"updated"`, `"all_projects": {"at": "2026-12-25T00:00:00Z"}, "updated"`))
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	refused(t, s, "p", "chat.run.00112233aabbccdd")
	if err := s.CheckFor("p", "mail-api"); err != nil {
		t.Errorf("the others of the file: %v", err)
	}
	if v, err := s.Get("chat.run.00112233aabbccdd"); err != nil || v == "" {
		t.Errorf("gosidian itself: %v", err)
	}
}

// Missing, nobody's and another project's secret get the same words, so
// that a note tells its writer nothing of the other projects.
func TestStore_TheRefusalTellsNothing(t *testing.T) {
	s := openStore(t, fixture197(t))
	mustAssign(t, s, "mail-api", "hidden-project")
	said := map[string]bool{}
	for _, name := range []string{"mail-api", "news-api", "not-there"} {
		err := s.CheckFor("p", name)
		if err == nil {
			t.Fatalf("%s is p's", name)
		}
		if strings.Contains(err.Error(), "hidden-project") {
			t.Errorf("it names the project: %v", err)
		}
		for _, want := range []string{"gosidian secret assign " + name + " p", "gosidian secret set " + name} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%v, want it to say %q", err, want)
			}
		}
		said[strings.ReplaceAll(err.Error(), name, "NAME")] = true
	}
	if len(said) != 1 {
		t.Errorf("three refusals apart: %v", said)
	}
	// What a note writes and how a project is called end up in a command an
	// owner copies.
	for _, name := range []string{"x; rm -rf /", "$(id)", "Upper", ""} {
		if err := s.CheckFor("p", name); !errors.Is(err, ErrRefused) || strings.Contains(err.Error(), "secret assign") {
			t.Errorf("the name %q: %v", name, err)
		}
	}
	for project, want := range map[string]string{
		"my notes":       "mail-api 'my notes'",
		"a'; reboot; '":  `mail-api 'a'\''; reboot; '\'''`,
		"--all-projects": "mail-api -- '--all-projects'",
		"caffè":          "mail-api 'caffè'",
	} {
		if err := s.CheckFor(project, "mail-api"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the project %q: %v, want %s", project, err, want)
		}
	}
}

// since is a SetSince of fixed times.
type since map[string]time.Time

func (m since) of(p string) time.Time { return m[p] }

// A secret given to an earlier project of the name is not the later one's,
// and a run of the earlier one gets none of the later's.
func TestStore_AnotherProjectOfTheName(t *testing.T) {
	path := fixture197(t)
	s := openStore(t, path)
	names := since{}
	s.SetSince(names.of)
	mustAssign(t, s, "mail-api", "p")
	before := time.Now()
	names["p"] = before.Add(time.Nanosecond)
	refused(t, s, "p", "mail-api")
	if e := entry(t, s, "mail-api"); !e.Unassigned() {
		t.Errorf("listed as %+v", e)
	}
	if added, err := s.Assign("mail-api", "cli", "p"); err != nil || len(added) != 1 {
		t.Fatalf("given to the new project: %v, %v", added, err)
	}
	if _, err := s.GetFor("p", "mail-api", time.Now()); err != nil {
		t.Error(err)
	}
	if _, err := s.GetFor("p", "mail-api", before); !errors.Is(err, ErrRefused) {
		t.Errorf("a run of the earlier project: %v", err)
	}
}

func TestProjectRenamed(t *testing.T) {
	path := fixture197(t)
	s := openStore(t, path)
	names := since{}
	s.SetSince(names.of)
	mustAssign(t, s, "mail-api", "from", "other")
	mustAssign(t, s, "news-api", "to") // of an earlier project
	named := time.Now()
	if err := ProjectRenamed(path, "from", "to", time.Time{}); err != nil {
		t.Fatal(err)
	}
	names["to"] = named
	if err := s.CheckFor("to", "mail-api"); err != nil {
		t.Errorf("the project renamed: %v", err)
	}
	if err := s.CheckFor("other", "mail-api"); err != nil {
		t.Errorf("another project of the secret: %v", err)
	}
	refused(t, s, "from", "mail-api")
	refused(t, s, "to", "news-api")
	// What an earlier project of the name had does not follow a rename.
	if err := ProjectRenamed(path, "to", "third", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	refused(t, s, "third", "mail-api")
}

func TestProjectRemoved(t *testing.T) {
	path := fixture197(t)
	s := openStore(t, path)
	mustAssign(t, s, "mail-api", "p", "q")
	mustAssign(t, s, "news-api", "p")
	if _, err := s.AssignAll("llm-key", "cli"); err != nil {
		t.Fatal(err)
	}
	names, err := ProjectRemoved(path, "p")
	if err != nil || !slices.Equal(names, []string{"mail-api", "news-api"}) {
		t.Fatalf("%v, %v", names, err)
	}
	refused(t, s, "p", "mail-api")
	refused(t, s, "p", "news-api")
	if s.CheckFor("q", "mail-api") != nil || s.CheckFor("p", "llm-key") != nil {
		t.Error("the other projects', or the ones of all, went too")
	}
	// No file: nothing to do, and none is made.
	none := filepath.Join(t.TempDir(), FileName)
	if names, err := ProjectRemoved(none, "p"); err != nil || names != nil {
		t.Errorf("no file: %v, %v", names, err)
	}
	if err := ProjectRenamed(none, "p", "q", time.Time{}); err != nil {
		t.Errorf("no file: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Dir(none)); len(left) != 0 {
		t.Errorf("files made: %v", left)
	}
}
