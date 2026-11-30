package v1

import (
	"regexp"
	"testing"
)

// keyLine finds what (?m)^key:(.*)$ finds.
func TestKeyLine_AsTheRegexp(t *testing.T) {
	raws := []string{
		"", "status: open", "title: x\nstatus: open\n", "xstatus: a\nstatus: b", "status:", "status:\n",
		"a: 1\n  status: nested\nstatus:  [x, y]  \n", "status: a\r\nnext: b", "notes: x\nstatus-old: y\nstatus: z",
		"\nstatus: after an empty line", "status: first\nstatus: second", "title: status: in a value",
	}
	for _, raw := range raws {
		for _, key := range []string{"status", "title", "a", "next", "missing", "status-old"} {
			m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `:(.*)$`).FindStringSubmatch(raw)
			got, ok := keyLine(raw, key)
			if ok != (m != nil) || (ok && got != m[1]) {
				t.Errorf("keyLine(%q, %q) = %q, %v; the regexp %q", raw, key, got, ok, m)
			}
		}
	}
}
