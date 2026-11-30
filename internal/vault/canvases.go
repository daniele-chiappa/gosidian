package vault

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Obsidian canvases (IMP-144): a .canvas file is the JSON of cards laid out
// on a plane (JSON Canvas 1.0). Like a base it is no note: gosidian reads
// it, shows it read-only (package canvas) and never writes it, so Save,
// Delete and Move keep refusing it (ADR-021). It stays out of the index: a
// note does not know a canvas holds it.

// MaxCanvasBytes caps the .canvas file read.
const MaxCanvasBytes = 4 << 20

// ErrNotCanvas is returned by LoadCanvas for a path that is not a .canvas
// file, or one over MaxCanvasBytes.
var ErrNotCanvas = fmt.Errorf("not an Obsidian canvas")

// IsCanvasFile reports whether name (a path or basename) is an Obsidian
// canvas.
func IsCanvasFile(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".canvas")
}

// LoadCanvas reads the .canvas file at rel: Content holds its JSON as
// written.
func (v *Vault) LoadCanvas(rel string) (*Note, error) {
	return v.loadReadOnly(rel, IsCanvasFile, MaxCanvasBytes, ErrNotCanvas)
}

// ListCanvases returns the paths of the .canvas files of the vault, or of
// the project when one is given, as ListBases does.
func (v *Vault) ListCanvases(project string) ([]string, error) {
	return v.listFiles(project, IsCanvasFile)
}

// isBaseOrCanvas reports whether name is a base or a canvas.
func isBaseOrCanvas(name string) bool { return IsBaseFile(name) || IsCanvasFile(name) }

// ListBasesAndCanvases is ListBases and ListCanvases in one walk of the
// tree, for the file tree, which walked it once for each (IMP-160, S2-15).
// The walk is of the whole vault and kept (filesCache): the tree is asked
// for again at every write in the vault (IMP-225), and the walk was a
// quarter to two fifths of it (IMP-249 point 2).
func (v *Vault) ListBasesAndCanvases(project string) ([]string, error) {
	prefix := ""
	if project != "" {
		r, err := v.Rel(project)
		if err != nil {
			return nil, err
		}
		prefix = r + "/"
	}
	all, gen, ok := v.files.get()
	if !ok {
		var err error
		if all, err = v.listFiles("", isBaseOrCanvas); err != nil {
			return nil, err
		}
		v.files.put(gen, all)
	}
	var out []string
	for _, p := range all {
		if strings.HasPrefix(p, prefix) {
			out = append(out, p)
		}
	}
	return out, nil
}

// ForgetBasesAndCanvases drops the kept list of bases and canvases: the
// server moved a folder (a project renamed, a folder to the trash or back),
// and the next tree walks the vault again.
func (v *Vault) ForgetBasesAndCanvases() { v.files.forget() }

// basesCanvasesMaxAge is how long the list of bases and canvases is kept
// with no sign it changed. Gosidian never writes them (ADR-021): they come
// from writes on disk, which the watcher sees and drops the list for. The
// age is for what it does not see, a vault on a network share or a watcher
// that could not start: such a file shows up this late at most.
const basesCanvasesMaxAge = 30 * time.Second

// filesCache keeps the bases and canvases of the whole vault, for
// basesCanvasesMaxAge. gen counts the drops: a walk that a drop overtook
// is not kept, as it may have missed the change.
type filesCache struct {
	mu    sync.Mutex
	gen   uint64
	at    time.Time
	paths []string
	kept  bool
	now   func() time.Time // time.Now; tests set it
}

func (c *filesCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// get gives the kept list when it is young enough, and the generation a
// walk made now belongs to.
func (c *filesCache) get() ([]string, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept && c.clock().Sub(c.at) < basesCanvasesMaxAge {
		return c.paths, c.gen, true
	}
	return nil, c.gen, false
}

// put keeps paths, the walk of generation gen, unless a drop came since.
func (c *filesCache) put(gen uint64, paths []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	c.paths, c.at, c.kept = paths, c.clock(), true
}

func (c *filesCache) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.paths, c.kept = nil, false
}

// forgetUnder drops the list when it holds rel or a file under it, a
// folder gone, and says whether it did.
func (c *filesCache) forgetUnder(rel string) bool {
	c.mu.Lock()
	held := c.kept && slices.ContainsFunc(c.paths, func(p string) bool {
		return p == rel || strings.HasPrefix(p, rel+"/")
	})
	c.mu.Unlock()
	if held {
		c.forget()
	}
	return held
}
