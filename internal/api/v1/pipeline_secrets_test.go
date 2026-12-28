package v1

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/secrets"
)

// The check of a block says whether its project may use the secrets it
// names, to who reads the project and to nobody else.
func TestPipelineCheck_Secrets(t *testing.T) {
	store, err := secrets.Open(filepath.Join(t.TempDir(), secrets.FileName), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("api-key", "invented-value"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Assign("api-key", "test", "Private"); err != nil {
		t.Fatal(err)
	}
	f := newPipelineFixtureSecrets(t, pipeline.Config{}, store)
	f.setVisibility(t, "Private", projects.VisibilityPrivate)
	src := "nodes: [{id: get, use: http.request, with: {url: https://api.example.com, secret_header: X-Api-Key=api-key}}]"
	check := func(path string) (int, string) {
		t.Helper()
		w := f.doAuthRecorder(http.MethodPost, "/api/v1/pipeline-check", mustJSON(t, map[string]any{"source": src, "path": path}), nil)
		return w.code, w.body
	}
	if code, body := check("Private/pipelines/copy.md"); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Errorf("in its project: %d %s", code, body)
	}
	if code, body := check(""); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Errorf("a block of no note: %d %s", code, body)
	}
	code, body := check("Alpha/pipelines/copy.md")
	var out struct {
		OK      bool   `json:"ok"`
		Problem string `json:"problem"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || code != http.StatusOK || out.OK || !strings.Contains(out.Problem, "gosidian secret assign api-key Alpha") {
		t.Errorf("in another project: %d %s", code, body)
	}
	if strings.Contains(body, "Private") || strings.Contains(body, "invented-value") {
		t.Errorf("it tells whose it is, or its value: %s", body)
	}
	w := f.request(http.MethodPost, "/api/v1/pipeline-check", mustJSON(t, map[string]any{"source": src, "path": "Private/pipelines/copy.md"}),
		map[string]string{"Authorization": "Bearer " + f.memberToken(t)})
	if w.Code != http.StatusNotFound {
		t.Errorf("a project the caller does not read: %d %s", w.Code, w.Body)
	}
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/pipelines", "", nil); strings.Contains(w.body, "secret_problem") {
		t.Errorf("a problem of no secret in the list: %s", w.body)
	}
}
