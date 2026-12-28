package vault

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/gosidian/gosidian/internal/index"
)

// watchWorkers is how many changed paths the watcher handles at once.
const watchWorkers = 4

// Watch starts a recursive fsnotify watcher on the vault and reindexes files
// as they change. If onChange is non-nil it is invoked after every successful
// reindex (create/update/delete) with the vault-relative path that changed,
// a note or a folder gone. Blocks until ctx is cancelled.
func (v *Vault) Watch(ctx context.Context, idx *index.Index, onChange func(rel string)) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()

	if err := v.addRecursive(w, v.Root); err != nil {
		return err
	}

	handle := func(abs string) {
		rel, err := filepath.Rel(v.Root, abs)
		if err != nil {
			return
		}
		relSlash := filepath.ToSlash(rel)
		if _, err := v.Rel(relSlash); err != nil {
			return
		}
		if isBaseOrCanvas(abs) {
			// No note, kept in the file tree's list instead (IMP-249 point
			// 2): the list goes, and the tree is told, which it was not.
			v.files.forget()
			if onChange != nil {
				onChange(relSlash)
			}
			return
		}
		if !v.IsNoteFile(abs) {
			// A folder moved or removed from outside sends one event, for
			// itself: its notes stayed in the index until a restart
			// (BUG-115, S5-15), and its bases and canvases stay in the
			// tree's list.
			if _, err := os.Lstat(abs); errors.Is(err, fs.ErrNotExist) {
				changed := v.files.forgetUnder(relSlash)
				if gone, err := idx.NotesByPrefix(relSlash); err == nil {
					// The index's LIKE ignores case: p/Docs is not under
					// p/docs, a folder renamed in its case alone.
					for _, n := range gone {
						if strings.HasPrefix(n.Path, relSlash+"/") {
							_ = idx.Delete(n.Path)
							changed = true
						}
					}
				}
				if changed && onChange != nil {
					onChange(relSlash)
				}
			}
			return
		}
		n, err := loadNote(v.Root, relSlash)
		if errors.Is(err, fs.ErrPermission) {
			// Closed to the server, not deleted: the index keeps it, as the
			// scan does (Vault.Scan).
			log.Printf("watcher: %s cannot be read, the index keeps what it had: %v", relSlash, err)
			return
		}
		if err != nil {
			// file likely deleted
			_ = idx.Delete(relSlash)
			if onChange != nil {
				onChange(relSlash)
			}
			return
		}
		doc := toIndexNote(n)
		// A write through the server has indexed the note already, and its
		// own event brings it here: indexing the same content again doubled
		// the index work of every write, and held the index while the next
		// write waited (IMP-185). As the boot scan, an unchanged note only
		// gets its new mtime and size.
		if old, ok, err := idx.StampOf(relSlash); err == nil && ok && old.Holds(doc) {
			if old.ModTime != doc.ModTime || old.Size != doc.Size {
				if err := idx.Touch(doc.Path, doc.ModTime, doc.Size); err != nil {
					log.Printf("watcher touch %s: %v", relSlash, err)
					return
				}
			}
		} else if err := idx.Upsert(doc); err != nil {
			log.Printf("watcher upsert %s: %v", relSlash, err)
			return
		}
		if onChange != nil {
			onChange(relSlash)
		}
	}

	// One pending timer per path, dropped when it fires, so the map holds
	// only the paths about to be handled. A timer that fires only queues its
	// path, once, and watchWorkers goroutines handle the queue: handled on
	// the timers' own goroutines, 14,792 attachments moved to the trash at
	// once ran 14,792 index queries together, each on its own SQLite
	// connection, and took 27 GB (BUG-123). mu guards the map and the queue.
	var mu sync.Mutex
	debounce := make(map[string]*time.Timer)
	var queue []string
	queued := make(map[string]bool)
	wake := make(chan struct{}, 1)
	signal := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	schedule := func(name string, wait time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		if t, ok := debounce[name]; ok {
			t.Stop()
		}
		var t *time.Timer
		t = time.AfterFunc(wait, func() {
			mu.Lock()
			if debounce[name] == t {
				delete(debounce, name)
			}
			if !queued[name] {
				queued[name] = true
				queue = append(queue, name)
			}
			mu.Unlock()
			signal()
		})
		debounce[name] = t
	}
	// next pops the oldest queued path, and wakes another worker while
	// paths are left, so a burst is shared among the workers.
	next := func() (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		if len(queue) == 0 {
			return "", false
		}
		name := queue[0]
		queue = queue[1:]
		if len(queue) == 0 {
			queue = nil
		} else {
			signal()
		}
		delete(queued, name)
		return name, true
	}
	for range watchWorkers {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-wake:
				}
				for name, ok := next(); ok; name, ok = next() {
					handle(name)
				}
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-w.Errors:
			log.Printf("watcher error: %v", err)
		case ev := <-w.Events:
			// What the vault skips is no vault content: hidden entries
			// (every save goes through a hidden temporary file, writeWhole),
			// node_modules, the state dir. A node_modules made by an npm
			// install had thousands of READMEs indexed (BUG-115, S5-9).
			if v.skipDir(v.Root, ev.Name) {
				continue
			}
			if ev.Op&fsnotify.Create != 0 {
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					// Watch the new dir and the dirs below it, each before
					// its entries are read, and schedule a re-index of the
					// notes, bases and canvases that landed inside before
					// the watch was active: fsnotify otherwise loses those
					// CREATE events on a subdir + file race.
					_ = filepath.WalkDir(ev.Name, func(p string, d fs.DirEntry, err error) error {
						if err != nil {
							return nil
						}
						if d.IsDir() {
							if v.skipDir(v.Root, p) {
								return fs.SkipDir
							}
							_ = w.Add(p)
							return nil
						}
						if v.IsNoteFile(d.Name()) || isBaseOrCanvas(d.Name()) {
							schedule(p, 50*time.Millisecond)
						}
						return nil
					})
				}
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename|fsnotify.Remove) == 0 {
				continue
			}
			schedule(ev.Name, 100*time.Millisecond)
		}
	}
}

// addRecursive watches root and the folders below it, leaving out those
// the vault skips: hidden ones, node_modules and the state dir, whose index
// writes would otherwise wake the watcher at every change. It reads no
// file's metadata: a vault of thousands of notes was lstat'ed note by note
// at every start, to find its folders. A folder below root that the server
// may not read is left out, with a line in the log: it ended the watch of
// the whole vault.
func (v *Vault) addRecursive(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil {
			if !d.IsDir() {
				return nil
			}
			if v.skipDir(v.Root, path) {
				return fs.SkipDir
			}
			err = w.Add(path)
		}
		if path != root && errors.Is(err, fs.ErrPermission) {
			log.Printf("watcher: %s is not watched: %v", path, err)
			return fs.SkipDir
		}
		return err
	})
}
