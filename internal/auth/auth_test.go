package auth

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStore_EmptyThenCreate(t *testing.T) {
	s := newStore(t)
	if !s.Empty() {
		t.Errorf("expected empty store")
	}
	plain, tok, err := s.Create("demo", nil, []string{ScopeRead, ScopeWrite}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if plain == "" || len(plain) < 40 {
		t.Errorf("plaintext too short: %q", plain)
	}
	if tok.ID == "" || len(tok.ID) != 8 {
		t.Errorf("id = %q", tok.ID)
	}
	if s.Empty() {
		t.Errorf("store should not be empty after create")
	}
}

func TestStore_Validate(t *testing.T) {
	s := newStore(t)
	plain, _, _ := s.Create("demo", nil, []string{ScopeRead}, 0, "")

	got, err := s.Validate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "demo" {
		t.Errorf("got name %q", got.Name)
	}
	if !got.HasScope(ScopeRead) || got.HasScope(ScopeWrite) {
		t.Errorf("scopes wrong: %v", got.Scopes)
	}

	if _, err := s.Validate("gosidian_wrong"); err == nil {
		t.Errorf("bogus token should fail")
	}
	if _, err := s.Validate(""); err == nil {
		t.Errorf("empty should fail")
	}
}

func TestStore_Persistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s1, _ := Open(path)
	plain, _, _ := s1.Create("first", []string{"lavoro"}, []string{ScopeRead, ScopeWrite}, 0, "")

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Validate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got.Project != "lavoro" {
		t.Errorf("project = %q", got.Project)
	}
}

func TestStore_Revoke(t *testing.T) {
	s := newStore(t)
	plain, tok, _ := s.Create("to-delete", nil, []string{ScopeRead}, 0, "")
	if err := s.Revoke(tok.ID); err != nil {
		t.Fatal(err)
	}
	if !s.Empty() {
		t.Errorf("store should be empty after revoke")
	}
	if _, err := s.Validate(plain); err == nil {
		t.Errorf("revoked token should fail validation")
	}
	if err := s.Revoke("deadbeef"); err == nil {
		t.Errorf("revoke of missing id should fail")
	}
}

func TestStore_Expired(t *testing.T) {
	s := newStore(t)
	plain, _, _ := s.Create("ephemeral", nil, []string{ScopeRead}, -time.Second, "")
	if _, err := s.Validate(plain); err == nil {
		t.Errorf("expired token should fail")
	}
}

func TestToken_AllowsPath(t *testing.T) {
	admin := &Token{}
	scoped := &Token{Project: "lavoro"}

	cases := []struct {
		tok  *Token
		path string
		want bool
	}{
		{admin, "any/note.md", true},
		{admin, "lavoro/x.md", true},
		{scoped, "lavoro/x.md", true},
		{scoped, "lavoro", true},
		{scoped, "other/x.md", false},
		{scoped, "lavorone/x.md", false},
	}
	for _, c := range cases {
		if got := c.tok.AllowsPath(c.path); got != c.want {
			t.Errorf("AllowsPath(%q) project=%q = %v, want %v", c.path, c.tok.Project, got, c.want)
		}
	}
}

// A token with WritePaths writes only strictly under them, and reads its
// whole project as before (IMP-195).
func TestToken_AllowsWriteWritePaths(t *testing.T) {
	rw := []string{ScopeRead, ScopeWrite}
	scoped := &Token{Project: "p", Scopes: rw, WritePaths: []string{"p/kb/", "p/out/"}}
	whole := &Token{Project: "p", Scopes: rw}
	read := &Token{Project: "p", Scopes: []string{ScopeRead}, WritePaths: []string{"p/kb/"}}
	cases := []struct {
		tok  *Token
		path string
		want bool
	}{
		{scoped, "p/kb/a.md", true},
		{scoped, "p/kb/sub/b.md", true},
		{scoped, "p/out/c.md", true},
		{scoped, "p/kb", false},
		{scoped, "p/kbx/a.md", false},
		{scoped, "p/notes.md", false},
		{scoped, "p", false},
		{scoped, "p/kb/../notes.md", false},
		{scoped, "q/kb/a.md", false},
		{whole, "p/notes.md", true},
		{read, "p/kb/a.md", false},
	}
	for _, c := range cases {
		if got := c.tok.AllowsWrite(c.path); got != c.want {
			t.Errorf("AllowsWrite(%q) paths=%v = %v, want %v", c.path, c.tok.WritePaths, got, c.want)
		}
	}
	if !scoped.AllowsPath("p/notes.md") {
		t.Error("write paths narrowed reading")
	}
}

// TestStore_HotReload exercises IMP-006 / BUG-004: a token created by a
// second actor after Open() becomes effective without restart, thanks to the
// lazy mtime-check in Validate / Empty.
func TestStore_HotReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s1, _ := Open(path)
	if !s1.Empty() {
		t.Fatalf("expected empty store")
	}

	// Simulate a second process (the CLI) writing a token to the same file.
	s2, _ := Open(path)
	plain, _, err := s2.Create("via-cli", nil, []string{ScopeRead}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// Force mtime to advance past Open()'s recorded value — on fast
	// filesystems the write can share the same second as Open's stat.
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(path, future, future)

	// s1 was opened before the write — hot-reload must pick up the new token.
	if s1.Empty() {
		t.Errorf("s1 should no longer be empty after external write")
	}
	tok, err := s1.Validate(plain)
	if err != nil {
		t.Fatalf("hot-reloaded token rejected: %v", err)
	}
	if tok.Name != "via-cli" {
		t.Errorf("unexpected token: %+v", tok)
	}
}

// TestStore_HotReload_FileDeleted ensures removing the file drops the
// in-memory snapshot (reverts to auth-disabled bootstrap).
func TestStore_HotReload_FileDeleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s, _ := Open(path)
	plain, _, _ := s.Create("x", nil, []string{ScopeRead}, 0, "")
	if s.Empty() {
		t.Fatal("store should have 1 token")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !s.Empty() {
		t.Errorf("Empty() should observe the deletion")
	}
	if _, err := s.Validate(plain); err == nil {
		t.Errorf("Validate should fail after file deletion")
	}
}

func TestExtractBearer(t *testing.T) {
	if got := ExtractBearer("Bearer xyz"); got != "xyz" {
		t.Errorf("got %q", got)
	}
	if got := ExtractBearer("bearer abc"); got != "abc" {
		t.Errorf("got %q (case-insensitive)", got)
	}
	if got := ExtractBearer(""); got != "" {
		t.Errorf("empty should be empty")
	}
	if got := ExtractBearer("Basic xyz"); got != "" {
		t.Errorf("non-bearer should be empty")
	}
}

func TestStore_SelfImproveOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s, _ := Open(path)
	_, tok, err := s.Create("dogfood", nil, []string{ScopeRead}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// New tokens default to opt-out.
	if s.List()[0].SelfImproveOptIn {
		t.Error("new token should default opt-out")
	}
	// Enrol.
	if err := s.SetSelfImproveOptIn(tok.ID, true); err != nil {
		t.Fatal(err)
	}
	if !s.List()[0].SelfImproveOptIn {
		t.Error("opt-in not set")
	}
	// Persisted across reopen (additive field, no migration).
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.List()[0].SelfImproveOptIn {
		t.Error("opt-in not persisted across reopen")
	}
	// Withdraw.
	if err := s2.SetSelfImproveOptIn(tok.ID, false); err != nil {
		t.Fatal(err)
	}
	if s2.List()[0].SelfImproveOptIn {
		t.Error("opt-in not cleared")
	}
	// Unknown id errors.
	if err := s.SetSelfImproveOptIn("deadbeef", true); err == nil {
		t.Error("unknown id should error")
	}
}

func TestStore_SetToolProfile(t *testing.T) {
	s := newStore(t)
	_, tok, err := s.Create("worker", []string{"proj"}, []string{ScopeRead, ScopeWrite}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if tok.ToolProfile != "" || tok.IsCoreProfile() {
		t.Errorf("fresh token should default to full profile: %+v", tok)
	}
	if err := s.SetToolProfile(tok.ID, "bogus"); err == nil {
		t.Error("invalid profile must be rejected")
	}
	if err := s.SetToolProfile(tok.ID, ToolProfileCore); err != nil {
		t.Fatal(err)
	}
	// Persisted: reopen the store from disk and check the field survived.
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.List()
	if len(got) != 1 || !got[0].IsCoreProfile() {
		t.Errorf("tool profile did not survive reload: %+v", got)
	}
	if err := s.SetToolProfile("nope", ToolProfileCore); err == nil {
		t.Error("unknown token id must error")
	}
}

// Mutations must re-read tokens.json before touching the in-memory slice:
// a token revoked by the CLI while the server runs must not be resurrected
// by the server's next Create/Revoke (BUG-049).
func TestStore_MutationsReloadExternalWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	server, _ := Open(path)
	if _, _, err := server.Create("stale", nil, []string{ScopeRead}, 0, ""); err != nil {
		t.Fatal(err)
	}
	staleID := server.List()[0].ID

	// The CLI (a second process) revokes it and creates another one.
	cli, _ := Open(path)
	if err := cli.Revoke(staleID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cli.Create("via-cli", nil, []string{ScopeRead}, 0, ""); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(path, future, future)

	// The server, unaware, mints a token of its own.
	if _, _, err := server.Create("via-spa", nil, []string{ScopeRead}, 0, ""); err != nil {
		t.Fatal(err)
	}
	fresh, _ := Open(path)
	names := map[string]bool{}
	for _, tok := range fresh.List() {
		names[tok.Name] = true
	}
	if names["stale"] {
		t.Errorf("revoked token resurrected by a stale Create: %v", names)
	}
	if !names["via-cli"] || !names["via-spa"] {
		t.Errorf("expected both via-cli and via-spa on disk, got %v", names)
	}
}

// RotateRefresh replaces the refresh hash only while the presented one is
// current, and keeps the previous one when the save fails (BUG-111, S1-6
// and S1-8).
func TestStore_RotateRefresh(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.CreateGrant("client", []string{"p"}, []string{ScopeRead}, 0, "u1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	if err := s.SetRefresh(g.ID, "h1", exp); err != nil {
		t.Fatal(err)
	}
	if err := s.RotateRefresh(g.ID, "h1", "h2", exp); err != nil {
		t.Fatal(err)
	}
	if err := s.RotateRefresh(g.ID, "h1", "h3", exp); err != ErrRefreshRotated {
		t.Errorf("rotation from a stale hash = %v, want ErrRefreshRotated", err)
	}
	if got, ok := s.ByRefreshHash("h2"); !ok || got.ID != g.ID {
		t.Fatal("the current hash is not h2")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := s.RotateRefresh(g.ID, "h2", "h4", exp); err == nil {
		t.Fatal("a rotation whose save fails succeeded")
	}
	if _, ok := s.ByRefreshHash("h2"); !ok {
		t.Error("a failed save left the presented hash replaced")
	}
}

func TestStore_CreateRun(t *testing.T) {
	s := newStore(t)
	// An empty store runs without tokens: a run token would turn them on.
	if _, _, err := s.CreateRun("run-1-a", "p", true, time.Minute, "", nil); err == nil {
		t.Fatal("a run token on an empty store")
	}
	if _, _, err := s.Create("admin", nil, []string{ScopeRead, ScopeWrite}, 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateRun("run-1-a", "p", true, 0, "", nil); err == nil {
		t.Error("a run token without an expiry")
	}
	if _, _, err := s.CreateRun("run-1-a", "", true, time.Minute, "", nil); err == nil {
		t.Error("a run token without a project")
	}
	plain, tok, err := s.CreateRun("run-1-a", "p", false, time.Minute, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Validate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindRun || !got.IsCoreProfile() || got.HasScope(ScopeWrite) || !got.HasScope(ScopeRead) ||
		fmt.Sprint(got.ProjectList()) != "[p]" || got.ExpiresAt.IsZero() || got.OwnerUserID != "" {
		t.Errorf("run token = %+v", got)
	}
	_, w, err := s.CreateRun("run-1-b", "p", true, time.Minute, "", nil)
	if err != nil || !w.HasScope(ScopeWrite) {
		t.Fatalf("write run token = %+v, %v", w, err)
	}
	// An expired run token left behind goes with the next one; an expired
	// token of another kind stays, for its owner to see.
	expired := func(id string) {
		s.mu.Lock()
		for i := range s.tokens {
			if s.tokens[i].ID == id {
				s.tokens[i].ExpiresAt = time.Now().Add(-time.Second)
			}
		}
		s.mu.Unlock()
	}
	_, user, _ := s.Create("user", []string{"p"}, []string{ScopeRead}, time.Hour, "")
	expired(tok.ID)
	expired(user.ID)
	if _, _, err := s.CreateRun("run-2-a", "p", false, time.Minute, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ByID(tok.ID); ok {
		t.Error("the expired run token is still there")
	}
	if _, ok := s.ByID(user.ID); !ok {
		t.Error("the expired user token went with the run tokens")
	}
	if _, ok := s.ByID(w.ID); !ok {
		t.Error("a live run token went")
	}
}

// A run of a team's task whose role names its tools gets a token that sees
// only those, kept on disk; LimitTools with none sees none (IMP-233).
func TestStore_CreateRunTools(t *testing.T) {
	s := newStore(t)
	if _, _, err := s.Create("admin", nil, []string{ScopeRead, ScopeWrite}, 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateRunLimited("run-1-a", "p", false, time.Minute, "r1", RunLimits{Tools: []string{"vec"}}); err == nil {
		t.Error("tools without LimitTools accepted")
	}
	for _, bad := range []string{"", "a b", "a/b"} {
		if _, _, err := s.CreateRunLimited("run-1-a", "p", false, time.Minute, "r1", RunLimits{Tools: []string{bad}, LimitTools: true}); err == nil {
			t.Errorf("tool %q accepted", bad)
		}
	}
	plain, tok, err := s.CreateRunLimited("run-1-a", "p", false, time.Minute, "r1", RunLimits{Tools: []string{"vec-pg", "layout_render", "vec-pg"}, LimitTools: true})
	if err != nil {
		t.Fatal(err)
	}
	if !tok.LimitTools || fmt.Sprint(tok.Tools) != "[vec-pg layout_render]" {
		t.Errorf("run token = %+v", tok)
	}
	s2, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Validate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !got.AllowsTool("vec-pg", "vec-pg_search") || !got.AllowsTool("layout", "layout_render") || got.AllowsTool("layout", "layout_open") || got.AllowsTool("vec-qdrant", "vec-qdrant_search") {
		t.Errorf("reloaded: %+v", got)
	}
	_, none, err := s.CreateRunLimited("run-1-b", "p", false, time.Minute, "r1", RunLimits{LimitTools: true})
	if err != nil || none.AllowsTool("vec-pg", "vec-pg_search") {
		t.Errorf("a role that names no tool: %+v %v", none, err)
	}
	if _, all, err := s.CreateRun("run-1-c", "p", false, time.Minute, "r1", nil); err != nil || !all.AllowsTool("vec-pg", "vec-pg_search") {
		t.Errorf("a run token without limits: %+v %v", all, err)
	}
}

// A run of a team's task gets a token that writes only in its role's
// folders, kept with its run on disk (IMP-195).
func TestStore_CreateRunWritePaths(t *testing.T) {
	s := newStore(t)
	if _, _, err := s.Create("admin", nil, []string{ScopeRead, ScopeWrite}, 0, ""); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"/p/kb"}, {"p/../q"}, {"p//kb"}, {"p/./kb"}, {"p\\kb"}, {""}, {"q/kb"}, {"pp/kb"}} {
		if _, _, err := s.CreateRun("run-1-a", "p", true, time.Minute, "r1", bad); err == nil {
			t.Errorf("write paths %q accepted", bad)
		}
	}
	if _, _, err := s.CreateRun("run-1-a", "p", false, time.Minute, "r1", []string{"p/kb"}); err == nil {
		t.Error("a read run token with write paths")
	}
	plain, tok, err := s.CreateRun("run-1-a", "p", true, time.Minute, "r1", []string{"p/kb", "p/kb/", "p/out/"})
	if err != nil {
		t.Fatal(err)
	}
	if tok.RunID != "r1" || fmt.Sprint(tok.WritePaths) != "[p/kb/ p/out/]" {
		t.Errorf("run token = %+v", tok)
	}
	// Reloaded from disk, the token keeps its run and its folders.
	s2, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Validate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunID != "r1" || fmt.Sprint(got.WritePaths) != "[p/kb/ p/out/]" || !got.AllowsWrite("p/kb/a.md") || got.AllowsWrite("p/a.md") {
		t.Errorf("reloaded run token = %+v", got)
	}
	// No folders: the whole project, as before.
	_, whole, err := s.CreateRun("run-1-b", "p", true, time.Minute, "r1", nil)
	if err != nil || whole.WritePaths != nil || !whole.AllowsWrite("p/a.md") {
		t.Errorf("unscoped run token = %+v, %v", whole, err)
	}
}

// sameTick sets the file at path back to the time it had when before was
// taken: another process's write landing in the same tick as the last one
// the store saw, on a coarse clock.
func sameTick(t *testing.T, path string, before os.FileInfo) {
	t.Helper()
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// A token revoked by another process (the CLI) stops working even when the
// file it wrote has the time of the one the server read: it is another
// file, and the store reads it (statefile.Check).
func TestStore_RevokedElsewhereInTheSameTick(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s1, _ := Open(path)
	plain, tok, err := s1.Create("x", nil, []string{ScopeRead}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.Validate(plain); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	s2, _ := Open(path)
	if err := s2.Revoke(tok.ID); err != nil {
		t.Fatal(err)
	}
	sameTick(t, path, before)
	if _, err := s1.Validate(plain); err == nil {
		t.Error("a token revoked elsewhere still validates")
	}
}

// The same for a web session revoked elsewhere.
func TestSpaTokens_RevokedElsewhereInTheSameTick(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spa_tokens.json")
	s1, _ := OpenSpaTokens(path)
	plain, tok, err := s1.Create("u1", "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.Validate(plain); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	s2, _ := OpenSpaTokens(path)
	if err := s2.RevokeByID(tok.ID); err != nil {
		t.Fatal(err)
	}
	sameTick(t, path, before)
	if _, err := s1.Validate(plain); err == nil {
		t.Error("a session revoked elsewhere still validates")
	}
}

// A tokens file that no longer parses (a hand edit gone wrong) leaves the
// tokens read before in place, as it did, and says so once, not at every
// request, which read and parsed it again each time.
func TestStore_UnparsableFileSaidOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s, _ := Open(path)
	plain, _, err := s.Create("x", nil, []string{ScopeRead}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	// A first use, whose last-used time is saved: the uses after it save
	// nothing, and the broken file stays on disk.
	if _, err := s.Validate(plain); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	if err := os.WriteFile(path+".new", []byte(`{"tokens": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := s.Validate(plain); err != nil {
			t.Fatalf("the token read before is lost: %v", err)
		}
	}
	if n := strings.Count(buf.String(), "tokens.json"); n != 1 {
		t.Errorf("said %d times, want once: %q", n, buf.String())
	}
	if data, _ := os.ReadFile(path); string(data) != `{"tokens": [` {
		t.Errorf("the broken file was written over: %q", data)
	}
}
