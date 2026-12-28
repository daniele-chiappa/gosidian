package pipeline

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gosidian/gosidian/internal/jobs"
)

// The elements of an each spend the tokens of one run: the cap stops the
// element that could pass it, not only the next node.
func TestMaxLLMTokens_InAnEach(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":90,"completion_tokens":10,"total_tokens":100}}`)
	}))
	t.Cleanup(srv.Close)
	e, host := newEngine(t, Config{Providers: []Provider{{Name: "default", BaseURL: srv.URL + "/v1", Model: "m"}}, MaxLLMTokens: 250})
	host.notes["p/each.md"] = pipelineNote(`
nodes:
  - id: ask
    use: llm.chat
    each: "{{ trigger.list }}"
    with: {prompt: "{{ item }}", max_tokens: 60}
`)
	run, _, err := e.Start(StartRequest{Path: "p/each.md", Trigger: TriggerManual, Input: map[string]any{"list": []any{"a", "b", "c", "d", "e"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, jobs.Failed)
	if n := calls.Load(); n != 2 {
		t.Errorf("%d calls, want 2: the third could pass the cap", n)
	}
	if st := stepOf(t, e, run.ID, "ask"); !strings.Contains(st.Error, "element 2: the run used 200 LLM tokens") {
		t.Errorf("error %q", st.Error)
	}
}
