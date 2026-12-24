package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/auth"
)

// A bridge_filename of "." or ".." named the bridge dir or its parent: a
// package import read it all and then removed it (BUG-102). A whole path
// still works, by its last element.
func TestBridgeFilename_NoDots(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	staged := stagePackage(t, s, "pkg", map[string]string{"a.md": "# A"})
	bridge := filepath.Dir(staged)
	for _, name := range []string{".", "..", "pkg/..", "/"} {
		res, _ := s.handleIngest(ctx, call(map[string]any{"project": "proj", "as": "package", "bridge_filename": name, "dest": "proj/x"}))
		if !res.IsError {
			t.Errorf("bridge_filename %q: want an error, got %s", name, resultText(t, res))
		}
		res, _ = s.handleUploadAttachment(ctx, call(map[string]any{"project": "proj", "bridge_filename": name, "filename": "a.png"}))
		if !res.IsError {
			t.Errorf("upload bridge_filename %q: want an error", name)
		}
	}
	if _, err := os.Stat(filepath.Join(staged, "a.md")); err != nil {
		t.Fatalf("the bridge dir lost its content: %v", err)
	}
	out := packageOut(t, s, ctx, map[string]any{"project": "proj", "as": "package", "bridge_filename": filepath.Join(bridge, "pkg"), "dest": "proj/x"})
	if _, err := s.vault.Load("proj/x/a.md"); err != nil {
		t.Errorf("a whole path no longer imports: %v (%v)", err, out)
	}
}

// A source_path inside the vault reads only what the token may read
// (BUG-103): the vault is always an allowed root, so a token scoped to one
// project imported another, the trash or the state dir into its own.
func TestSourcePath_InsideTheVault(t *testing.T) {
	s, ctx := newScopedServer(t, "A", []string{auth.ScopeRead, auth.ScopeWrite})
	root := s.vault.Root
	png, _ := base64.StdEncoding.DecodeString(onePxPNG)
	for rel, body := range map[string][]byte{
		"A/sub/own.md":            []byte("# own"),
		"B/secret.md":             []byte("# secret"),
		"B/attachments/x.png":     png,
		".gosidian/trash/1__x.md": []byte("# trashed"),
		"state/tokens.json":       []byte("{}"),
		"state/notes.md":          []byte("# state"),
	} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.vault.SetStateDir(filepath.Join(root, "state"))
	bridge := t.TempDir()
	s.SetBridgeDir(bridge)
	link := filepath.Join(bridge, "link.md")
	if err := os.Symlink(filepath.Join(root, "B", "secret.md"), link); err != nil {
		t.Fatal(err)
	}

	for name, src := range map[string]string{
		"another project": filepath.Join(root, "B"),
		"the trash":       filepath.Join(root, ".gosidian", "trash"),
		"the state dir":   filepath.Join(root, "state"),
		"the vault":       root,
	} {
		res, _ := s.handleIngest(ctx, call(map[string]any{"project": "A", "as": "package", "source_path": src, "dest": "A/copy"}))
		if !res.IsError {
			t.Errorf("package from %s: want an error, got %s", name, resultText(t, res))
		}
	}
	for name, src := range map[string]string{
		"a note of another project":  filepath.Join(root, "B", "secret.md"),
		"a link to it in the bridge": link,
		"a note in the state dir":    filepath.Join(root, "state", "notes.md"),
	} {
		res, _ := s.handleIngest(ctx, call(map[string]any{"project": "A", "source_path": src, "note_path": "A/copy.md"}))
		if !res.IsError {
			t.Errorf("note from %s: want an error, got %s", name, resultText(t, res))
		}
	}
	res, _ := s.handleUploadAttachment(ctx, call(map[string]any{"project": "A", "source_path": filepath.Join(root, "B", "attachments", "x.png")}))
	if !res.IsError {
		t.Errorf("attachment of another project: want an error, got %s", resultText(t, res))
	}
	if s.vault.Exists("A/copy.md") || s.vault.Exists("A/copy") {
		t.Error("something was imported")
	}

	// The token's own project stays a valid source.
	out := packageOut(t, s, ctx, map[string]any{"project": "A", "as": "package", "source_path": filepath.Join(root, "A", "sub"), "dest": "A/copy"})
	if _, err := s.vault.Load("A/copy/own.md"); err != nil {
		t.Errorf("own project as a source: %v (%v)", err, out)
	}
}

// A source in a hidden folder of the vault that is no staging root is
// refused saying how to declare it (BUG-137); the trash and another
// project keep the plain refusal.
func TestSourcePath_HiddenFolderSaysHowToStage(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	root := s.vault.Root
	for _, rel := range []string{".staging/n.md", ".gosidian/trash/1__x.md"} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("# x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ingest := func(src string) string {
		t.Helper()
		res, _ := s.handleIngest(ctx, call(map[string]any{"project": "proj", "source_path": src, "note_path": "proj/x.md"}))
		if !res.IsError {
			t.Fatalf("%s: want an error, got %s", src, resultText(t, res))
		}
		return expectError(t, res)
	}
	if msg := ingest(filepath.Join(root, ".staging", "n.md")); !strings.Contains(msg, "GOSIDIAN_MCP_ALLOWED_UPLOAD_ROOTS") || !strings.Contains(msg, "hidden folder") {
		t.Errorf("a staging dot folder: %q", msg)
	}
	if msg := ingest(filepath.Join(root, ".gosidian", "trash", "1__x.md")); strings.Contains(msg, "UPLOAD_ROOTS") {
		t.Errorf("the trash: %q", msg)
	}
	s.allowedUploadRoots = []string{filepath.Join(root, ".staging")}
	if res, _ := s.handleIngest(ctx, call(map[string]any{"project": "proj", "source_path": filepath.Join(root, ".staging", "n.md"), "note_path": "proj/x.md"})); res.IsError {
		t.Errorf("declared as an upload root: %s", expectError(t, res))
	}
}

// A bridge dir or an upload root the operator put inside the vault is a
// staging place: what is in it imports with any token, but for the state
// dir.
func TestSourcePath_StagingInsideTheVault(t *testing.T) {
	s, ctx := newScopedServer(t, "A", []string{auth.ScopeRead, auth.ScopeWrite})
	root := s.vault.Root
	for rel, body := range map[string]string{
		".bridge/n.md":         "# staged",
		"inbox/m.md":           "# dropped",
		"inbox/state/token.md": "# state",
	} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.SetBridgeDir(filepath.Join(root, ".bridge"))
	s.allowedUploadRoots = []string{filepath.Join(root, "inbox")}
	s.vault.SetStateDir(filepath.Join(root, "inbox", "state"))
	for src, note := range map[string]string{
		filepath.Join(root, ".bridge", "n.md"): "A/n.md",
		filepath.Join(root, "inbox", "m.md"):   "A/m.md",
	} {
		res, _ := s.handleIngest(ctx, call(map[string]any{"project": "A", "source_path": src, "note_path": note}))
		if res.IsError {
			t.Errorf("%s: %s", src, resultText(t, res))
		}
	}
	res, _ := s.handleIngest(ctx, call(map[string]any{"project": "A", "source_path": filepath.Join(root, "inbox", "state", "token.md"), "note_path": "A/t.md"}))
	if !res.IsError {
		t.Errorf("the state dir inside a staging root: want an error, got %s", resultText(t, res))
	}
}

// An attachment over the note size limit (1 MiB) and under its own 10 MiB
// uploads: the HTTP endpoint applied the note limit to it (BUG-104).
func TestHTTPUpload_LargerThanANote(t *testing.T) {
	s, token := serverWithToken(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
	png, _ := base64.StdEncoding.DecodeString(onePxPNG)
	big := append(png, bytes.Repeat([]byte{0}, 3<<20)...)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "big.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(big); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp/upload?project=pics", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.handleHTTPUpload(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("a 3 MiB attachment = %d %s", rec.Code, rec.Body.String())
	}
}

// The same file as base64 data, by every tool that takes one: the note limit
// is not an attachment's, its own is, and past it nothing is stored
// (BUG-181).
func TestUploadData_LargerThanANote(t *testing.T) {
	t.Cleanup(func() { attach.SetMaxBytes(0) })
	attach.SetMaxBytes(3 << 20)
	png, _ := base64.StdEncoding.DecodeString(onePxPNG)
	file := func(size int) string {
		return base64.StdEncoding.EncodeToString(append(png[:len(png):len(png)], make([]byte, size-len(png))...))
	}
	fits, over := file(3<<20), file(3<<20+1)
	type tool = func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error)
	for name, pick := range map[string]func(s *Server) tool{
		"memory_upload_attachment": func(s *Server) tool { return s.handleUploadAttachment },
		"memory_upload_resource":   func(s *Server) tool { return s.handleUploadResource },
		"memory_ingest":            func(s *Server) tool { return s.handleIngest },
		"memory_create_media_note": func(s *Server) tool { return s.handleCreateMediaNote },
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx := newScopedServer(t, "", []string{auth.ScopeRead, auth.ScopeWrite})
			s.vault.SetMediaNotes(true)
			s.SetWriteLimits(100, 1<<20)
			send := func(data string) *mcplib.CallToolResult {
				return mustRes(pick(s)(ctx, call(map[string]any{"project": "pics", "filename": "big.png", "data": data})))
			}
			if msg := expectError(t, send(over)); !strings.Contains(msg, attach.TooLarge()) {
				t.Errorf("past the attachments' limit: %q", msg)
			}
			if left, _ := s.vault.ListAttachments("pics", nil, attach.ExtSet()); len(left) != 0 {
				t.Errorf("a refused file was stored: %v", left)
			}
			resultText(t, send(fits))
			if stored, _ := s.vault.ListAttachments("pics", nil, attach.ExtSet()); len(stored) != 1 || stored[0].Size != 3<<20 {
				t.Errorf("stored %v", stored)
			}
		})
	}
}
