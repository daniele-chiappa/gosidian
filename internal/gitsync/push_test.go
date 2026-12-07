package gitsync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pushRounds starts a sync that pushes to remote with a push timeout of
// limit, and gives a round: a note written, a commit, its push, which must
// end within 20 s.
func pushRounds(t *testing.T, remote string, limit time.Duration) (*Sync, func(name string) time.Duration) {
	t.Helper()
	dir := t.TempDir()
	cfg := testCfg()
	cfg.Remote = remote
	cfg.Push = true
	cfg.PushTimeout = limit
	s := New(dir, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := s.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	return s, func(name string) time.Duration {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		start := time.Now()
		go func() {
			s.TriggerCommit()
			s.Flush()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: the push is still running after 20 s", name)
		}
		return time.Since(start)
	}
}

// A push to an HTTP remote that stops answering ends (IMP-251): it ran with
// no limit, holding the commits' lock, and every commit after it waited for
// good. git's own limit ends it at half git.push_timeout, with git's
// message; the next round commits.
func TestSync_PushToAStalledHTTPRemoteEnds(t *testing.T) {
	requireGit(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release) // before Close, which waits for the requests

	s, round := pushRounds(t, srv.URL+"/vault.git", 4*time.Second)
	if took := round("a.md"); took > 10*time.Second {
		t.Errorf("the round took %s, with a timeout of 4 s", took)
	}
	if st := s.Status(); st.Healthy || !strings.Contains(st.LastError, "git push") {
		t.Errorf("status %+v, want the push's failure", st)
	}
	round("b.md")
	out, err := gitIn(context.Background(), s.vaultDir, nil, "", "ls-tree", "-r", "--name-only", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "a.md\n") || !strings.Contains(out, "b.md\n") {
		t.Errorf("HEAD after two rounds:\n%s", out)
	}
}

// A push by another transport that stops answering, where git has no limit
// of its own, is stopped at git.push_timeout, git and the command it runs
// for the remote with it (IMP-251). The error names the setting.
func TestSync_PushStopsAtItsTimeout(t *testing.T) {
	requireGit(t)
	// The ext transport runs a command as the remote: one that never says
	// a word. git refuses it unless allowed, here from the environment, as
	// an operator's GIT_CONFIG pairs are.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.ext.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	s, round := pushRounds(t, "ext::sleep 600", time.Second)
	if took := round("a.md"); took > 10*time.Second {
		t.Errorf("the round took %s, with a timeout of 1 s", took)
	}
	if st := s.Status(); st.Healthy || !strings.Contains(st.LastError, "push_timeout") {
		t.Errorf("status %+v, want the push's timeout named", st)
	}
}
