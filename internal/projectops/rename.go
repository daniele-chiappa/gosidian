// Package projectops holds the operations on a whole project that span the
// vault, the access store and the MCP tokens, so every entry point (REST,
// MCP, account archiving) does them the same way.
package projectops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/vault"
)

// ErrInvalid wraps an operation refused by its checks, before any change: a
// bad name, a missing project, a taken target, tokens scoped to the name.
var ErrInvalid = errors.New("refused")

// ErrIncomplete wraps a failure that came after the project folder moved
// (renamed, deleted): the operation stands, and the error says what did not
// follow (the index, the access entry or the MCP token scopes).
var ErrIncomplete = errors.New("the project folder changed, but not everything followed")

// projectMu serialises the operations that decide who a project name
// belongs to: Create, Rename, Delete and RestoreProject. Two of them on the
// same name would both pass their checks: a create landing between a
// rename's access move and its folder move gave the creator's grant to the
// source project on rollback (IMP-124).
var projectMu sync.Mutex

// renamed, when set, is told of each project renamed, once its folder
// moved (SetRenameHook).
var renamed func(from, to string, since time.Time)

// SetRenameHook sets who is told of each project renamed, after its folder
// moved: the state of the IN folders (IMP-172), kept by project. since is
// when from had taken its name (Flags.Since), the zero time when not
// recorded. Call it at start, before any rename.
func SetRenameHook(f func(from, to string, since time.Time)) { renamed = f }

func tellRenamed(from, to string, sinceNS int64) {
	if renamed == nil {
		return
	}
	var since time.Time
	if sinceNS != 0 {
		since = time.Unix(0, sinceNS)
	}
	renamed(from, to, since)
}

// deleted, when set, is told of each project deleted, once its folder
// went (SetDeleteHook).
var deleted func(name string)

// SetDeleteHook sets who is told of each project deleted, once its folder
// went: the state of the IN folders and the sources bound to them
// (IMP-172, BUG-119), which a later project of the name must not find.
// Call it at start, before any delete.
func SetDeleteHook(f func(name string)) { deleted = f }

func tellDeleted(name string) {
	if deleted != nil {
		deleted(name)
	}
}

// Rename renames project from to to everywhere it is known: its flags and
// member and team grants (projects.Store), its folder and index entries
// (vault.RenameProject), and the scope of the MCP tokens naming it, which
// follow the project instead of losing it or reaching a later project that
// takes the old name (IMP-123). The MCP rename used to move the folder only,
// and a private project lost its visibility and grants (BUG-078).
//
// Every check comes before any change: valid names, an existing source, a
// free target, and no MCP token already scoped to the target name, which
// the renamed project would otherwise fall to. The access entry moves before
// the folder, and moves back if the folder does not move. ps and tokens may
// be nil. Returns how many tokens changed. The references to the project's
// files in other notes stay as written: RenameRewriting rewrites them.
func Rename(v *vault.Vault, idx *index.Index, ps *projects.Store, tokens *auth.Store, from, to string) (int, error) {
	n, _, err := RenameRewriting(v, idx, ps, tokens, from, to, nil)
	return n, err
}

// RenameRewriting renames the project as Rename does, and rewrites the
// references to its files in the notes referrers names by their paths
// before the rename, as vault.ProjectReferrers finds them: the notes its
// caller may write, the project's own included (BUG-153). It returns the
// notes rewritten too, by their paths after the rename.
func RenameRewriting(v *vault.Vault, idx *index.Index, ps *projects.Store, tokens *auth.Store, from, to string, referrers []string) (int, []string, error) {
	projectMu.Lock()
	defer projectMu.Unlock()
	from, err := v.CheckExistingProject(from)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: source name: %v", ErrInvalid, err)
	}
	to, err = v.CheckProject(to)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: target name: %v", ErrInvalid, err)
	}
	if from == to {
		return 0, nil, nil
	}
	if idx == nil {
		return 0, nil, errors.New("index not configured")
	}
	if !folderExists(v, from) {
		return 0, nil, fmt.Errorf("%w: project %q does not exist", ErrInvalid, from)
	}
	if folderExists(v, to) {
		return 0, nil, fmt.Errorf("%w: target %q already exists", ErrInvalid, to)
	}
	if err := refuseScopedName(tokens, to); err != nil {
		return 0, nil, err
	}
	var since int64
	if ps != nil {
		since = ps.Get(from).Since
		if err := ps.Rename(from, to); err != nil {
			return 0, nil, err
		}
	}
	rewritten, err := v.RenameProjectRewriting(idx, from, to, referrers)
	if err != nil {
		if folderExists(v, from) {
			if ps != nil {
				// Moving the entry back stamps from as just named; it was
				// not, so its Since goes back too.
				if ps.Rename(to, from) == nil {
					f := ps.Get(from)
					f.Since = since
					_ = ps.Set(from, f)
				}
			}
			return 0, nil, err
		}
		// The folder moved but the index or a note did not fully follow:
		// the rename stands, so the token scopes follow it too.
		tellRenamed(from, to, since)
		n, _ := renameScopes(tokens, from, to)
		return n, rewritten, fmt.Errorf("%w: index: %v", ErrIncomplete, err)
	}
	tellRenamed(from, to, since)
	n, err := renameScopes(tokens, from, to)
	if err != nil {
		return n, rewritten, fmt.Errorf("%w: MCP token scopes: %v", ErrIncomplete, err)
	}
	return n, rewritten, nil
}

func renameScopes(tokens *auth.Store, from, to string) (int, error) {
	if tokens == nil {
		return 0, nil
	}
	return tokens.RenameProject(from, to)
}

// scopedTokens counts the unexpired MCP tokens whose scope names project.
func scopedTokens(tokens *auth.Store, project string) int {
	if tokens == nil {
		return 0
	}
	n := 0
	for _, t := range tokens.List() {
		if !t.Expired() && slices.Contains(t.ProjectList(), project) {
			n++
		}
	}
	return n
}

// folderExists reports whether the project folder name (already checked by
// Vault.CheckProject) is on disk, whatever else fails.
func folderExists(v *vault.Vault, name string) bool {
	st, err := os.Stat(filepath.Join(v.Root, name))
	return err == nil && st.IsDir()
}

// Exists reports whether the vault has a top-level project name: one read
// of the vault root, without counting any project's notes.
func Exists(v *vault.Vault, name string) bool {
	names, err := v.ProjectNames()
	return err == nil && slices.Contains(names, name)
}
