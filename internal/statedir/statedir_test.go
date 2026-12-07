package statedir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestResolve_Precedence(t *testing.T) {
	vault := t.TempDir()
	dir, def, err := Resolve(vault, "", "")
	if err != nil || !def || dir != filepath.Join(vault, DefaultSubdir) {
		t.Fatalf("default: dir=%q def=%v err=%v", dir, def, err)
	}
	dir, def, _ = Resolve(vault, "", "/tmp/from-env")
	if def || dir != "/tmp/from-env" {
		t.Errorf("env: dir=%q def=%v", dir, def)
	}
	dir, def, _ = Resolve(vault, "/tmp/from-flag", "/tmp/from-env")
	if def || dir != "/tmp/from-flag" {
		t.Errorf("flag wins: dir=%q def=%v", dir, def)
	}
}

// The vault root as the state dir would make the credentials vault files
// (BUG-098); a folder inside the vault is the vault's to hide.
func TestResolve_RefusesTheVaultRoot(t *testing.T) {
	vault := t.TempDir()
	if _, _, err := Resolve(vault, vault+"/", ""); err == nil {
		t.Error("the vault root was accepted as the state dir")
	}
	if dir, _, err := Resolve(vault, filepath.Join(vault, "state"), ""); err != nil || dir != filepath.Join(vault, "state") {
		t.Errorf("a folder inside the vault: dir=%q err=%v", dir, err)
	}
}

func seedLegacy(t *testing.T, legacy string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(legacy, "templates", "minimal"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{
		"auth.json": 0o600, "tokens.json": 0o600, "config.toml": 0o644, "index.db": 0o644, "index.db-wal": 0o644,
		"templates/minimal/_template.toml": 0o644, "git-backup.tgz": 0o644,
	} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(name), mode); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMigrate_MovesKnownFilesOnly(t *testing.T) {
	vault := t.TempDir()
	legacy := filepath.Join(vault, DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	seedLegacy(t, legacy)

	var logs []string
	moved, err := Migrate(legacy, target, func(f string, a ...any) { logs = append(logs, f) })
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 5 {
		t.Errorf("moved=%v", moved)
	}
	for _, name := range []string{"auth.json", "tokens.json", "config.toml", "index.db", "index.db-wal"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Errorf("%s not in target: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(legacy, name)); err == nil {
			t.Errorf("%s still in legacy", name)
		}
	}
	if st, _ := os.Stat(filepath.Join(target, "auth.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("auth.json perm=%v", st.Mode().Perm())
	}
	for _, keep := range []string{"templates/minimal/_template.toml", "git-backup.tgz"} {
		if _, err := os.Stat(filepath.Join(legacy, keep)); err != nil {
			t.Errorf("%s should stay in legacy: %v", keep, err)
		}
	}
	marker, err := os.ReadFile(filepath.Join(legacy, MarkerFile))
	if err != nil || !strings.Contains(string(marker), target) {
		t.Errorf("marker: %v %q", err, marker)
	}
	// Idempotent.
	again, err := Migrate(legacy, target, func(string, ...any) {})
	if err != nil || len(again) != 0 {
		t.Errorf("second run moved=%v err=%v", again, err)
	}
	if len(logs) != 0 {
		t.Errorf("unexpected logs: %v", logs)
	}
}

func TestMigrate_ConflictLeftUntouched(t *testing.T) {
	vault := t.TempDir()
	legacy := filepath.Join(vault, DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	seedLegacy(t, legacy)
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "auth.json"), []byte("target-copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	var warned bool
	moved, err := Migrate(legacy, target, func(f string, a ...any) { warned = true })
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range moved {
		if m == "auth.json" {
			t.Errorf("conflicting file was moved")
		}
	}
	if b, _ := os.ReadFile(filepath.Join(target, "auth.json")); string(b) != "target-copy" {
		t.Errorf("target auth.json overwritten: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(legacy, "auth.json")); string(b) != "auth.json" {
		t.Errorf("legacy auth.json changed: %q", b)
	}
	if !warned {
		t.Errorf("conflict should be logged")
	}
}

func TestMigrate_SameDirNoop(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	seedLegacy(t, legacy)
	moved, err := Migrate(legacy, legacy+string(filepath.Separator)+".", func(string, ...any) {})
	if err != nil || len(moved) != 0 {
		t.Errorf("same dir: moved=%v err=%v", moved, err)
	}
}

func TestMoveFile_CrossDeviceFallsBackToCopy(t *testing.T) {
	orig := rename
	rename = func(string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} }
	t.Cleanup(func() { rename = orig })

	dir := t.TempDir()
	src := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(src, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "state", "auth.json")
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := moveFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "secret" {
		t.Errorf("copied content: %q", b)
	}
	if st, _ := os.Stat(dst); st.Mode().Perm() != 0o600 {
		t.Errorf("copied perm=%v", st.Mode().Perm())
	}
	if _, err := os.Stat(src); err == nil {
		t.Errorf("source not removed after copy")
	}
}

// What the automations already did moves with the rest of the state: left
// in the vault, the moved server ran every rule's past slots again
// (IMP-159).
func TestMigrate_MovesTheAutomationsState(t *testing.T) {
	vault := t.TempDir()
	legacy := filepath.Join(vault, DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "automations.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(legacy, target, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "automations.json")); err != nil {
		t.Errorf("automations.json stayed behind: %v", err)
	}
}

// write puts content at dir/rel, making its folders.
func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The state of the features that came after the first list moves too
// (IMP-253): it stayed behind, and the server started them empty in the
// new state dir: the secrets, the plugins' accepted manifests, the jobs,
// the marks, the IN folders, the calendar links, the chat bots, the fonts.
func TestMigrate_MovesTheLaterFeaturesState(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	rels := []string{"secrets.json", "plugins.json", "calendar-feeds.json", "chatbots.json",
		"jobs.db", "jobs.db-wal", "jobs.db-shm", "marks.db", "in.db", "in.db-wal",
		"fonts/a.ttf", "fonts/family/b.otf"}
	for _, rel := range rels {
		write(t, legacy, rel, rel)
	}
	if _, err := Migrate(legacy, target, func(f string, a ...any) { t.Errorf("logged: "+f, a...) }); err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel))); err != nil || string(b) != rel {
			t.Errorf("%s in the state dir: %q %v", rel, b, err)
		}
		if _, err := os.Stat(filepath.Join(legacy, filepath.FromSlash(rel))); err == nil {
			t.Errorf("%s still in the vault", rel)
		}
	}
}

// A database moves with its -wal and -shm, or not at all (IMP-253): a WAL
// next to another database would corrupt it. One of the three already in
// the state dir leaves all three in the vault, and says so.
func TestMigrate_ADatabaseMovesWithItsSidecarsOrNotAtAll(t *testing.T) {
	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	write(t, legacy, "in.db", "old")
	write(t, legacy, "in.db-wal", "old wal")
	write(t, target, "in.db-shm", "new shm")
	var logged []string
	moved, err := Migrate(legacy, target, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 0 {
		t.Errorf("moved %v", moved)
	}
	for _, rel := range []string{"in.db", "in.db-wal"} {
		if _, err := os.Stat(filepath.Join(legacy, rel)); err != nil {
			t.Errorf("%s left the vault: %v", rel, err)
		}
		if _, err := os.Stat(filepath.Join(target, rel)); err == nil {
			t.Errorf("%s reached the state dir", rel)
		}
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "in.db") {
		t.Errorf("logged %q", logged)
	}
}

// A folder moves whole, across filesystems too, with its files' modes;
// one already in the state dir stays, and says so (IMP-253).
func TestMigrate_AFolderAcrossDevices(t *testing.T) {
	orig := rename
	rename = func(string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} }
	t.Cleanup(func() { rename = orig })

	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	write(t, legacy, "fonts/a.ttf", "a")
	write(t, legacy, "fonts/family/b.otf", "b")
	if err := os.Chmod(filepath.Join(legacy, "fonts", "a.ttf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(legacy, target, func(f string, a ...any) { t.Errorf("logged: "+f, a...) }); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"fonts/a.ttf": "a", "fonts/family/b.otf": "b"} {
		if b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel))); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", rel, b, err)
		}
	}
	if st, err := os.Stat(filepath.Join(target, "fonts", "a.ttf")); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("mode of a.ttf: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "fonts")); err == nil {
		t.Errorf("the folder is still in the vault")
	}

	// One in the state dir already: the vault's stays.
	write(t, legacy, "fonts/c.ttf", "c")
	var logged []string
	if _, err := Migrate(legacy, target, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "fonts", "c.ttf")); err != nil || len(logged) != 1 {
		t.Errorf("a folder in both places: %v, logged %q", err, logged)
	}
}

// A database's group moves all or none when a move fails halfway (IMP-253,
// from the review): jobs.db reached the state dir and its -wal, whose copy
// failed, stayed in the vault; the next start opened the database without
// its WAL, and lost what the WAL held.
func TestMigrate_AGroupThatFailsHalfwayStaysInTheVault(t *testing.T) {
	orig := rename
	rename = func(string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} }
	t.Cleanup(func() { rename = orig })
	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	write(t, legacy, "jobs.db", "db")
	// A -wal whose copy fails: a folder cannot be read as a file.
	if err := os.MkdirAll(filepath.Join(legacy, "jobs.db-wal"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(legacy, target, func(string, ...any) {}); err == nil {
		t.Fatal("the move did not fail")
	}
	if b, err := os.ReadFile(filepath.Join(legacy, "jobs.db")); err != nil || string(b) != "db" {
		t.Errorf("jobs.db in the vault: %q %v", b, err)
	}
	for _, name := range []string{"jobs.db", "jobs.db-wal", "jobs.db.moving"} {
		if exists(filepath.Join(target, name)) {
			t.Errorf("%s in the state dir after a failed move", name)
		}
	}
}

// A move of a group cut off by the end of the process, during a copy across
// filesystems, is undone at the next start, then made again (IMP-253): the
// vault's files are the whole ones.
func TestMigrate_AGroupCutOffIsMadeAgain(t *testing.T) {
	for name, c := range map[string]struct{ legacy, target map[string]string }{
		"a copy that did not end": {
			legacy: map[string]string{"in.db": "db", "in.db-wal": "wal"},
			target: map[string]string{"in.db": "d", "in.db.moving": ""},
		},
		"the database moved, its -wal not yet": {
			legacy: map[string]string{"in.db-wal": "wal"},
			target: map[string]string{"in.db": "db", "in.db.moving": ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			legacy := filepath.Join(t.TempDir(), DefaultSubdir)
			target := filepath.Join(t.TempDir(), "state")
			for rel, s := range c.legacy {
				write(t, legacy, rel, s)
			}
			for rel, s := range c.target {
				write(t, target, rel, s)
			}
			if _, err := Migrate(legacy, target, func(f string, a ...any) {}); err != nil {
				t.Fatal(err)
			}
			for rel, want := range map[string]string{"in.db": "db", "in.db-wal": "wal"} {
				if b, err := os.ReadFile(filepath.Join(target, rel)); err != nil || string(b) != want {
					t.Errorf("%s in the state dir: %q %v", rel, b, err)
				}
				if exists(filepath.Join(legacy, rel)) {
					t.Errorf("%s still in the vault", rel)
				}
			}
			if exists(filepath.Join(target, "in.db.moving")) {
				t.Error("the marker stayed")
			}
		})
	}
}

// A link in a folder of the state moves as a link, across filesystems too;
// a folder that cannot move (a pipe in it) stays in the vault, and the log
// says so, where it stopped every start (IMP-253, from the review).
func TestMigrate_AFoldersLinksAndWhatCannotMove(t *testing.T) {
	orig := rename
	rename = func(string, string) error { return &os.LinkError{Op: "rename", Err: syscall.EXDEV} }
	t.Cleanup(func() { rename = orig })

	legacy := filepath.Join(t.TempDir(), DefaultSubdir)
	target := filepath.Join(t.TempDir(), "state")
	write(t, legacy, "fonts/a.ttf", "a")
	if err := os.Symlink("a.ttf", filepath.Join(legacy, "fonts", "b.ttf")); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(legacy, target, func(f string, a ...any) { t.Errorf("logged: "+f, a...) }); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(filepath.Join(target, "fonts", "b.ttf")); err != nil || to != "a.ttf" {
		t.Errorf("the link: %q %v", to, err)
	}

	legacy = filepath.Join(t.TempDir(), DefaultSubdir)
	target = filepath.Join(t.TempDir(), "state")
	write(t, legacy, "fonts/a.ttf", "a")
	if err := syscall.Mkfifo(filepath.Join(legacy, "fonts", "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logged []string
	if _, err := Migrate(legacy, target, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }); err != nil {
		t.Fatalf("a folder that cannot move stopped the start: %v", err)
	}
	if !exists(filepath.Join(legacy, "fonts", "a.ttf")) || exists(filepath.Join(target, "fonts")) || len(logged) != 1 {
		t.Errorf("the folder that cannot move: logged %q", logged)
	}
}
