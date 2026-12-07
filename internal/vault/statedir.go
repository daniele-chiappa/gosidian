package vault

import (
	"errors"
	"path/filepath"
	"strings"
)

// SetStateDir tells the vault where the server's state dir is: credentials,
// config, project flags, audit log, index (ADR-023). The default,
// <vault>/.gosidian, is hidden by its name already. One set inside the vault
// under a visible name (<vault>/state) would be a folder like any other:
// a project, listed, indexed, zipped and pushed by git with the tokens in
// it (BUG-098). The vault treats it as hidden instead: Rel refuses it, every
// walk skips it, and no project operation creates, moves or removes it or a
// folder holding it. A state dir outside the vault changes nothing. Call it
// before the first scan; dir is an absolute path.
func (v *Vault) SetStateDir(dir string) {
	v.stateRel = ""
	if dir == "" {
		return
	}
	if rel, ok := relInside(v.Root, dir); ok {
		v.stateRel = rel
	}
}

// RelInside returns the vault-relative path of the folder dir, an absolute
// path, when it lies inside the vault below its root, with symbolic links
// resolved; false for the vault itself and for a folder outside it.
func (v *Vault) RelInside(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	return relInside(v.Root, dir)
}

// StateDirInside returns the vault-relative path of the state dir when it
// sits inside the vault, "" otherwise.
func (v *Vault) StateDirInside() string { return v.stateRel }

// InStateDir reports whether the vault-relative path rel is the state dir
// or lies under it.
func (v *Vault) InStateDir(rel string) bool { return v.hides(rel) }

// HoldsStateDir reports whether the vault folder rel (cleaned, as Rel
// returns it) holds the state dir: moving or removing it would take the
// credentials along.
func (v *Vault) HoldsStateDir(rel string) bool {
	return v.stateRel != "" && strings.HasPrefix(v.stateRel, rel+"/")
}

// CheckProject returns name as a new top-level project folder name,
// trimmed, or why it cannot be one: the check of a create and of the target
// of a rename. Beyond a portable folder name, it refuses the folder of the
// state dir and a folder holding it.
func (v *Vault) CheckProject(name string) (string, error) {
	return v.checkProject(name, false)
}

// CheckExistingProject is CheckProject for a project that is there, or was
// (a delete, the source of a rename, a restore): a name that is no longer
// portable (a trailing dot, a Windows device name) passes.
func (v *Vault) CheckExistingProject(name string) (string, error) {
	return v.checkProject(name, true)
}

func (v *Vault) checkProject(name string, existing bool) (string, error) {
	clean, err := sanitizeProjectName(name, existing)
	if err != nil {
		return "", err
	}
	if v.hides(clean) || v.HoldsStateDir(clean) {
		return "", errors.New("invalid project name: the folder holds the server's state directory")
	}
	return clean, nil
}

// hides reports whether the cleaned vault-relative path rel is the state
// dir or lies under it.
func (v *Vault) hides(rel string) bool {
	s := v.stateRel
	return s != "" && (rel == s || strings.HasPrefix(rel, s+"/"))
}

// skipTop is skipDir for a folder of the vault root, by its name: no IN
// folder sits at the root, so the name alone decides, without the path
// skipDir builds and takes apart again (IMP-250).
func (v *Vault) skipTop(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules" || v.hides(name)
}

// skipDir reports whether a walk rooted at root leaves out the folder at
// path: a hidden one, node_modules, the state dir, or a project's IN folder
// (ADR-037).
func (v *Vault) skipDir(root, path string) bool { return v.skipDirIn(root, path, false) }

// skipDirIn is skipDir, keeping the IN folders when inOK: a walk of an IN
// folder itself (its zip) goes into its folders.
func (v *Vault) skipDirIn(root, path string, inOK bool) bool {
	if path == root {
		return false
	}
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") || name == "node_modules" {
		return true
	}
	if v.stateRel == "" && (inOK || v.hasIN == nil) {
		return false
	}
	rel, err := filepath.Rel(v.Root, path)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	return v.hides(rel) || (!inOK && v.InArea(rel))
}

// relInside returns the slash path of dir relative to root when dir lies
// strictly inside it. Both are compared after resolving symlinks, where
// they resolve, so a vault reached through a link still matches.
func relInside(root, dir string) (string, bool) {
	resolve := func(p string) string {
		a, err := filepath.Abs(p)
		if err != nil {
			return filepath.Clean(p)
		}
		if r, err := filepath.EvalSymlinks(a); err == nil {
			return r
		}
		return a
	}
	rel, err := filepath.Rel(resolve(root), resolve(dir))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
