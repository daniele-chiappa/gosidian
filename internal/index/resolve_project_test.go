package index

import (
	"strings"
	"testing"
)

// targets maps the links of the note at path to the notes they reach.
func targets(t *testing.T, idx *Index, path string) map[string]string {
	t.Helper()
	outs, err := idx.Outlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, o := range outs {
		got[o.Target] = o.TargetPath
	}
	return got
}

func wantTargets(t *testing.T, idx *Index, path string, want map[string]string) {
	t.Helper()
	got := targets(t, idx, path)
	for target, w := range want {
		if got[target] != w {
			t.Errorf("%s: [[%s]] reaches %q, want %q", path, target, got[target], w)
		}
	}
}

// A link by name reaches the note of its own project before another
// project's of the same name, whichever comes first in the alphabet or in
// the index, and whether the name is the other's title or its file name
// (BUG-169). A path, and a name only another project has, reach what they
// did.
func TestResolve_OwnProjectFirst(t *testing.T) {
	idx := openTest(t)
	const links = "[[squat]] [[SQUAT#Form]] [[plans/week]] [[README]] [[b/squat]] [[a/squat.md]] [[only b]] [[nowhere]]"
	upsert(t, idx, "a/squat.md", "squat", "# a")
	upsert(t, idx, "a/plans/week.md", "week", "# a")
	upsert(t, idx, "a/README.md", "README", "# a")
	upsert(t, idx, "b/squat.md", "Back squat", "# b")
	upsert(t, idx, "b/plans/week.md", "week", "# b")
	upsert(t, idx, "b/README.md", "Project B", "# b")
	upsert(t, idx, "b/other.md", "Only B", "# b")
	for _, p := range []string{"a", "b", "c"} {
		upsert(t, idx, p+"/links.md", "links", links)
	}
	upsert(t, idx, "root.md", "root", links)
	inA := map[string]string{
		"squat": "a/squat.md", "SQUAT#Form": "a/squat.md", "plans/week": "a/plans/week.md", "README": "a/README.md",
		"b/squat": "b/squat.md", "a/squat.md": "a/squat.md", "only b": "b/other.md", "nowhere": "",
	}
	inB := map[string]string{
		"squat": "b/squat.md", "SQUAT#Form": "b/squat.md", "plans/week": "b/plans/week.md", "README": "b/README.md",
		"b/squat": "b/squat.md", "a/squat.md": "a/squat.md", "only b": "b/other.md", "nowhere": "",
	}
	check := func(when string) {
		t.Helper()
		t.Log(when)
		wantTargets(t, idx, "a/links.md", inA)
		wantTargets(t, idx, "b/links.md", inB)
		// Neither a project with no such note nor the vault's root has one
		// to prefer: the first by path.
		wantTargets(t, idx, "c/links.md", inA)
		wantTargets(t, idx, "root.md", inA)
	}
	check("as written")
	if err := idx.ResolveAll(); err != nil {
		t.Fatal(err)
	}
	check("after the boot scan's ResolveAll")
	backs, err := idx.Backlinks("b/squat.md", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range backs {
		if b.Path == "root.md" || b.Path == "a/links.md" || b.Path == "c/links.md" {
			continue // [[b/squat]]
		}
		if b.Path != "b/links.md" {
			t.Errorf("backlink from %s", b.Path)
		}
	}
}

// A project whose name starts as another's is not its own.
func TestResolve_OwnProjectIsTheWholeName(t *testing.T) {
	idx := openTest(t)
	upsert(t, idx, "a-old/squat.md", "squat", "# old")
	upsert(t, idx, "a/squat.md", "squat", "# a")
	upsert(t, idx, "a/links.md", "links", "[[squat]]")
	upsert(t, idx, "a-old/links.md", "links", "[[squat]]")
	wantTargets(t, idx, "a/links.md", map[string]string{"squat": "a/squat.md"})
	wantTargets(t, idx, "a-old/links.md", map[string]string{"squat": "a-old/squat.md"})
}

// The note of the project written after the link takes it from the other
// project's, and gives it back when it goes: without a restart, as the
// preview shows it at once (BUG-169).
func TestResolve_OwnProjectNoteWrittenLater(t *testing.T) {
	idx := openTest(t)
	upsert(t, idx, "a/squat.md", "squat", "# a")
	upsert(t, idx, "b/links.md", "links", "[[squat]] [[a/squat]] [[Deep Squat]]")
	upsert(t, idx, "c/links.md", "links", "[[squat]]")
	wantTargets(t, idx, "b/links.md", map[string]string{"squat": "a/squat.md", "a/squat": "a/squat.md", "Deep Squat": ""})

	upsert(t, idx, "b/squat.md", "Deep squat", "# b")
	wantTargets(t, idx, "b/links.md", map[string]string{"squat": "b/squat.md", "a/squat": "a/squat.md", "Deep Squat": "b/squat.md"})
	wantTargets(t, idx, "c/links.md", map[string]string{"squat": "a/squat.md"})

	if err := idx.Delete("b/squat.md"); err != nil {
		t.Fatal(err)
	}
	wantTargets(t, idx, "b/links.md", map[string]string{"squat": "a/squat.md", "a/squat": "a/squat.md", "Deep Squat": ""})
}

// For a reader who does not see a project, a link resolves as if its notes
// were not there: by path, by title and by name, to the next note that
// answers, and the count of the broken links follows (BUG-179).
func TestResolveVisible(t *testing.T) {
	idx := openTest(t)
	upsert(t, idx, "a/plan.md", "Plan", "# a")
	upsert(t, idx, "a/old.md", "Shared", "# a")
	upsert(t, idx, "b/plan.md", "Plan of b", "# b")
	upsert(t, idx, "b/new.md", "Shared", "# b")
	upsert(t, idx, "b/a/plan.md", "Nested", "# b")
	upsert(t, idx, "p/links.md", "links", "[[a/plan]] [[plan]] [[shared]] [[old]] [[old.png]] [[links]]")
	notA := func(p string) bool { return !strings.HasPrefix(p, "a/") }
	for target, want := range map[string][2]string{
		"a/plan": {"a/plan.md", "b/a/plan.md"},
		"plan":   {"a/plan.md", "b/a/plan.md"},
		"shared": {"a/old.md", "b/new.md"},
		"old#x":  {"a/old.md", ""},
		"links":  {"p/links.md", "p/links.md"},
		"":       {"", ""},
	} {
		if got := idx.ResolveVisible("p/links.md", target, nil); got != want[0] || got != idx.Resolve("p/links.md", target) {
			t.Errorf("[[%s]] reaches %q, want %q", target, got, want[0])
		}
		if got := idx.ResolveVisible("p/links.md", target, notA); got != want[1] {
			t.Errorf("[[%s]] without a reaches %q, want %q", target, got, want[1])
		}
	}
	for _, c := range []struct {
		visible func(string) bool
		want    int
	}{{nil, 1}, {notA, 2}, {func(p string) bool { return strings.HasPrefix(p, "p/") }, 5}} {
		if broken, _, err := idx.MaintenanceCounts("p", 0, nil, c.visible); err != nil || broken != c.want {
			t.Errorf("broken links: %d, %v, want %d", broken, err, c.want)
		}
	}
}
