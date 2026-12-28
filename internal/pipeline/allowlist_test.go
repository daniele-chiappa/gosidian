package pipeline

import "testing"

// An address of the allowlist lets through what is under it, not another
// host whose name begins like it.
func TestAllowed_MatchesTheHostWhole(t *testing.T) {
	e := &Engine{cfg: Config{HTTPAllowlist: []string{"https://api.example.com", "http://192.0.2.7:80", "https://files.example.com/public/", "https://q.example.com/find?key=", ""}}}
	for u, want := range map[string]bool{
		"https://api.example.com":                         true,
		"https://api.example.com/":                        true,
		"https://api.example.com/v1/items?x=1":            true,
		"https://API.example.com/v1":                      true,
		"https://api.example.com?x=1":                     true,
		"http://api.example.com/":                         false,
		"https://api.example.com.example.net/":            false,
		"https://api.example.community/":                  false,
		"https://api.example.com:8443/":                   false,
		"https://api.example.com@example.net/":            false,
		"http://192.0.2.7:80/x":                           true,
		"http://192.0.2.7:8080/x":                         false,
		"http://192.0.2.70/x":                             false,
		"https://files.example.com/public/a.txt":          true,
		"https://files.example.com/public/a/../b.txt":     true,
		"https://files.example.com/public/../private/a":   false,
		"https://files.example.com/public/%2e%2e/private": false,
		"https://files.example.com/public/..%2fprivate":   false,
		"https://files.example.com/public/a..b/c...txt":   true,
		"https://files.example.com/private/":              false,
		"https://q.example.com/find?key=a/../b":           true,
		"https://q.example.com/find?other=1":              false,
		"ftp://api.example.com/":                          false,
	} {
		if got := e.allowed(u); got != want {
			t.Errorf("%s: %v, want %v", u, got, want)
		}
	}
}
