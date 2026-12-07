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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
// stays; the index is rebuilt from the vault. The other databases are in
// Databases, the folders in Dirs.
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
	// The state of later features: left behind, the server started them
	// empty in the new state dir (IMP-253).
	"secrets.json",        // the secrets of the plugins and pipelines
	"plugins.json",        // the plugins' accepted manifests
	"calendar-feeds.json", // the calendars' links
	"chatbots.json",       // the chat bots' state
}

// Databases are the SQLite databases besides the index. Each moves with its
// -wal and -shm, or not at all: a WAL next to another database would
// corrupt it, and these, unlike the index, are not rebuilt (IMP-253).
var Databases = []string{"jobs.db", "marks.db", "in.db"}

// Dirs are the folders of the state: each moves whole (IMP-253).
var Dirs = []string{"fonts"}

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
	for _, db := range Databases {
		if exists(filepath.Join(target, db+movingSuffix)) {
			logf("state dir: the move of %s did not end — undone, and made again", db)
			if err := undoGroup(legacy, target, db); err != nil {
				return moved, fmt.Errorf("undo the move of %s: %w", db, err)
			}
		}
		group := dbGroup(db)
		var here []string
		for _, name := range group {
			if exists(filepath.Join(legacy, name)) {
				here = append(here, name)
			}
		}
		if len(here) == 0 {
			continue
		}
		if slices.ContainsFunc(group, func(name string) bool { return exists(filepath.Join(target, name)) }) {
			logf("state dir: %s or its -wal or -shm exists in %s — %s left in %s, resolve by hand", db, target, strings.Join(here, ", "), legacy)
			continue
		}
		if err := moveGroup(legacy, target, db, here); err != nil {
			return moved, err
		}
		moved = append(moved, here...)
	}
	for _, name := range Dirs {
		src := filepath.Join(legacy, name)
		dst := filepath.Join(target, name)
		if !exists(src) {
			continue
		}
		if exists(dst) {
			logf("state dir: %s exists in both %s and %s — left untouched, resolve by hand", name, legacy, target)
			continue
		}
		if err := moveDir(src, dst); err != nil {
			// Left whole in the vault, as a conflict is: a failure here
			// stopped every start (IMP-253).
			logf("state dir: %s could not move from %s to %s — left there, resolve by hand: %v", name, legacy, target, err)
			continue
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

// movingSuffix names the marker of a group's move under way: <db>.moving,
// in the state dir.
const movingSuffix = ".moving"

// dbGroup is a database and its sidecars.
func dbGroup(db string) []string { return []string{db, db + "-wal", db + "-shm"} }

// moveGroup moves the files of db's group present in legacy, here, into
// target, all of them or none (IMP-253): a database opened without its WAL
// loses what the WAL held. A marker in target says the move is under way;
// a failure undoes it at once, and a process that ended during a copy
// across filesystems leaves the marker, so that the next start undoes it.
func moveGroup(legacy, target, db string, here []string) error {
	marker := filepath.Join(target, db+movingSuffix)
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return fmt.Errorf("mark the move of %s: %w", db, err)
	}
	for _, name := range here {
		if err := moveFile(filepath.Join(legacy, name), filepath.Join(target, name)); err != nil {
			if uerr := undoGroup(legacy, target, db); uerr != nil {
				return fmt.Errorf("move %s: %w; undo the move of %s: %v", name, err, db, uerr)
			}
			return fmt.Errorf("move %s: %w (the move of %s undone)", name, err, db)
		}
	}
	return os.Remove(marker)
}

// undoGroup puts db's group back in legacy and drops the marker of its move.
// A file in both places is a copy that did not end, or whose source was not
// removed yet: the one in legacy is whole, and the copy goes. A file in
// target alone had moved, and goes back.
func undoGroup(legacy, target, db string) error {
	for _, name := range dbGroup(db) {
		src, dst := filepath.Join(target, name), filepath.Join(legacy, name)
		switch {
		case !exists(src):
		case exists(dst):
			if err := os.Remove(src); err != nil {
				return err
			}
		default:
			if err := moveFile(src, dst); err != nil {
				return err
			}
		}
	}
	return os.Remove(filepath.Join(target, db+movingSuffix))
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
	if !crossDevice(err) {
		return err
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// moveDir moves the folder src to dst as moveFile moves a file: across
// filesystems, the whole tree is copied, then src removed (IMP-253).
func moveDir(src, dst string) error {
	err := rename(src, dst)
	if err == nil {
		return nil
	}
	if !crossDevice(err) {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		_ = os.RemoveAll(dst) // the partial copy: dst did not exist before
		return err
	}
	return os.RemoveAll(src)
}

// copyTree copies the folder src to dst, which does not exist yet, with
// the permission bits of its folders and files; a link is made again as a
// link. Anything else is refused.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.Mkdir(to, info.Mode().Perm())
		case d.Type().IsRegular():
			return copyFile(p, to)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		default:
			return fmt.Errorf("%s is neither a file, a folder nor a link", p)
		}
	})
}

func crossDevice(err error) bool {
	var le *os.LinkError
	return errors.As(err, &le) && errors.Is(le.Err, syscall.EXDEV)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// copyFile copies src to dst, which must not exist, with src's permission
// bits, synced to disk. A failed copy leaves no dst.
func copyFile(src, dst string) error {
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
	return nil
}
