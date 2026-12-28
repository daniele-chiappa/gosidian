package pipeline

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/jobs"
)

// A secret goes to the host the node names: a redirect to another host, one
// the server may call too, is followed without it.
func TestHTTPRequest_ASecretStaysWithItsHost(t *testing.T) {
	got := make(chan string, 1)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.Header.Get("X-Api-Key") }))
	defer other.Close()
	// The same server by another name.
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "sk-test" {
			t.Errorf("the host the node names got the key %q", r.Header.Get("X-Api-Key"))
		}
		to := elsewhere
		if r.URL.Path == "/same" {
			to = other.URL
		}
		http.Redirect(w, r, to, http.StatusFound)
	}))
	defer first.Close()
	e, host := newEngine(t, Config{HTTPAllowlist: []string{first.URL, other.URL, elsewhere}})
	for path, want := range map[string]string{"/same": "sk-test", "/other": ""} {
		host.put("p/get.md", pipelineNote("nodes: [{id: get, use: http.request, with: {url: '"+first.URL+path+"', secret_header: X-Api-Key=or_key}}]"))
		run, _, err := e.Start(StartRequest{Path: "p/get.md", Trigger: TriggerManual})
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, e, run.ID, jobs.Done)
		if key := <-got; key != want {
			t.Errorf("%s: after the redirect the key is %q, want %q", path, key, want)
		}
	}
}
