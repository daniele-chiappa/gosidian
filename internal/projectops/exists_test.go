package projectops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gosidian/gosidian/internal/vault"
)

// Exists answers for the vault's top-level project folders only: not for a
// hidden folder, node_modules, a file at the root, a folder deeper down, or
// a name that is not there.
func TestExists(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"alpha/notes", "empty", ".hidden", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"alpha/notes/n.md", "root.md", "file"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("# x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v := vault.New(root)
	for name, want := range map[string]bool{
		"alpha": true, "empty": true,
		".hidden": false, "node_modules": false, "root.md": false, "file": false,
		"notes": false, "alpha/notes": false, "missing": false, "": false, "Alpha": false,
	} {
		if got := Exists(v, name); got != want {
			t.Errorf("Exists(%q) = %v, want %v", name, got, want)
		}
	}
	// A vault whose root is gone has no projects.
	if Exists(vault.New(filepath.Join(root, "nope")), "alpha") {
		t.Error("Exists on a missing root = true")
	}
}
