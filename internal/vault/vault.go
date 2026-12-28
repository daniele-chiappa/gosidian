package vault

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/parser"
)

type Vault struct {
	Root       string
	cache      *loadCache
	htmlNotes  bool
	mediaNotes bool
	tableNotes bool
	locks      sync.Map // canonical rel path → *sync.Mutex, see LockPath
	// stateRel is the state dir's vault-relative path when it sits inside
	// the vault, hidden like a dot folder (SetStateDir, BUG-098).
	stateRel string
	// hasIN says which projects have an IN folder (SetINProjects).
	hasIN func(project string) bool
	// durability is when writes reach the disk, and batch what the batches
	// wrote without syncing (durability.go).
	durability Durability
	batch      batchWrites
	// files keeps the bases and canvases for the file tree (canvases.go).
	files filesCache
	// root keeps the listing of the vault root (rootlist.go).
	root rootListing
}

// New returns a Vault rooted at the given directory. A 128-entry LRU load
// cache is enabled by default; call SetCacheSize to override (0 disables).
func New(root string) *Vault {
	return &Vault{
		Root:  root,
		cache: newLoadCache(128),
	}
}

// SetCacheSize resizes (or disables, with 0) the load cache. Existing entries
// are dropped on resize.
func (v *Vault) SetCacheSize(n int) {
	if n <= 0 {
		v.cache = nil
		return
	}
	v.cache = newLoadCache(n)
}

// SetHTMLNotes toggles whether single-file .html files are treated as
// first-class notes (enumerated, indexed, served, rendered in a sandboxed
// iframe). Default false. Wired from [vault] html_notes / GOSIDIAN_VAULT_HTML_NOTES.
// See ADR-011 for the security model.
func (v *Vault) SetHTMLNotes(on bool) { v.htmlNotes = on }

// HTMLNotesEnabled reports whether .html notes are active.
func (v *Vault) HTMLNotesEnabled() bool { return v.htmlNotes }

// SetMediaNotes toggles whether markdown notes whose frontmatter declares
// `type: image` + a `media:` pointer are resolved as image media notes (the
// pointer is checked and exposed as a structured MediaRef on read). Default
// false. Wired from [vault] media_notes / GOSIDIAN_VAULT_MEDIA_NOTES.
// See ADR-013. Note: media notes are plain .md files, so this flag does NOT
// change noteExtensions — only the media overlay surfaced by MediaRefForNote.
func (v *Vault) SetMediaNotes(on bool) { v.mediaNotes = on }

// MediaNotesEnabled reports whether image media notes are resolved.
func (v *Vault) MediaNotesEnabled() bool { return v.mediaNotes }

// SetTableNotes toggles whether markdown notes whose frontmatter declares
// `type: table` + a `media:` pointer to a .csv attachment are resolved as
// table notes (rendered as a table in the SPA). Default false. Wired from
// [vault] table_notes / GOSIDIAN_VAULT_TABLE_NOTES. See ADR-016. Like media
// notes, table notes are plain .md files — noteExtensions is untouched.
func (v *Vault) SetTableNotes(on bool) { v.tableNotes = on }

// TableNotesEnabled reports whether CSV table notes are resolved.
func (v *Vault) TableNotesEnabled() bool { return v.tableNotes }

// noteExtensions are the file extensions gosidian recognises as notes. Markdown
// is always a note; .html is gated by the htmlNotes feature flag (IsNoteFile).
var noteExtensions = []string{".md", ".html"}

// NoteExtensions returns the recognised note-file extensions, flag-independent
// (lowercase, with leading dot). For callers outside the vault (trash cleanup,
// preview link resolution) that must not hardcode ".md" — over-matching a
// disabled extension is harmless there, missing one is a stale-index bug.
func NoteExtensions() []string { return append([]string(nil), noteExtensions...) }

// IsNoteFile reports whether name (a path or basename) is a note file: always
// true for .md, true for .html only when the html-notes feature is enabled.
func (v *Vault) IsNoteFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md":
		return true
	case ".html":
		return v.htmlNotes
	}
	return false
}

// stripNoteExt removes a trailing note extension (.md/.html, case-insensitive)
// from p, leaving any other suffix untouched. Used for basename-based
// wikilink rewriting where the link text carries no extension.
func stripNoteExt(p string) string {
	low := strings.ToLower(p)
	for _, e := range noteExtensions {
		if strings.HasSuffix(low, e) {
			return p[:len(p)-len(e)]
		}
	}
	return p
}

// ErrNotNote is returned by Save, Delete and RenameNoteRewriting when the path is not a
// note file (ADR-021): the vault layer mutates only notes; attachment bytes go
// through SaveAttachment/DeleteAttachment.
var ErrNotNote = errors.New("not a note file")

// ErrNotAttachment is returned by SaveAttachment/DeleteAttachment when the
// path is outside an attachments/ directory or its extension is not allowed.
var ErrNotAttachment = errors.New("not an attachment path")

// Rel returns a cleaned vault-relative path. Rejects any path that contains
// a ".." segment (attempted escape) and any hidden segment — one starting
// with "." — so the machine-owned .gosidian/ credential store, the .git/
// metadata and dotfiles are never addressable through the vault layer, by
// any consumer (HTTP notes API, /vault-files/, MCP tools and resources,
// attachments). Invariant (ADR-020, BUG-029): the vault layer addresses only
// what the scanner indexes; List/ScanInto/ListAttachments/watcher skip the
// same hidden entries. The error is deliberately the same generic one as for
// "..": callers turn it into 400/404 without revealing what exists.
func (v *Vault) Rel(p string) (string, error) {
	raw := filepath.ToSlash(p)
	for seg := range strings.SplitSeq(raw, "/") {
		if seg == ".." || isHidden(seg) {
			return "", errors.New("invalid path")
		}
	}
	clean := filepath.Clean("/" + raw)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return "", errors.New("empty path")
	}
	if v.hides(clean) {
		return "", errors.New("invalid path")
	}
	return clean, nil
}

// isHidden reports whether a single path segment is a hidden entry: it starts
// with "." and is not the "." no-op segment. ".." is handled separately.
func isHidden(seg string) bool {
	return len(seg) > 1 && seg[0] == '.' && seg != ".."
}

func (v *Vault) Abs(rel string) (string, error) {
	r, err := v.Rel(rel)
	if err != nil {
		return "", err
	}
	return filepath.Join(v.Root, filepath.FromSlash(r)), nil
}

// Load reads a note. Only note files are readable through the vault layer
// (ADR-021, IMP-080): attachment bytes are served by /vault-files/ and
// described by the attachment tools, never returned as Note.Content.
func (v *Vault) Load(rel string) (*Note, error) {
	r, err := v.Rel(rel)
	if err != nil {
		return nil, err
	}
	if err := v.checkNote(r); err != nil {
		return nil, err
	}
	// Stat first so we can validate any cache entry against the current
	// filesystem state. A cache hit saves the full file read.
	full := filepath.Join(v.Root, r)
	st, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if v.cache != nil {
		if n := v.cache.Get(r, st.ModTime(), st.Size()); n != nil {
			return n, nil
		}
	}
	note, err := loadNote(v.Root, r)
	if err != nil {
		return nil, err
	}
	if v.cache != nil {
		v.cache.Put(r, note)
	}
	return note, nil
}

// Delete removes a note. Like Save it refuses non-note paths (ADR-021);
// attachments are removed with DeleteAttachment.
func (v *Vault) Delete(rel string) error {
	r, err := v.Rel(rel)
	if err != nil {
		return err
	}
	if err := v.checkNote(r); err != nil {
		return err
	}
	if v.cache != nil {
		v.cache.Invalidate(r)
	}
	if err := os.Remove(filepath.Join(v.Root, filepath.FromSlash(r))); err != nil {
		return err
	}
	PruneEmptyParents(v.Root, r)
	return nil
}

// Save writes a note. Only note files (IsNoteFile) can be written through the
// vault layer (ADR-021); attachment bytes go through SaveAttachment.
func (v *Vault) Save(rel string, content []byte) error {
	return v.save(rel, content, false)
}

// SaveBatched is Save for a write of a batch that ends with SyncBatch (a
// pipeline step): with durability batch it is not synced on its own.
func (v *Vault) SaveBatched(rel string, content []byte) error {
	return v.save(rel, content, true)
}

func (v *Vault) save(rel string, content []byte, batched bool) error {
	r, err := v.Rel(rel)
	if err != nil {
		return err
	}
	if err := v.checkNote(r); err != nil {
		return err
	}
	abs := filepath.Join(v.Root, filepath.FromSlash(r))
	if content, err = keepVersions(r, abs, content); err != nil {
		return err
	}
	return v.write(r, abs, content, batched)
}

// write puts the note r on disk at abs.
func (v *Vault) write(r, abs string, content []byte, batched bool) error {
	synced := v.syncs(batched)
	if err := writeInDir(abs, content, synced); err != nil {
		return err
	}
	v.wrote(abs, synced)
	if v.cache != nil {
		v.cache.Invalidate(r)
	}
	return nil
}

// SaveAttachment writes attachment bytes. The path must sit inside an
// attachments/ directory and carry an extension present in allowedExt (the
// caller passes attach.ExtSet(); vault must not import attach). Together with
// Save's note-only rule this is the only way non-note bytes enter the vault
// (ADR-021).
func (v *Vault) SaveAttachment(rel string, content []byte, allowedExt map[string]bool) error {
	return v.saveAttachment(rel, content, allowedExt, false)
}

// SaveAttachmentBatched is SaveAttachment for a write of a batch, as
// SaveBatched.
func (v *Vault) SaveAttachmentBatched(rel string, content []byte, allowedExt map[string]bool) error {
	return v.saveAttachment(rel, content, allowedExt, true)
}

func (v *Vault) saveAttachment(rel string, content []byte, allowedExt map[string]bool, batched bool) error {
	r, err := v.Rel(rel)
	if err != nil {
		return err
	}
	if err := v.checkAttachmentPath(r, allowedExt); err != nil {
		return err
	}
	abs := filepath.Join(v.Root, filepath.FromSlash(r))
	// An attachment is named by its content, so the file is often there
	// already with these bytes: an import run again, an image two notes
	// share. Writing it again cost a temporary file, an fsync and a rename
	// for nothing, a quarter of an import's time in the lab (IMP-185). Only
	// its mtime is renewed: memory_gc_attachments reads it as the age.
	if sameContent(abs, content) {
		now := time.Now()
		return os.Chtimes(abs, now, now)
	}
	synced := v.syncs(batched)
	if err := writeInDir(abs, content, synced); err != nil {
		return err
	}
	v.wrote(abs, synced)
	return nil
}

// sameContent reports whether the regular file at abs holds content.
func sameContent(abs string, content []byte) bool {
	st, err := os.Lstat(abs)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(content)) {
		return false
	}
	old, err := os.ReadFile(abs)
	return err == nil && bytes.Equal(old, content)
}

// DeleteAttachment removes an attachment file under the same confinement as
// SaveAttachment.
func (v *Vault) DeleteAttachment(rel string, allowedExt map[string]bool) error {
	r, err := v.Rel(rel)
	if err != nil {
		return err
	}
	if err := v.checkAttachmentPath(r, allowedExt); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(v.Root, filepath.FromSlash(r))); err != nil {
		return err
	}
	PruneEmptyParents(v.Root, r)
	return nil
}

// renameInDir moves a file, making the target folder first, again once if
// another request pruned it in between.
func renameInDir(from, to string) error {
	for attempt := 0; ; attempt++ {
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		err := os.Rename(from, to)
		if err == nil || attempt > 0 || !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if _, statErr := os.Stat(from); statErr != nil {
			return err // the source is what is missing
		}
	}
}

// writeInDir writes a file, making its folder first. A folder another
// request pruned in between (PruneEmptyParents) is made again, once.
//
// When durable, the file's folder is synced after the rename, and the
// folder above each folder it made: the file was whole without it, but a
// power cut before the filesystem committed could bring back the one before
// it, or lose a new one with its folders (IMP-258). A sync that fails comes
// after the file is in place, so the write has happened: it goes to the
// log, and the write succeeds, so that its callers index and audit it.
func writeInDir(abs string, content []byte, durable bool) error {
	dirs := []string{filepath.Dir(abs)}
	for attempt := 0; ; attempt++ {
		made, err := mkdirs(filepath.Dir(abs))
		if err != nil {
			return err
		}
		for _, d := range made {
			dirs = append(dirs, filepath.Dir(d))
		}
		err = writeWhole(abs, content, durable)
		if err == nil {
			break
		}
		if attempt > 0 || !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if durable {
		for _, d := range dirs {
			if err := syncDir(d); err != nil {
				log.Printf("vault: %q is written, but its folder is not synced: %v", abs, err)
			}
		}
	}
	return nil
}

// mkdirs makes dir and the folders above it that are missing, as
// os.MkdirAll, and returns the ones it made.
func mkdirs(dir string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	return missing, os.MkdirAll(dir, 0o755)
}

// writeWhole replaces the file at abs with content, whole or not at all
// (BUG-106): os.WriteFile truncates first, so a full disk or a crash left an
// empty note, which the watcher indexed and git committed, and a reader
// could get half of one. The bytes go to a temporary file in the same
// folder, synced when durable (Durability), then renamed over the target.
// Its name is hidden and ends in .tmp, which the scan, the watcher and the
// managed .gitignore leave out; writeInDir syncs the folder.
// The target keeps its permissions; a hard link to it is broken, and the
// file takes the server's owner, as any rename does. A symlink is written
// through as before: the rename would replace the link with a file. A crash
// can leave the temporary file behind: Scan removes it (removeStaleWrites).
func writeWhole(abs string, content []byte, durable bool) error {
	perm := os.FileMode(0o644)
	if st, err := os.Lstat(abs); err == nil {
		if st.Mode()&fs.ModeSymlink != 0 {
			return os.WriteFile(abs, content, perm)
		}
		perm = st.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(abs), writeTempPattern)
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(content)
	if err == nil && durable {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm) // CreateTemp makes it 0600
	}
	if err == nil {
		err = os.Rename(tmp, abs)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// writeTempPattern names writeWhole's temporary files.
const writeTempPattern = ".gosidian-write-*.tmp"

// removeStaleWrites removes the temporary files of saves a crash or a kill
// cut short: hidden, they would stay for ever and keep their folder from
// being pruned (PruneEmptyParents). Only those older than an hour go, so a
// save on its way keeps its own.
func (v *Vault) removeStaleWrites() {
	cutoff := time.Now().Add(-time.Hour)
	_ = filepath.WalkDir(v.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if v.skipDir(v.Root, path) {
				return fs.SkipDir
			}
			return nil
		}
		if ok, _ := filepath.Match(writeTempPattern, d.Name()); !ok {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
		}
		return nil
	})
}

// PruneEmptyParents removes the folders above rel that its removal left
// empty, up to its project folder, which stays even when empty (IMP-129):
// a deleted, trashed or moved note left them on disk, where nothing showed
// them and nothing removed them. A folder that still holds anything stops
// it, and so does a project's IN folder (ADR-037), which stays when empty
// as the project folder does. rel is vault-relative and already cleaned.
func PruneEmptyParents(root, rel string) {
	rel = filepath.ToSlash(rel)
	project, _, nested := strings.Cut(rel, "/")
	if !nested || project == "" || strings.HasPrefix(project, ".") {
		return
	}
	stop := filepath.Join(root, project)
	in := filepath.Join(stop, INFolder)
	dir := filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))
	for dir != stop && dir != in && strings.HasPrefix(dir, stop+string(filepath.Separator)) {
		if os.Remove(dir) != nil { // not empty, or gone already
			return
		}
		dir = filepath.Dir(dir)
	}
}

// checkNote refuses the cleaned path r as a note when it is no note file,
// or lies in an IN folder, where nothing is a note (ADR-037).
func (v *Vault) checkNote(r string) error {
	if !v.IsNoteFile(r) {
		return fmt.Errorf("%w: %q", ErrNotNote, r)
	}
	if v.InArea(r) {
		return fmt.Errorf("%w: %q is in an IN folder, which holds files, not notes", ErrNotNote, r)
	}
	return nil
}

func (v *Vault) checkAttachmentPath(r string, allowedExt map[string]bool) error {
	if v.InArea(r) {
		return fmt.Errorf("%w: %q is in an IN folder, which holds files, not attachments", ErrNotAttachment, r)
	}
	if !strings.Contains("/"+r, "/attachments/") {
		return fmt.Errorf("%w: %q is not inside an attachments/ directory", ErrNotAttachment, r)
	}
	if ext := strings.ToLower(filepath.Ext(r)); !allowedExt[ext] {
		return fmt.Errorf("%w: extension %q is not allowed", ErrNotAttachment, ext)
	}
	return nil
}

// skipVanished is what a walk of the vault returns for err at path: a file
// or a folder removed while the walk runs (by an agent, git, the trash) is
// skipped, where it ended the walk with an error; the root missing still
// is one (IMP-163).
func skipVanished(root, path string, err error) error {
	if errors.Is(err, fs.ErrNotExist) && path != root {
		return nil
	}
	return err
}

// List returns all note paths, in the walk's order (each folder's names
// sorted).
func (v *Vault) List() ([]string, error) { return v.list(nil) }

// list is List; with shut, it goes on past the folders that cannot be read
// (walkOpen).
func (v *Vault) list(shut func(rel string, err error)) ([]string, error) {
	var out []string
	err := v.walkOpen(v.Root, v.isNote, shut, func(rel string, _ fs.DirEntry) error {
		out = append(out, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// walkFiles calls fn with each file under root that keep accepts, by its
// vault-relative slash path: the filters of every listing of the vault.
// The folders skipDir leaves out are not entered, hidden files are no
// files (keeping the listings to what Rel can address, ADR-020), and an
// entry that vanishes meanwhile is skipped.
func (v *Vault) walkFiles(root string, keep func(d fs.DirEntry) bool, fn func(rel string, d fs.DirEntry) error) error {
	return v.walkOpen(root, keep, nil, fn)
}

// walkOpen is walkFiles for a caller that a folder closed to the server
// must not stop: with shut, a folder below root whose permissions do not
// let the server list it is told to shut, by its vault-relative slash path,
// and the walk goes on. Without, it ends the walk with an error, as any
// other error does: what a listing cannot see must not look removed to a
// mirror, or unused to the collection of the attachments.
func (v *Vault) walkOpen(root string, keep func(d fs.DirEntry) bool, shut func(rel string, err error), fn func(rel string, d fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if shut != nil && path != root && errors.Is(err, fs.ErrPermission) {
				if rel, rerr := filepath.Rel(v.Root, path); rerr == nil {
					shut(filepath.ToSlash(rel), err)
					return nil
				}
			}
			return skipVanished(root, path, err)
		}
		if d.IsDir() {
			if v.skipDir(root, path) {
				return fs.SkipDir
			}
			return nil
		}
		if isHidden(d.Name()) || !keep(d) {
			return nil
		}
		rel, err := filepath.Rel(v.Root, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), d)
	})
}

// isNote is IsNoteFile for walkFiles.
func (v *Vault) isNote(d fs.DirEntry) bool { return v.IsNoteFile(d.Name()) }

// ProjectNotes lists the notes of a top-level project folder with their size
// and modification time, without reading them. It applies the filters of
// List (hidden folders and files are skipped, only note extensions count).
// A missing project yields fs.ErrNotExist.
func (v *Vault) ProjectNotes(project string) ([]NoteStat, error) {
	r, err := v.Rel(project)
	if err != nil {
		return nil, err
	}
	if strings.Contains(r, "/") { // Rel gives no empty path
		return nil, fmt.Errorf("not a project: %q", project)
	}
	root := filepath.Join(v.Root, r)
	if st, err := os.Stat(root); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, fs.ErrNotExist
	}
	var out []NoteStat
	err = v.walkFiles(root, v.isNote, func(rel string, d fs.DirEntry) error {
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // vanished meanwhile
		}
		if err != nil {
			return err
		}
		out = append(out, NoteStat{Path: rel, Size: info.Size(), ModTime: info.ModTime()})
		return nil
	})
	return out, err
}

// ScanStats counts what a scan did.
type ScanStats struct {
	Notes     int // notes on disk
	Reindexed int // upserted: new, changed, or with a cleared hash
	Dropped   int // indexed but gone from disk
	// Shut are the folders and the notes the server's user may not read, in
	// the order of the walk, folders first. What the index held of them stays.
	Shut []Shut
}

// Shut is a folder or a note that the scan could not read for its
// permissions.
type Shut struct {
	Path  string // vault-relative
	Notes int    // how many of its notes the index keeps
	Err   error
}

// ScanInto brings the index in line with the vault; see Scan.
func (v *Vault) ScanInto(idx *index.Index) error {
	_, err := v.Scan(idx)
	return err
}

// scanBatch is how many notes the scan reads at a time, and the most it
// writes in one transaction (index.UpsertMany).
var scanBatch = 256

// Scan brings the index in line with the vault: it upserts every note whose
// content differs from what was indexed (index.ContentHash; a note the index
// asks to redo has no hash), drops the indexed notes no longer on disk
// (deleted while the server was down, or a delete whose commit a crash
// lost), then resolves every link once all of them are in. ResolveAll runs
// even when nothing changed, so a change to link resolution alone reaches
// the stored links at the next start. First it removes what saves cut short
// left behind.
//
// The notes go scanBatch at a time: while a batch is written, in one
// transaction, the next one is read and extracted on every core
// (readBatch). The writes keep the order of the paths, so the rows are the
// ones upserting the notes one by one leaves.
//
// A folder or a note closed to the server's user (its permissions) does not
// end the scan, which ended the start of the server with it (BUG-185): it is
// in ScanStats.Shut, and the index keeps what it held of it, since nobody
// removed those notes. The next scan reads it, if it can.
func (v *Vault) Scan(idx *index.Index) (ScanStats, error) {
	var st ScanStats
	v.removeStaleWrites()
	paths, err := v.list(func(rel string, err error) {
		st.Shut = append(st.Shut, Shut{Path: rel, Err: err})
	})
	if err != nil {
		return st, err
	}
	stamps, err := idx.Stamps()
	if err != nil {
		return st, fmt.Errorf("read index stamps: %w", err)
	}
	// A first start, a migration or a new ContentVersion re-index most of
	// the vault (no stamp, or one without a hash): the full-text index then
	// merges once, at the end, rather than at every batch. Every scan sets
	// the mode, so one that a crash cut short does not leave it on.
	redo := 0
	for _, p := range paths {
		if stamps[p].Hash == "" {
			redo++
		}
	}
	bulk := redo*2 > len(paths)
	if err := idx.BulkLoad(bulk); err != nil {
		return st, fmt.Errorf("index merging: %w", err)
	}
	if bulk {
		defer idx.BulkLoad(false)
	}
	onDisk := make(map[string]bool, len(paths))
	next := v.readBatch(idx, paths[:min(scanBatch, len(paths))], stamps)
	for from := 0; from < len(paths); from += scanBatch {
		batch := <-next
		if to := from + scanBatch; to < len(paths) {
			next = v.readBatch(idx, paths[to:min(to+scanBatch, len(paths))], stamps)
		}
		var changed []index.Extracted
		for _, s := range batch {
			if errors.Is(s.err, fs.ErrPermission) {
				st.Shut = append(st.Shut, Shut{Path: s.path, Err: s.err})
				continue
			}
			if s.err != nil {
				return st, s.err
			}
			if s.gone {
				continue
			}
			onDisk[s.doc.Path] = true
			if !s.held {
				changed = append(changed, s.note)
				continue
			}
			if old := stamps[s.doc.Path]; old.ModTime != s.doc.ModTime || old.Size != s.doc.Size {
				if err := idx.Touch(s.doc.Path, s.doc.ModTime, s.doc.Size); err != nil {
					return st, fmt.Errorf("index %s: %w", s.doc.Path, err)
				}
			}
		}
		if len(changed) > 0 {
			if err := idx.UpsertMany(changed); err != nil {
				return st, fmt.Errorf("index %w", err)
			}
			st.Reindexed += len(changed)
		}
	}
	st.Notes = len(onDisk)
	for p := range stamps {
		if onDisk[p] || keptShut(st.Shut, p) {
			continue
		}
		if err := idx.Delete(p); err != nil {
			return st, fmt.Errorf("drop %s: %w", p, err)
		}
		st.Dropped++
	}
	if err := idx.ResolveAll(); err != nil {
		return st, fmt.Errorf("resolve links: %w", err)
	}
	// A scan that rewrote most of the index, a first start or a new
	// ContentVersion, leaves its full-text part in pieces: merged once here,
	// before the first search. A restart that re-indexed a few notes does
	// not pay for merging all of them.
	if st.Reindexed*2 > st.Notes {
		if err := idx.Compact(); err != nil {
			return st, fmt.Errorf("compact the index: %w", err)
		}
	}
	return st, nil
}

// keptShut says whether the indexed note p is one of shut, or in a folder of
// shut, and counts it there.
func keptShut(shut []Shut, p string) bool {
	for i := range shut {
		if p == shut[i].Path || strings.HasPrefix(p, shut[i].Path+"/") {
			shut[i].Notes++
			return true
		}
	}
	return false
}

// scanned is a note of the scan as readBatch hands it to the writer.
type scanned struct {
	path string // as listed, set with err
	doc  index.NoteDoc
	held bool            // the index holds this content: at most a Touch
	gone bool            // no note to index after all: dropped if indexed
	note index.Extracted // what to upsert, when not held
	err  error
}

// readBatch reads the notes at paths on every core and delivers them in
// their order. A note whose content the index holds (stamps) is only read;
// the others are extracted for the upsert too.
func (v *Vault) readBatch(idx *index.Index, paths []string, stamps map[string]index.Stamp) <-chan []scanned {
	out := make(chan []scanned, 1)
	go func() {
		batch := make([]scanned, len(paths))
		var next atomic.Int64
		var wg sync.WaitGroup
		for range min(runtime.GOMAXPROCS(0), len(paths)) {
			wg.Go(func() {
				for k := next.Add(1) - 1; k < int64(len(paths)); k = next.Add(1) - 1 {
					batch[k] = v.readNote(idx, paths[k], stamps)
				}
			})
		}
		wg.Wait()
		out <- batch
	}()
	return out
}

func (v *Vault) readNote(idx *index.Index, p string, stamps map[string]index.Stamp) scanned {
	n, err := loadNote(v.Root, p)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.EISDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		// Removed since List (a folder above it too), a named pipe or a
		// socket (errNoFile), or a link to nothing, to a folder or to
		// itself: one of them stopped the server at start.
		return scanned{gone: true}
	}
	if err != nil {
		return scanned{path: p, err: fmt.Errorf("load %s: %w", p, err)}
	}
	s := scanned{doc: toIndexNote(n)}
	if old, ok := stamps[s.doc.Path]; ok && old.Holds(s.doc) {
		s.held = true
		return s
	}
	s.note = idx.Extract(s.doc)
	return s
}

// Project describes a top-level directory inside the vault. Projects are
// derived from the filesystem — no metadata is stored separately.
//
// ModTime is the directory's last-modification timestamp, used as a
// proxy for "last activity" (fs birth time isn't preserved by rsync,
// git checkout, or container layer copy, so it would be misleading).
type Project struct {
	Name      string
	NoteCount int
	ModTime   time.Time
}

// ProjectNames is the names of Projects, sorted, without counting their
// notes: one read of the vault root, for a caller that needs no more (the
// MCP token check at every request walked every project twice, IMP-161,
// S3-10).
func (v *Vault) ProjectNames() ([]string, error) {
	entries, err := v.projectDirs()
	if err != nil {
		return nil, err
	}
	out := make([]string, len(entries))
	for k, e := range entries {
		out[k] = e.Name()
	}
	return out, nil
}

// projectDirs is the top-level directories that are projects, by name
// (os.ReadDir sorts).
func (v *Vault) projectDirs() ([]fs.DirEntry, error) {
	entries, err := v.readRoot()
	if err != nil {
		return nil, err
	}
	var out []fs.DirEntry
	for _, e := range entries {
		if e.IsDir() && !v.skipTop(e.Name()) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Projects returns all top-level directories under the vault root, sorted by
// name. Hidden directories and bookkeeping folders are skipped.
func (v *Vault) Projects() ([]Project, error) { return v.ProjectsWhere(nil) }

// ProjectsWhere is Projects for the names keep accepts, nil for all: the
// notes are counted, a walk of the project's folder, only in those.
func (v *Vault) ProjectsWhere(keep func(name string) bool) ([]Project, error) {
	entries, err := v.projectDirs()
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, e := range entries {
		name := e.Name()
		if keep != nil && !keep(name) {
			continue
		}
		count := v.countNotesIn(name)
		var modTime time.Time
		// A stat now, not the entry's Info: the entry may be the kept
		// listing's (rootlist.go), whose Info, on a filesystem that reports
		// no type, is the one read with it.
		if info, err := os.Stat(filepath.Join(v.Root, name)); err == nil {
			modTime = info.ModTime()
		}
		out = append(out, Project{Name: name, NoteCount: count, ModTime: modTime})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// countNotesIn counts the notes List gives under the project dir.
func (v *Vault) countNotesIn(dir string) int {
	n := 0
	_ = v.walkOpen(filepath.Join(v.Root, dir), v.isNote, func(string, error) {}, func(string, fs.DirEntry) error {
		n++
		return nil
	})
	return n
}

// DeleteProject removes a top-level project directory and everything inside
// it, recursively. It returns the list of vault-relative paths of the note
// files (IsNoteFile) that were removed, those of hidden and IN folders too,
// so the caller can purge them from the index.
func (v *Vault) DeleteProject(name string) ([]string, error) {
	clean, err := v.CheckExistingProject(name)
	if err != nil {
		return nil, err
	}
	abs := filepath.Join(v.Root, clean)
	st, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", clean)
	}

	var notes []string
	_ = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !v.IsNoteFile(d.Name()) {
			return nil
		}
		rel, relErr := filepath.Rel(v.Root, path)
		if relErr != nil {
			return nil
		}
		notes = append(notes, filepath.ToSlash(rel))
		return nil
	})

	err = os.RemoveAll(abs)
	v.ForgetBasesAndCanvases() // what is gone, even after an error
	if err != nil {
		return nil, err
	}
	return notes, nil
}

// CreateProject creates a directory at <vault>/<sanitized name> and returns the
// sanitized name. It returns an error if the sanitized name would be invalid or
// if the directory already exists.
func (v *Vault) CreateProject(name string) (string, error) {
	clean, err := v.CheckProject(name)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(v.Root, clean)
	if _, err := os.Stat(abs); err == nil {
		return "", fmt.Errorf("project %q already exists", clean)
	}
	if err := os.Mkdir(abs, 0o755); err != nil {
		return "", err
	}
	return clean, nil
}

func sanitizeProjectName(name string, existing bool) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return "", errors.New("project name is empty")
	}
	if len(clean) > 100 {
		return "", errors.New("project name too long")
	}
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".") {
		return "", errors.New("invalid project name")
	}
	for _, ch := range []string{"/", "\\", ":"} {
		if strings.Contains(clean, ch) {
			return "", fmt.Errorf("project name cannot contain %q", ch)
		}
	}
	// A NUL or another control character makes every os call fail (IMP-125),
	// after the rename already wrote it to the access store.
	for _, r := range clean {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("project name cannot contain control characters")
		}
	}
	// Windows drops a trailing dot ("ok." is the folder "ok") and reserves
	// device names: refused for a new name, so a vault stays portable. A
	// project that has one already is still deleted, renamed, restored and
	// written to: refused there too, it could only expire in the trash
	// (BUG-115, S5-10).
	if existing {
		return clean, nil
	}
	if strings.HasSuffix(clean, ".") {
		return "", errors.New("project name cannot end with a dot")
	}
	if windowsReserved(clean) {
		return "", fmt.Errorf("project name %q is reserved on Windows", clean)
	}
	if !filepath.IsLocal(clean) {
		return "", errors.New("invalid project name")
	}
	return clean, nil
}

// windowsReserved reports whether name is a Windows device name (CON, PRN,
// AUX, NUL, COM0-9, LPT0-9), in any case and with any extension: "nul.txt"
// is the device too.
func windowsReserved(name string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '0' && base[3] <= '9'
	}
	return false
}

// AttachmentInfo describes a single file inside an attachments/ directory.
type AttachmentInfo struct {
	Path    string // vault-relative, e.g. "project/attachments/abc.png"
	Size    int64
	ModTime time.Time
}

// Exists reports whether the vault-relative path points to an existing file,
// without loading or parsing it.
func (v *Vault) Exists(rel string) bool {
	abs, err := v.Abs(rel)
	if err != nil {
		return false
	}
	_, err = os.Stat(abs)
	return err == nil
}

// ListAttachments walks attachments/ directories and returns metadata for each
// file whose extension is in the provided allowed set. When project is
// non-empty only that project's attachments/ is scanned; otherwise all
// top-level projects plus the root attachments/ are included, but for the
// projects in skip. Results are capped at 1000 entries.
func (v *Vault) ListAttachments(project string, skip []string, allowedExt map[string]bool) ([]AttachmentInfo, error) {
	const maxResults = 1000
	var dirs []string
	if project != "" {
		r, err := v.Rel(project)
		if err != nil {
			return nil, err
		}
		dirs = []string{filepath.Join(v.Root, filepath.FromSlash(r), "attachments")}
	} else {
		// Root-level attachments
		dirs = append(dirs, filepath.Join(v.Root, "attachments"))
		// Per-project attachments
		entries, err := v.projectDirs()
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !slices.Contains(skip, e.Name()) {
				dirs = append(dirs, filepath.Join(v.Root, e.Name(), "attachments"))
			}
		}
	}

	var out []AttachmentInfo
	for _, dir := range dirs {
		if len(out) >= maxResults {
			break
		}
		// A missing dir is skipped: its error comes to the callback.
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if len(out) >= maxResults {
				return fs.SkipAll
			}
			if isHidden(d.Name()) { // e.g. macOS ._resource forks: unaddressable via Rel
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if !allowedExt[ext] {
				return nil
			}
			rel, relErr := filepath.Rel(v.Root, path)
			if relErr != nil {
				return nil
			}
			info, infoErr := d.Info()
			if infoErr != nil {
				return nil
			}
			out = append(out, AttachmentInfo{
				Path:    filepath.ToSlash(rel),
				Size:    info.Size(),
				ModTime: info.ModTime(),
			})
			return nil
		})
	}
	return out, nil
}

// wikiLinkRegex matches [[anything]], as the parser's pattern does;
// target/alias splitting is parser.SplitWikiLink's, which honors \| as a
// literal pipe (markdown-table escape).
var wikiLinkRegex = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

// RenameNoteRewriting renames a note from its current vault-relative path
// to a new one. Beyond the filesystem rename it also:
//   - reindexes the note under its new path
//   - rewrites wiki-links in the notes that referenced the old name, so
//     [[OldBase]] becomes [[NewBase]] (and [[OldBase|alias]] → [[NewBase|alias]])
//
// It rewrites the links of the notes rewrite allows only, every note when
// it is nil: a writer rewrites the notes it may write, whose locks it
// holds (BUG-148, BUG-150). The others keep the old link.
//
// Returns the list of notes whose content was rewritten (useful for the
// caller to report or test). Wiki-link rewriting is best-effort:
// basename-based matching covers the common case; fully-qualified targets
// like [[folder/OldBase]] are caught when they end with the old basename.
// A link by name is rewritten where it reaches the note, not where it is
// another's of the same name, and takes the new path in place of the new
// name where another note answers that (BUG-169). A note that changes
// project keeps the links of its own that the new project would answer with
// a note of its own: they take the path of the note they reached, when it is
// one known lets through (nil, any): written in the note, the path of another
// told the writer that it is there (BUG-179).
//
// The links are the ones that reach the note by the notes known lets through
// (nil, any), and so is what the new name would reach. Where another note
// could answer the new name first, whoever may not learn of every note finds
// the new path written whether one is there or not, or the choice would tell
// (BUG-183): in a link by name of another project, and in one with a folder,
// which is read as a path first.
func (v *Vault) RenameNoteRewriting(idx *index.Index, from, to string, rewrite, known func(path string) bool) ([]string, error) {
	fromRel, err := v.Rel(from)
	if err != nil {
		return nil, fmt.Errorf("invalid source: %w", err)
	}
	toRel, err := v.Rel(to)
	if err != nil {
		return nil, fmt.Errorf("invalid target: %w", err)
	}
	// Preserve the source's note extension when the target carries none, so
	// renaming `note.html` to `renamed` keeps it a `.html` note. An explicit
	// extension on the target (e.g. switching .md→.html) is honoured as-is.
	if filepath.Ext(toRel) == "" {
		toRel += filepath.Ext(fromRel)
	}
	// ADR-021: a rename never turns a note into a non-note (or vice versa),
	// nor takes one into an IN folder or out of it (ADR-037).
	if !v.IsNoteFile(fromRel) || !v.IsNoteFile(toRel) {
		return nil, fmt.Errorf("%w: %q -> %q", ErrNotNote, fromRel, toRel)
	}
	if err := v.checkNote(fromRel); err != nil {
		return nil, err
	}
	if err := v.checkNote(toRel); err != nil {
		return nil, err
	}
	if fromRel == toRel {
		return nil, nil
	}

	fromAbs := filepath.Join(v.Root, filepath.FromSlash(fromRel))
	toAbs := filepath.Join(v.Root, filepath.FromSlash(toRel))

	if _, err := os.Stat(fromAbs); err != nil {
		return nil, fmt.Errorf("source not found: %w", err)
	}
	if _, err := os.Stat(toAbs); err == nil {
		return nil, fmt.Errorf("target %q already exists", toRel)
	}

	// Find notes that currently link to the source, BEFORE the rename, so we
	// can rewrite their content. Uses the existing backlinks query.
	backs, err := idx.Backlinks(fromRel, &index.View{Knows: known})
	if err != nil {
		return nil, fmt.Errorf("lookup backlinks: %w", err)
	}

	if err := renameInDir(fromAbs, toAbs); err != nil {
		return nil, err
	}
	PruneEmptyParents(v.Root, fromRel)

	oldBase := stripNoteExt(filepath.Base(fromRel))
	newBase := stripNoteExt(filepath.Base(toRel))

	var rewritten []string
	for _, b := range backs {
		if b.Path == fromRel {
			continue // self-reference guard, shouldn't happen
		}
		if rewrite != nil && !rewrite(b.Path) {
			continue
		}
		note, err := v.Load(b.Path)
		if err != nil {
			continue
		}
		// The index still has the note under its old path.
		resolve := func(target string) string { return idx.ResolveVisible(b.Path, target, known) }
		newBody := rewriteWikiLinks(note.Content, oldBase, newBase, fromRel, toRel, ownFolder(b.Path), known != nil, resolve)
		if !bytes.Equal(newBody, note.Content) {
			if err := v.Save(b.Path, newBody); err != nil {
				return rewritten, fmt.Errorf("rewrite %s: %w", b.Path, err)
			}
			// Reindex the updated referrer.
			if updated, err := v.Load(b.Path); err == nil {
				_ = idx.Upsert(toIndexNote(updated))
			}
			rewritten = append(rewritten, b.Path)
		}
	}

	if ownFolder(fromRel) != ownFolder(toRel) {
		if err := v.keepLinks(idx, fromRel, toRel, known); err != nil {
			return rewritten, fmt.Errorf("rewrite %s: %w", toRel, err)
		}
	}

	// Reindex the moved note under its new path and purge the old entry.
	if err := idx.Delete(fromRel); err != nil {
		return rewritten, fmt.Errorf("index delete old: %w", err)
	}
	if moved, err := v.Load(toRel); err == nil {
		if err := idx.Upsert(toIndexNote(moved)); err != nil {
			return rewritten, fmt.Errorf("index upsert new: %w", err)
		}
	}
	return rewritten, nil
}

// ownFolder is the folder of the project of the note at rel, with its
// slash, "" at the root of the vault.
func ownFolder(rel string) string { return rel[:strings.IndexByte(rel, '/')+1] }

// keepLinks rewrites the note moved to toRel from another project, so its
// links by name go on reaching the notes they reached: a name the new
// project has too takes the path of the note it named (BUG-169), if known
// lets it through (nil, any).
func (v *Vault) keepLinks(idx *index.Index, fromRel, toRel string, known func(path string) bool) error {
	note, err := v.Load(toRel)
	if err != nil {
		return nil // as a referrer that cannot be read
	}
	body := replaceWikiLinks(note.Content, func(base string) string {
		was := idx.ResolveVisible(fromRel, base, known)
		if was == "" || was == fromRel || idx.ResolveVisible(toRel, base, known) == was {
			return ""
		}
		return stripNoteExt(was)
	})
	if bytes.Equal(body, note.Content) {
		return nil
	}
	return v.Save(toRel, body)
}

// rewriteWikiLinks returns a new body with every wiki-link pointing at
// oldBase (or at the old full path) rewritten to newBase. resolve is the
// index's resolution for the note of the body, whose project's folder is
// own, with the renamed note still under its old path: a link by name that
// reaches another note stays, and one whose new name another note would
// answer takes the new path. partial says that resolve does not know of every
// note: the new path is then taken wherever one it does not know of could
// answer. Targets outside the match set are left untouched.
func rewriteWikiLinks(body []byte, oldBase, newBase, oldRel, newRel, own string, partial bool, resolve func(target string) string) []byte {
	oldRelNoExt := stripNoteExt(oldRel)
	newRelNoExt := stripNoteExt(newRel)
	// byName is the link by name to the renamed note, or its path when the
	// name is not its own: the project's notes come before the others', and
	// a path before any name.
	byName := func(name string) string {
		if partial && (own != ownFolder(newRel) || strings.Contains(name, "/")) {
			return newRelNoExt
		}
		other := resolve(name)
		if other == "" || other == oldRel {
			return name
		}
		if strings.HasPrefix(newRel, own) && !strings.HasPrefix(other, own) && !strings.EqualFold(stripNoteExt(other), name) {
			return name
		}
		return newRelNoExt
	}
	return replaceWikiLinks(body, func(base string) string {
		switch {
		case strings.EqualFold(base, oldRel), strings.EqualFold(base, oldRelNoExt):
			return newRelNoExt
		case strings.EqualFold(base, oldBase):
			if resolve(base) == oldRel {
				return byName(newBase)
			}
		case strings.HasSuffix(strings.ToLower(oldRelNoExt), "/"+strings.ToLower(base)):
			// Folder-qualified target like [[sub/OldBase]] that names the
			// renamed note: renaming proj/a/Old also turned [[proj/b/Old]],
			// another note, into a link to nothing (BUG-115, S5-12). Moved
			// to another folder, it takes the new path.
			if resolve(base) != oldRel {
				return ""
			}
			if path.Dir(oldRel) == path.Dir(newRel) {
				return byName(base[:len(base)-len(oldBase)] + newBase)
			}
			return newRelNoExt
		}
		return ""
	})
}

// replaceWikiLinks returns body with the target of each wiki-link replaced
// by what replace gives for it (its part before the heading), "" to leave
// the link as it is. Alias text, a #heading or #^block fragment and a `\|`
// alias separator (the escape a markdown table cell needs) are preserved.
// Links inside code fences and inline code are left alone: the index does
// not count them as links either.
func replaceWikiLinks(body []byte, replace func(base string) string) []byte {
	code := codeSpans(body)
	var out bytes.Buffer
	last, c := 0, 0
	for _, m := range wikiLinkRegex.FindAllSubmatchIndex(body, -1) {
		for c < len(code) && code[c][1] <= m[0] {
			c++
		}
		if c < len(code) && code[c][0] <= m[0] {
			continue // inside code
		}
		inner := string(body[m[2]:m[3]])
		target, alias := parser.SplitWikiLink(inner)
		base, frag := target, ""
		if i := strings.IndexByte(target, '#'); i >= 0 {
			base, frag = target[:i], target[i:]
		}
		if base == "" {
			continue // a heading of the note itself
		}
		replacement := replace(base)
		if replacement == "" {
			continue
		}
		out.Write(body[last:m[0]])
		out.WriteString("[[" + replacement + frag)
		if alias != "" {
			sep := "|"
			if strings.Contains(inner, `\|`) {
				sep = `\|`
			}
			out.WriteString(sep + alias)
		}
		out.WriteString("]]")
		last = m[1]
	}
	if last == 0 {
		return body
	}
	out.Write(body[last:])
	return out.Bytes()
}

// codeSpans returns the byte ranges, in document order, of fenced code
// blocks and inline code spans. It follows the line-based rules of
// parser.StripCode, its fences included, which the index reads after the
// frontmatter, so a rename rewrites exactly the links the index sees.
func codeSpans(body []byte) [][2]int {
	var spans [][2]int
	var fences parser.Fences
	fenceStart := -1
	bodyStart := len(body) - len(parser.BodyAfterFrontmatter(body))
	for off := 0; off < len(body); {
		lineEnd := len(body)
		if i := bytes.IndexByte(body[off:], '\n'); i >= 0 {
			lineEnd = off + i
		}
		line := body[off:lineEnd]
		switch {
		case off >= bodyStart && fences.Code(string(line)):
			if fenceStart < 0 {
				fenceStart = off
			}
		case fenceStart >= 0:
			spans = append(spans, [2]int{fenceStart, off - 1})
			fenceStart = -1
			fallthrough
		default:
			open := -1
			for i, ch := range line {
				if ch != '`' {
					continue
				}
				if open < 0 {
					open = off + i
				} else {
					spans = append(spans, [2]int{open, off + i + 1})
					open = -1
				}
			}
			if open >= 0 { // an unclosed span runs to the end of the line
				spans = append(spans, [2]int{open, lineEnd})
			}
		}
		off = lineEnd + 1
	}
	if fenceStart >= 0 {
		spans = append(spans, [2]int{fenceStart, len(body)})
	}
	return spans
}

// MoveTarget is the vault-relative path a move gives the note from in
// toProject: its folder there is the one it had in its own project, or
// folder when that is not empty ("/" is the project's root). An empty
// toProject is the vault's root, where a note has no folder: one would be a
// project. It looks at the names only, not at the disk.
func (v *Vault) MoveTarget(from, toProject, folder string) (string, error) {
	fromRel, err := v.Rel(from)
	if err != nil {
		return "", fmt.Errorf("invalid source: %w", err)
	}
	dir, base := path.Split(fromRel)
	toProject, folder = strings.TrimSpace(toProject), strings.TrimSpace(folder)
	if toProject == "" {
		if strings.Trim(folder, "/") != "" {
			return "", errors.New("invalid folder: a note at the vault's root has none, name a project")
		}
		return base, nil
	}
	clean, err := v.CheckExistingProject(toProject)
	if err != nil {
		return "", fmt.Errorf("invalid project: %w", err)
	}
	if folder == "" {
		_, folder, _ = strings.Cut(dir, "/")
	}
	target, err := v.Rel(clean + "/" + folder + "/" + base)
	if err != nil {
		return "", fmt.Errorf("invalid folder: %w", err)
	}
	return target, nil
}

// MoveNoteRewriting moves a note to another project, where MoveTarget puts
// it, and delegates to RenameNoteRewriting, with rewrite and known, which
// keeps the wiki-link rewrite and the reindex in one place. A project that is
// not there is created, when its name may be a new one's.
func (v *Vault) MoveNoteRewriting(idx *index.Index, from, toProject, folder string, rewrite, known func(path string) bool) ([]string, error) {
	target, err := v.MoveTarget(from, toProject, folder)
	if err != nil {
		return nil, err
	}
	if project, _, ok := strings.Cut(target, "/"); ok {
		if st, err := os.Stat(filepath.Join(v.Root, project)); err != nil || !st.IsDir() {
			if _, err := v.CheckProject(project); err != nil {
				return nil, fmt.Errorf("invalid project: %w", err)
			}
		}
	}
	return v.RenameNoteRewriting(idx, from, target, rewrite, known)
}

func toIndexNote(n *Note) index.NoteDoc {
	return index.NoteDoc{
		Path:    n.Path,
		Title:   n.Title,
		Body:    string(n.Content),
		ModTime: n.ModTime.Unix(),
		Size:    n.Size,
	}
}
