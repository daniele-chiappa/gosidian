// Package statedir resolves and migrates gosidian's machine-owned state
// directory (ADR-023): credentials, configuration, project flags, audit log
// and the SQLite index. By default it is <vault>/.gosidian, unchanged since
// v1; an explicit --state-dir / GOSIDIAN_STATE_DIR moves those files out of
// the vault root — out of reach of any path that resolves inside the vault
// and out of the vault's git repository by construction — with a one-time
// migration at boot. templates/ and trash/ are vault content and stay under
// <vault>/.gosidian.
package statedir

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	// EnvVar is the environment variable read by every gosidian command.
	EnvVar = "GOSIDIAN_STATE_DIR"
	// DefaultSubdir is the legacy location, relative to the vault root.
	DefaultSubdir = ".gosidian"
	// MarkerFile is written into the legacy directory after a migration so a
	// human (or an older binary) sees where the files went.
	MarkerFile = "STATE-MOVED-TO"
)

// Files lists the entries that migrate out of <vault>/.gosidian when a
// custom state dir is configured. Each moves on its own: a sidecar of the
// index (WAL, SHM) moves even when its database is in both places and
// stays; the index is rebuilt from the vault. The files of later features
// (jobs.db, secrets.json, plugins.json, marks.db, in.db and others) are
// not listed, and stay behind.
var Files = []string{
	"auth.json",
	"initial-admin-password", // webauth.InitialPasswordFile, while the first owner has not changed it
	"tokens.json",
	"spa_tokens.json",
	"oauth_clients.json",
	"gitsync.json",
	"config.toml",
	"projects.json",
	"automations.json", // what the automations already did (IMP-127); it stayed behind (IMP-159)
	"audit.jsonl",
	"index.db",
	"index.db-wal",
	"index.db-shm",
}

// Resolve picks the state directory: flag value, then env value, then the
// default <vault>/.gosidian. isDefault reports whether the default applies
// (in which case no migration ever runs). The vault root itself is refused:
// the credentials would be vault files, zipped and pushed with the notes
// (BUG-098). A folder inside the vault is accepted, and the vault hides it.
func Resolve(vault, flagValue, envValue string) (dir string, isDefault bool, err error) {
	v := strings.TrimSpace(flagValue)
	if v == "" {
		v = strings.TrimSpace(envValue)
	}
	if v == "" {
		return filepath.Join(vault, DefaultSubdir), true, nil
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", false, fmt.Errorf("state dir %q: %w", v, err)
	}
	if root, err := filepath.Abs(vault); err == nil && root == abs {
		return "", false, fmt.Errorf("state dir %q is the vault root: set a folder outside the vault, or leave it unset for <vault>/%s", v, DefaultSubdir)
	}
	return abs, false, nil
}

// Migrate moves every known state file present in legacy and absent in
// target. Files present in both are left untouched and reported through logf
// (the operator resolves the conflict by hand); unknown files and
// directories in legacy (templates/, trash/, ad-hoc backups) are never
// touched. It is idempotent: a second call finds nothing to move. When at
// least one file moved, a marker file is written into legacy.
func Migrate(legacy, target string, logf func(format string, args ...any)) (moved []string, err error) {
	if filepath.Clean(legacy) == filepath.Clean(target) {
		return nil, nil
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return nil, err
	}
	for _, name := range Files {
		src := filepath.Join(legacy, name)
		dst := filepath.Join(target, name)
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			logf("state dir: %s exists in both %s and %s — left untouched, resolve by hand", name, legacy, target)
			continue
		}
		if err := moveFile(src, dst); err != nil {
			return moved, fmt.Errorf("move %s: %w", name, err)
		}
		moved = append(moved, name)
	}
	if len(moved) > 0 {
		note := fmt.Sprintf("gosidian moved its state files to %s on %s\nmoved: %s\n"+
			"This directory now holds vault content only (templates/, trash/).\n",
			target, time.Now().UTC().Format(time.RFC3339), strings.Join(moved, ", "))
		if err := os.WriteFile(filepath.Join(legacy, MarkerFile), []byte(note), 0o644); err != nil {
			logf("state dir: cannot write marker %s: %v", MarkerFile, err)
		}
	}
	return moved, nil
}

// rename is a seam for tests (forcing the cross-device copy path).
var rename = os.Rename

// moveFile renames src to dst, falling back to copy+fsync+remove when the
// two paths sit on different filesystems (a bind mount next to a volume is
// the common Docker case). The copy keeps the source's permission bits, so
// 0600 credential files stay 0600.
func moveFile(src, dst string) error {
	err := rename(src, dst)
	if err == nil {
		return nil
	}
	var le *os.LinkError
	if !errors.As(err, &le) || !errors.Is(le.Err, syscall.EXDEV) {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close() // already failing; the partial file is removed below
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close() // idem
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}
