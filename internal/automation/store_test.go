package automation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

// A rule whose first action went to the runner is saved with its key in
// pending and an empty fired, which omitempty leaves out of the file. Read
// back after a restart, the run that ended meanwhile settles into fired: it
// must not find a nil map there, or every start panics until jobs.db forgets
// the run.
func TestSettleAfterRestartWithNoFired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automations.json")
	db, rule, key := "p/tasks.md", "remind", "p/tasks/a.md@2026-12-01"
	saved := map[string]any{"rules": map[string]any{
		Rule{Name: rule}.Key(db): map[string]any{
			"first_seen": "2026-11-01T00:00:00Z",
			"last_seen":  "2026-11-30T00:00:00Z",
			"pending":    map[string]string{key: "run-1"},
		},
	}}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := New(nil, NewStore(path), time.UTC, nil)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(actionInput{Rule: rule, Action: "handoff", Keys: []string{key}})
	done := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	run := jobs.Run{ID: "run-1", Ref: db, Status: jobs.Done, Finished: done, Input: in}

	e.mu.Lock()
	settled := e.settle(run, nil)
	rs := e.state.Rules[Rule{Name: rule}.Key(db)]
	e.mu.Unlock()
	if !settled {
		t.Fatal("the run did not settle")
	}
	if got := rs.Fired[key]; !got.Equal(done) {
		t.Errorf("fired[%s] = %v, want %v", key, got, done)
	}
	if len(rs.Pending) != 0 {
		t.Errorf("pending = %v, want none", rs.Pending)
	}
}
