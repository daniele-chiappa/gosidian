package v1

import (
	"testing"

	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/webauth"
)

// visibleFn answers as canSee for every reader and path, root notes and
// unknown projects included.
func TestVisibleFn_AsCanSee(t *testing.T) {
	f, _ := countsFixture(t)
	if err := f.projects.Set("pub", projects.Flags{Visibility: projects.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	if err := f.projects.Set("inner", projects.Flags{Visibility: projects.VisibilityInternal}); err != nil {
		t.Fatal(err)
	}
	bob, ok := f.webauth.UserByUsername("bob")
	if !ok {
		t.Fatal("no bob")
	}
	readers := map[string]authz.Principal{
		"owner":           {UserID: f.owner.ID, Role: webauth.RoleOwner},
		"restricted":      {UserID: bob.ID, Role: webauth.RoleMember, Restricted: true},
		"member":          {UserID: bob.ID, Role: webauth.RoleMember},
		"guest":           {UserID: "g", Role: webauth.RoleGuest},
		"restrictedguest": {UserID: "g", Role: webauth.RoleGuest, Restricted: true},
		"zero":            {},
	}
	paths := []string{"alpha/a.md", "alpha/sub/b.md", "beta/b.md", "gamma/g1.md", "pub/p.md", "inner/i.md", "root.md", "nope/x.md", "alpha", "", "pub/q.md", "gamma/g2.md"}
	for name, p := range readers {
		visible := f.router.visibleFn(p)
		for _, path := range paths {
			if got, want := visible(path), f.router.canSee(p, path); got != want {
				t.Errorf("%s, %q: visibleFn %v, canSee %v", name, path, got, want)
			}
		}
	}
}
