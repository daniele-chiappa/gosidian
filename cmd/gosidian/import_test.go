package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The source and the destination of import-vault are separate folders, and
// a link in the source is not copied (BUG-115, S5-13).
func TestImportVault_SeparateDirsAndLinks(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "obsidian")
	if err := os.MkdirAll(filepath.Join(src, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "notes", "a.md"), []byte("# a"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "notes", "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{src, filepath.Join(src, "inside", "new"), root, filepath.Join(root, "alias")} {
		if err := separateDirs(src, dst); err == nil {
			t.Errorf("separateDirs(%s, %s) accepted", src, dst)
		}
	}
	dst := filepath.Join(root, "vault")
	if err := separateDirs(src, dst); err != nil {
		t.Fatalf("separate folders refused: %v", err)
	}
	if copied, skipped, left := importDir(src, dst, false); copied != 1 || skipped != 0 || left != 1 {
		t.Errorf("copied %d, skipped %d, left out %d; want 1, 0 and 1", copied, skipped, left)
	}
	if _, err := os.Lstat(filepath.Join(dst, "notes", "link.md")); err == nil {
		t.Error("the link was copied")
	}
}

// A folder the destination cannot take leaves out what it holds, and only
// that: the import stopped there, and said it was done.
func TestImportVault_GoesOnPastAFolder(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(src, "a", "one.md"), "one")
	writeFile(t, filepath.Join(src, "b", "two.md"), "two")
	writeFile(t, filepath.Join(dst, "a"), "a file where the folder goes")
	if copied, skipped, left := importDir(src, dst, false); copied != 1 || skipped != 0 || left != 1 {
		t.Errorf("copied %d, skipped %d, left out %d; want 1, 0 and 1", copied, skipped, left)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "b", "two.md")); err != nil || string(b) != "two" {
		t.Errorf("b/two.md = %q, %v", b, err)
	}
}

// Only files are copied: reading a pipe waited for its writer for ever.
func TestImportVault_SkipsAPipe(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	done := make(chan [3]int, 1)
	go func() {
		copied, skipped, left := importDir(src, dst, false)
		done <- [3]int{copied, skipped, left}
	}()
	select {
	case got := <-done:
		if got != [3]int{0, 0, 1} {
			t.Errorf("copied, skipped and left out = %v, want 0, 0 and 1", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the import waits on the pipe")
	}
}

// The exit code says whether the import is whole: 1 when a file was not
// copied, 0 when what stayed out does so by design, the hidden folders of
// the source and what the destination already has.
func TestImportVault_ExitCode(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(src, "a.md"), "a")
	writeFile(t, filepath.Join(src, "p", "b.md"), "b")
	writeFile(t, filepath.Join(src, ".obsidian", "app.json"), "{}")
	writeFile(t, filepath.Join(src, ".hidden.md"), "hidden")
	writeFile(t, filepath.Join(dst, "a.md"), "already there")
	run := func(want int, say string) {
		t.Helper()
		out, code := runGosidian(t, nil, "", "import-vault", "--from", src, "--to", dst)
		if code != want || !strings.Contains(out, say) {
			t.Errorf("exit code %d, want %d and %q in:\n%s", code, want, say, out)
		}
	}
	run(0, "Imported 1 files (skipped 1 already there, 0 not copied).")
	run(0, "Imported 0 files (skipped 2 already there, 0 not copied).")
	if err := os.Symlink(filepath.Join(src, "a.md"), filepath.Join(src, "p", "link.md")); err != nil {
		t.Fatal(err)
	}
	run(1, "skip p/link.md: a symbolic link")
	run(1, "Imported 0 files (skipped 2 already there, 1 not copied).")
}

// A copy that fails half way leaves nothing: what it left was there for the
// next import, which skipped it.
func TestCopyAttachment_LeavesNoHalfFile(t *testing.T) {
	const unreadable = "/proc/self/mem" // opens, and its first read fails
	if _, err := os.Stat(unreadable); err != nil {
		t.Skip(err)
	}
	dst := filepath.Join(t.TempDir(), "note.md")
	if err := copyAttachment(unreadable, dst); err == nil {
		t.Fatal("the copy did not fail")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("the half copy is there: %v", err)
	}
}
