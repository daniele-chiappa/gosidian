package pipeline

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

// A service says how long to wait, up to max_retry_after, whichever node
// calls it.
func TestRetryAfter_UpToTheCeiling(t *testing.T) {
	nodes := map[string]string{
		"http.request": "{id: a, use: http.request, with: {url: URL/x}, retry: {attempts: 2, backoff: 1s}}",
		"llm.chat":     "{id: a, use: llm.chat, with: {prompt: hi}, retry: {attempts: 2, backoff: 1s}}",
	}
	for name, c := range map[string]struct {
		header string
		most   time.Duration
		want   time.Duration
	}{
		"under it":             {"600", 0, 10 * time.Minute},
		"over the default":     {"86400", 0, time.Hour},
		"over the setting":     {"86400", 2 * time.Hour, 2 * time.Hour},
		"past a duration":      {"99999999999", 0, time.Hour},
		"past an integer":      {"99999999999999999999999", 0, time.Hour},
		"none":                 {"", 0, 30 * time.Second},
		"none, lower ceiling":  {"", 10 * time.Second, 10 * time.Second},
		"no number of seconds": {"soon", 0, 30 * time.Second},
	} {
		for use, node := range nodes {
			t.Run(use+", "+name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if c.header != "" {
						w.Header().Set("Retry-After", c.header)
					}
					w.WriteHeader(http.StatusTooManyRequests)
				}))
				defer srv.Close()
				e, host := newEngine(t, Config{HTTPAllowlist: []string{srv.URL}, MaxRetryAfter: c.most,
					Providers: []Provider{{Name: "default", BaseURL: srv.URL + "/v1", Model: "m"}}})
				host.notes["p/a.md"] = pipelineNote("nodes: [" + strings.ReplaceAll(node, "URL", srv.URL) + "]")
				before := time.Now()
				run, _, err := e.Start(StartRequest{Path: "p/a.md", Trigger: TriggerManual})
				if err != nil {
					t.Fatal(err)
				}
				var st jobs.Step
				eventually(t, func() bool { st = stepOf(t, e, run.ID, "a"); return st.Status == jobs.Queued && st.Attempt == 1 }, "the step queued again")
				if low, high := before.Add(c.want), time.Now().Add(c.want); st.NotBefore.Before(low.Truncate(time.Millisecond)) || st.NotBefore.After(high) {
					t.Errorf("it tries again after %s, want %s", st.NotBefore.Sub(before), c.want)
				}
			})
		}
	}
}
