package v1

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/webauth"
)

// What the web UI shows an account of the links to a note, and what a search
// counts of them, is the same whether the notes it may not read are there or
// not, when a link would reach one of them first (BUG-183).
func TestEdgesTellNothingOfAnUnreadableNote(t *testing.T) {
	times := regexp.MustCompile(`"(modified|mtime)":("[^"]*"|\d+)`)
	answers := func(role webauth.Role, there bool) map[string]string {
		f := newNotesFixture(t)
		u, err := f.webauth.AddUser("ann", "ann-pass-1234", role)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.webauth.SetRestricted(u.ID, false); err != nil {
			t.Fatal(err)
		}
		bearer, _, err := f.spaTokens.Create(u.ID, "test")
		if err != nil {
			t.Fatal(err)
		}
		if there {
			f.seedNote(t, "vault/n.md", "# Secret")
			f.seedNote(t, "aa/doc.md", "---\ntitle: Doc\n---\n\n[[p/vault/n]] [[q/doc]]")
		}
		f.seedNote(t, "p/vault/n.md", "---\ntitle: Mine\n---\n\nword")
		f.seedNote(t, "p/l.md", "---\ntitle: L\n---\n\n[[vault/n]]")
		f.seedNote(t, "p/rel.md", "---\ntitle: Rel\nrelated: \"[[vault/n]]\"\n---\n\nText.")
		f.seedNote(t, "p/m.md", "---\ntitle: M\n---\n\n[[Doc]]")
		f.seedNote(t, "q/doc.md", "---\ntitle: Doc\n---\n\nword")
		for _, p := range []string{"p", "q"} {
			f.setVisibility(t, p, projects.VisibilityPublic)
		}
		for _, p := range []string{"vault", "aa"} {
			f.setVisibility(t, p, projects.VisibilityPrivate)
		}
		out := map[string]string{}
		get := func(method, path, body string) {
			t.Helper()
			rec := f.req(t, method, path, body, bearer)
			if rec.code != http.StatusOK {
				t.Fatalf("%s = %d %s", path, rec.code, rec.body)
			}
			out[path+body] = times.ReplaceAllString(rec.body, "")
		}
		get(http.MethodGet, "/api/v1/notes/p/vault/n.md/backlinks", "")
		get(http.MethodGet, "/api/v1/notes/q/doc.md/backlinks", "")
		get(http.MethodGet, "/api/v1/graph", "")
		get(http.MethodGet, "/api/v1/graph?project=p", "")
		get(http.MethodGet, "/api/v1/graph?project=p&include_cross=true", "")
		get(http.MethodGet, "/api/v1/search?q=word", "")
		get(http.MethodPost, "/api/v1/query", `{"where":[{"field":"links","op":"contains","value":"[[p/vault/n]]"}],"sort":"path"}`)
		get(http.MethodPost, "/api/v1/query", `{"where":[{"field":"related","op":"contains","value":"[[p/vault/n]]"}],"sort":"path"}`)
		get(http.MethodPost, "/api/v1/preview", mustJSON(t, map[string]string{"path": "p/l.md",
			"markdown": "```view\nfrom: p\nwhere: [\"links contains [[p/vault/n]]\"]\nsort: path\n```"}))
		return out
	}
	for _, role := range []webauth.Role{webauth.RoleMember, webauth.RoleGuest} {
		with, without := answers(role, true), answers(role, false)
		for what, want := range without {
			if with[what] != want {
				t.Errorf("%s, %s\nwith the notes:    %s\nwithout the notes: %s", role, what, with[what], want)
			}
		}
		if got := with["/api/v1/notes/p/vault/n.md/backlinks"]; !strings.Contains(got, "p/l.md") || !strings.Contains(got, "p/rel.md") {
			t.Errorf("%s: backlinks %s", role, got)
		}
	}
}
