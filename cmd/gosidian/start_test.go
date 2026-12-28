package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/secrets"
	"github.com/gosidian/gosidian/internal/vault"
)

// The server, and a command that fails, end the process: they run in a
// child, this test binary started again as gosidian itself.
func TestMain(m *testing.M) {
	if os.Getenv("GOSIDIAN_TEST_MAIN") != "" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// child is a server in a process of its own.
type child struct {
	cmd  *exec.Cmd
	url  string
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{} // closed once the process ended
}

func (c *child) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

// log is what the process has written so far, on both outputs.
func (c *child) log() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

// gosidianCmd is the command `gosidian <args>`, with no GOSIDIAN_* variable
// but those of env.
func gosidianCmd(env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOSIDIAN_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(append(cmd.Env, "GOSIDIAN_TEST_MAIN=1"), env...)
	return cmd
}

// runGosidian runs `gosidian <args>` to its end: its output and exit code.
func runGosidian(t *testing.T, env []string, stdin string, args ...string) (string, int) {
	t.Helper()
	cmd := gosidianCmd(env, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// launchServer starts the server on vaultDir, and does not wait for it.
func launchServer(t *testing.T, vaultDir string, env ...string) *child {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	c := &child{cmd: gosidianCmd(env, "--vault", vaultDir, "--addr", addr), url: "http://" + addr, done: make(chan struct{})}
	c.cmd.Stdout, c.cmd.Stderr = c, c
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = c.cmd.Wait(); close(c.done) }()
	t.Cleanup(func() {
		_ = c.cmd.Process.Kill()
		<-c.done
		if t.Failed() {
			t.Logf("the server's log:\n%s", c.log())
		}
	})
	return c
}

// startServer starts the server on vaultDir and waits until it is ready.
func startServer(t *testing.T, vaultDir string, env ...string) *child {
	t.Helper()
	c := launchServer(t, vaultDir, env...)
	eventually(t, "the server to be ready", func() bool {
		resp, err := http.Get(c.url + "/healthz")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
	return c
}

// stop sends SIGTERM.
func (c *child) stop(t *testing.T) {
	t.Helper()
	if err := c.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
}

// ended waits for the process to end, and returns its exit code.
func (c *child) ended(t *testing.T) int {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(30 * time.Second):
		t.Fatal("the process did not end")
	}
	return c.cmd.ProcessState.ExitCode()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited 30 s for %s", what)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mcpClient is a session with the server's MCP endpoint.
type mcpClient struct{ url, token, session string }

// call makes a JSON-RPC request in the session, and returns the answer; ""
// when the server gave none.
func (m *mcpClient) call(method, params string) string {
	req, err := http.NewRequest(http.MethodPost, m.url+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+m.token)
	if m.session != "" {
		req.Header.Set("Mcp-Session-Id", m.session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		m.session = s
	}
	answer, _ := io.ReadAll(resp.Body)
	return string(answer)
}

// createNote writes a note of the vault in dir, and says whether the server
// took it.
func (m *mcpClient) createNote(dir, path string) bool {
	m.call("tools/call", fmt.Sprintf(`{"name":"memory_create","arguments":{"path":%q,"content":"# A note"}}`, path))
	_, err := os.Stat(filepath.Join(dir, path))
	return err == nil
}

// holdRead makes path a pipe, so that the server stops where it reads that
// file until the returned function is called with the content.
func holdRead(t *testing.T, path string) (answer func(content string)) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	// Read-write: opening it waits for no reader.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return func(content string) {
		if _, err := f.WriteString(content); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
}

// startWindow is how long the tests of the order of the start hold it: the
// time given to what must not happen yet.
const startWindow = 500 * time.Millisecond

// A batch of an IN folder whose quiet time passed while the server was
// stopped closes at the first scan after the start, and its pipeline runs.
// The scan did not wait for the pipelines to be there: a batch it closed
// before them (here the secrets are slow to read) started none, ever.
func TestStart_INBatchClosedAtTheFirstScan(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, ".gosidian")
	writeFile(t, filepath.Join(dir, "p", "pipelines", "arrivals.md"),
		"---\ntitle: Arrivals\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: in, batch: true}\nnodes: [{id: a, use: starlark, with: {code: 'output = 1'}}]\n```\n")
	writeFile(t, filepath.Join(dir, "p", "IN", "lot", "a.txt"), "a")
	ps, err := projects.Open(filepath.Join(state, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Set("p", projects.Flags{UseIN: true, UsePipelines: true}); err != nil {
		t.Fatal(err)
	}
	v := vault.New(dir)
	v.SetINProjects(ps.UsesIN)
	in, err := infolder.Open(filepath.Join(state, "in.db"), v, ps.INNames,
		infolder.Options{Now: func() time.Time { return time.Now().UTC().Add(-time.Hour) }})
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Scan("p"); err != nil {
		t.Fatal(err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}

	readSecrets := holdRead(t, filepath.Join(state, secrets.FileName))
	c := launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", secrets.EnvVar+"="+base64.StdEncoding.EncodeToString(make([]byte, 32)))
	eventually(t, "the job runner", func() bool { return strings.Contains(c.log(), "automations: enabled") })
	time.Sleep(startWindow)
	readSecrets("{}")
	store, err := jobs.Open(filepath.Join(state, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	eventually(t, "the run of the batch's pipeline", func() bool {
		runs, err := store.Runs(jobs.RunFilter{Ref: "p/pipelines/arrivals.md"})
		if err != nil {
			t.Fatal(err)
		}
		return len(runs) > 0
	})
}

// A start that ends refusing its configuration has started no work: the
// steps queued ran for as long as the start went on, at every attempt of a
// supervisor that starts it again.
func TestStart_RefusedConfigRunsNoStep(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, ".gosidian")
	if err := os.Mkdir(state, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := jobs.Open(filepath.Join(state, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, _, err := store.CreateRun(jobs.Run{Kind: pipeline.Kind, Ref: "p/pipelines/x.md", Project: "p"}, []jobs.Step{{Name: "a", Status: jobs.Queued}})
	if err != nil {
		t.Fatal(err)
	}
	readClients := holdRead(t, filepath.Join(state, "oauth_clients.json"))
	c := launchServer(t, dir, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_OAUTH_ENABLED=true",
		"GOSIDIAN_OAUTH_ISSUER=https://notes.example.org", "GOSIDIAN_TRUSTED_PROXIES=not-an-address")
	eventually(t, "the pipelines", func() bool { return strings.Contains(c.log(), "pipelines: enabled") })
	time.Sleep(startWindow)
	readClients("{}")
	if code := c.ended(t); code != 1 || !strings.Contains(c.log(), "webauth.trusted_proxies") {
		t.Fatalf("exit code %d, want the refusal of the configuration:\n%s", code, c.log())
	}
	steps, err := store.Steps(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if steps[0].Status != jobs.Queued || steps[0].Attempt != 0 {
		t.Errorf("the step is %s after %d attempt(s), want it still queued", steps[0].Status, steps[0].Attempt)
	}
}

// pushingServer is a server with a git remote whose push waits for the
// test, on a vault with one note not yet in git.
type pushingServer struct {
	*child
	client      *mcpClient
	dir, remote string
	pushing     func() bool // whether a push has reached the remote
	release     func()      // lets the push end
}

func startPushingServer(t *testing.T) *pushingServer {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir, remote, signals := t.TempDir(), filepath.Join(t.TempDir(), "remote.git"), t.TempDir()
	runGit(t, "init", "--bare", "-b", "main", remote)
	hook := filepath.Join(remote, "hooks", "pre-receive")
	writeFile(t, hook, "#!/bin/sh\ntouch '"+signals+"/pushing'\nwhile [ ! -e '"+signals+"/go' ]; do sleep 0.05; done\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.Open(filepath.Join(dir, ".gosidian", "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := tokens.Create("test", nil, []string{auth.ScopeRead, auth.ScopeWrite}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	c := startServer(t, dir, "GOSIDIAN_GIT_ENABLED=true", "GOSIDIAN_GIT_PUSH=true", "GOSIDIAN_GIT_REMOTE="+remote, "GOSIDIAN_GIT_DEBOUNCE=1h")
	s := &pushingServer{child: c, client: &mcpClient{url: c.url, token: token}, dir: dir, remote: remote,
		pushing: func() bool { _, err := os.Stat(filepath.Join(signals, "pushing")); return err == nil },
		release: func() { writeFile(t, filepath.Join(signals, "go"), "") }}
	s.client.call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	if !s.client.createNote(dir, "p/before.md") {
		t.Fatal("the server refused a note")
	}
	return s
}

func runGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// A write the server takes while it shuts down is in the last commit: the
// listeners stayed open during that commit's push, and a write taken then
// was in no commit until the next change.
func TestShutdown_NoWriteAfterTheLastCommit(t *testing.T) {
	s := startPushingServer(t)
	s.stop(t)
	eventually(t, "the last push", s.pushing)
	taken := s.client.createNote(s.dir, "p/during.md")
	s.release()
	if code := s.ended(t); code != 0 {
		t.Errorf("exit code %d", code)
	}
	files := runGit(t, "-C", s.dir, "ls-tree", "-r", "--name-only", "HEAD")
	if !strings.Contains(files, "p/before.md") {
		t.Errorf("the last commit lacks the note written before the stop:\n%s", files)
	}
	if taken && !strings.Contains(files, "p/during.md") {
		t.Error("a note taken during the shutdown is in no commit")
	}
}

// One signal waits for the last push, as docker stop's SIGTERM always did;
// a second one, an interrupt or a SIGTERM, ends the process at once, with
// exit code 1 and one line that says what it cut, and leaves the vault and
// its repository whole.
func TestShutdown_ASecondSignalEndsItAtOnce(t *testing.T) {
	for _, second := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(second.String(), func(t *testing.T) {
			s := startPushingServer(t)
			s.stop(t)
			eventually(t, "the last push", s.pushing)
			select {
			case <-s.done:
				t.Fatal("the first signal did not wait for the push")
			case <-time.After(startWindow):
			}
			if err := s.cmd.Process.Signal(second); err != nil {
				t.Fatal(err)
			}
			select {
			case <-s.done:
			case <-time.After(10 * time.Second):
				t.Fatal("the second signal did not end the process")
			}
			if code := s.cmd.ProcessState.ExitCode(); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if n := strings.Count(s.log(), "without waiting for the last git commit and its push"); n != 1 {
				t.Errorf("%d lines say what was cut, want 1", n)
			}
			// The push goes on by itself: the test's folders wait for it.
			s.release()
			head := runGit(t, "-C", s.dir, "rev-parse", "HEAD")
			eventually(t, "git's push", func() bool {
				out, _ := exec.Command("git", "-C", s.dir, "rev-parse", "origin/main").Output()
				return strings.TrimSpace(string(out)) == head
			})
			runGit(t, "-C", s.dir, "fsck", "--full")
			if left, _ := filepath.Glob(filepath.Join(s.dir, ".git", "*.lock")); len(left) > 0 {
				t.Errorf("git's locks left behind: %v", left)
			}
			again := startServer(t, s.dir)
			again.stop(t)
			if code := again.ended(t); code != 0 {
				t.Errorf("the next start ended with %d", code)
			}
		})
	}
}
