package v1

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
)

// A rollup counts, for its reader, only the notes they may see: a member
// gets the notes about a row in the projects they read, the owner all.
func TestRollups_ReaderScope(t *testing.T) {
	f, bob := countsFixture(t)
	db := "---\ntitle: Tasks\ntype: database\nsource: alpha/tasks\nfields:\n" +
		"  status: {type: select, options: [todo, done]}\n" +
		"  here:\n    type: rollup\n    from: alpha/links\n    where: [about contains this]\n" +
		"  there:\n    type: rollup\n    from: gamma/links\n    where: [about contains this]\n" +
		"---\n\n# Tasks\n"
	f.seedNote(t, "alpha/db.md", db)
	for i := 0; i < 3; i++ {
		f.seedNote(t, fmt.Sprintf("alpha/tasks/T-%d.md", i), fmt.Sprintf("---\ntitle: Task %d\nstatus: todo\n---\n", i))
	}
	for i := 0; i < 5; i++ {
		about := fmt.Sprintf("---\ntitle: L%d\nabout: \"[[T-%d]]\"\n---\n", i, i%2)
		f.seedNote(t, fmt.Sprintf("alpha/links/l%d.md", i), about)
		f.seedNote(t, fmt.Sprintf("gamma/links/l%d.md", i), about)
	}
	if err := f.projects.Set("gamma", projects.Flags{Visibility: projects.VisibilityPrivate}); err != nil {
		t.Fatal(err)
	}
	query := `{"from":["alpha/tasks"],"fields":["here","there"],"sort":"title"}`
	for who, bearer := range map[string]string{"owner": f.bearer, "member": bob} {
		w := f.request(http.MethodPost, "/api/v1/query", query, map[string]string{"Authorization": "Bearer " + bearer})
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", who, w.Code, body)
		}
		want := []string{`"here":3`, `"here":2`}
		if who == "owner" {
			want = append(want, `"there":3`, `"there":2`)
		} else if strings.Contains(body, `"there":3`) || strings.Contains(body, `"there":2`) || strings.Count(body, `"there":0`) != 3 {
			t.Errorf("member: a count from gamma: %s", body)
		}
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: no %s in %s", who, s, body)
			}
		}
	}
}
