package server

import (
	"strings"
	"testing"

	apiv1 "github.com/gosidian/gosidian/internal/api/v1"
)

// The route families are the router's: a route added without its family
// counted as other in the metrics (18 of them by 2026-11-26), and a family
// left after its route went would only hold a label nothing reaches.
func TestRouteFamilies_TheRoutersOwn(t *testing.T) {
	families, admin := map[string]bool{}, map[string]bool{}
	for _, p := range apiv1.NewRouter(&apiv1.Deps{}).Patterns() {
		if _, after, ok := strings.Cut(p, " "); ok {
			p = after // a method in the pattern
		}
		rest, ok := strings.CutPrefix(p, "/api/v1/")
		if !ok {
			t.Errorf("pattern %q is not under /api/v1/", p)
			continue
		}
		first, deeper, _ := strings.Cut(rest, "/")
		families[first] = true
		if first == "admin" {
			second, _, _ := strings.Cut(deeper, "/")
			admin[second] = true
		}
		if l := routeLabel(p); strings.HasSuffix(l, "/other") {
			t.Errorf("route %s counts as %s in the metrics: add its family", p, l)
		}
	}
	for f := range apiRouteFamilies {
		if !families[f] {
			t.Errorf("family %q has no route", f)
		}
	}
	for f := range apiAdminFamilies {
		if !admin[f] {
			t.Errorf("admin family %q has no route", f)
		}
	}
}

// Every label routeLabel emits must come from a fixed set: an anonymous
// client probing random paths must not be able to mint new Prometheus
// series (BUG-048).
func TestRouteLabel_Bounded(t *testing.T) {
	cases := map[string]string{
		"/":                                 "/",
		"/healthz":                          "/healthz",
		"/metrics":                          "/metrics",
		"/api/v1/notes":                     "/api/v1/notes",
		"/api/v1/notes/gosidian/plans/x.md": "/api/v1/notes/*",
		"/api/v1/projects/foo":              "/api/v1/projects/*",
		"/api/v1/admin/users/abc123":        "/api/v1/admin/users/*",
		"/api/v1/admin/tokens":              "/api/v1/admin/tokens",
		"/api/v1/admin/export.zip":          "/api/v1/admin/export.zip",
		"/api/v1/query":                     "/api/v1/query",
		"/api/v1/admin/whatever/1":          "/api/v1/admin/other",
		"/api/v1/does-not-exist/1234":       "/api/v1/other",
		"/api/v1/login":                     "/api/v1/login",
		"/mcp":                              "/mcp",
		"/mcp/sse":                          "/mcp/*",
		"/oauth/token":                      "/oauth/*",
		"/.well-known/oauth-protected-resource/mcp": "/.well-known/*",
		"/static/app.js":                                   "/static/*",
		"/vault-files/proj/attachments/a.png":              "/vault-files/*",
		"/cal/s3cretS3cretS3cretS3cretS3cretS3cretS3c.ics": "/cal/*",
		"/api/v1/calendar/feeds":                           "/api/v1/calendar/*",
		"/api/v1/admin/calendar-feeds":                     "/api/v1/admin/calendar-feeds",
		"/api/v1/admin/teams/t1":                           "/api/v1/admin/teams/*",
		"/api/v1/run-files/s3cretTicket":                   "/api/v1/run-files/*",
		"/api/v1/pipelines/p/pipelines/a.md/runs":          "/api/v1/pipelines/*",
		"/notes/some/spa/route":                            "/*",
		"/random-" + string(make([]byte, 40)):              "/*",
	}
	for path, want := range cases {
		if got := routeLabel(path); got != want {
			t.Errorf("routeLabel(%q)=%q, want %q", path, got, want)
		}
	}
}
