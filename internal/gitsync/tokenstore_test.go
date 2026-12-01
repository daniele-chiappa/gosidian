package gitsync

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/config"
)

// writeToken writes gitsync.json as an operator does, by hand.
func writeToken(t *testing.T, path, token string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(`{"token": "`+token+`", "updated_at": "2026-11-30T10:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The token is read when the store opens and again when the file changes,
// without a restart; no file is no token.
func TestTokenStore_ReadsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gitsync.json")
	ts, err := OpenTokenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := ts.Get(); got != "" {
		t.Errorf("no file: %q, want no token", got)
	}
	writeToken(t, path, "glpat-one")
	if got := ts.Get(); got != "glpat-one" {
		t.Errorf("written: %q", got)
	}
	ts2, err := OpenTokenStore(path)
	if err != nil || ts2.Get() != "glpat-one" {
		t.Errorf("opened again: %q, %v", ts2.Get(), err)
	}
	writeToken(t, path, "glpat-two-longer")
	if got := ts.Get(); got != "glpat-two-longer" {
		t.Errorf("rewritten: %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := ts.Get(); got != "" {
		t.Errorf("removed: %q, want no token", got)
	}
}

// A file rewritten within the same tick of a coarse clock keeps its time:
// its size tells it apart, and the new token is read.
func TestTokenStore_SameTimeAnotherFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gitsync.json")
	writeToken(t, path, "glpat-one")
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	ts, err := OpenTokenStore(path)
	if err != nil || ts.Get() != "glpat-one" {
		t.Fatalf("open: %q, %v", ts.Get(), err)
	}
	writeToken(t, path, "glpat-two-longer")
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	if got := ts.Get(); got != "glpat-two-longer" {
		t.Errorf("rewritten at the same time: %q, want the new token", got)
	}
}

// A file that is not JSON fails the open, as the start should; a folder
// that does not exist yet is no token.
func TestTokenStore_OpenErrors(t *testing.T) {
	dir := t.TempDir()
	if ts, err := OpenTokenStore(filepath.Join(dir, "nested", "missing", "gitsync.json")); err != nil || ts.Get() != "" {
		t.Errorf("missing folder: %v", err)
	}
	bad := filepath.Join(dir, "gitsync.json")
	if err := os.WriteFile(bad, []byte("token=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTokenStore(bad); err == nil {
		t.Error("a file that is not JSON opened")
	}
}

func TestAuthToken_EnvWinsOverFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gitsync.json")
	writeToken(t, path, "from-file")
	ts, _ := OpenTokenStore(path)

	cfg := config.GitConfig{TokenEnv: "GOSIDIAN_TEST_TOKEN_PRECEDENCE"}
	s := New(dir, cfg)
	s.SetTokenStore(ts)

	// 1. env unset → file wins
	t.Setenv("GOSIDIAN_TEST_TOKEN_PRECEDENCE", "")
	if got := s.authToken(); got != "from-file" {
		t.Errorf("env unset: got %q, want from-file", got)
	}

	// 2. env set → env wins
	t.Setenv("GOSIDIAN_TEST_TOKEN_PRECEDENCE", "from-env")
	if got := s.authToken(); got != "from-env" {
		t.Errorf("env set: got %q, want from-env", got)
	}

	// 3. env unset, file removed → empty
	t.Setenv("GOSIDIAN_TEST_TOKEN_PRECEDENCE", "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := s.authToken(); got != "" {
		t.Errorf("env unset + file removed: got %q, want empty", got)
	}
}

func TestAuthToken_FileFallbackWithoutTokenEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gitsync.json")
	writeToken(t, path, "file-only")
	ts, _ := OpenTokenStore(path)

	// No TokenEnv configured at all → file is the only source.
	s := New(dir, config.GitConfig{})
	s.SetTokenStore(ts)

	if got := s.authToken(); got != "file-only" {
		t.Errorf("got %q, want file-only", got)
	}
}
