package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// An Obsidian base is read and listed, never written (IMP-118).
func TestBases(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/books.base", "views:\n  - type: table\n")
	write(t, v.Root, "p/sub/more.BASE", "views: []\n")
	write(t, v.Root, "p/.hidden.base", "views: []\n")
	write(t, v.Root, "p/.obsidian/x.base", "views: []\n")
	write(t, v.Root, "q/other.base", "views: []\n")
	write(t, v.Root, "p/note.md", "# Note\n")

	all, err := v.ListBases("")
	if err != nil || !slices.Equal(all, []string{"p/books.base", "p/sub/more.BASE", "q/other.base"}) {
		t.Errorf("ListBases = %v, %v", all, err)
	}
	if p, _ := v.ListBases("p"); !slices.Equal(p, []string{"p/books.base", "p/sub/more.BASE"}) {
		t.Errorf("ListBases(p) = %v", p)
	}
	if none, err := v.ListBases("nope"); err != nil || len(none) != 0 {
		t.Errorf("a missing project has none: %v %v", none, err)
	}

	b, err := v.LoadBase("p/books.base")
	if err != nil || b.Title != "books" || string(b.Content) != "views:\n  - type: table\n" || b.ETag() == "" {
		t.Errorf("LoadBase = %+v, %v", b, err)
	}
	if _, err := v.LoadBase("p/note.md"); !errors.Is(err, ErrNotBase) {
		t.Errorf("a note is no base: %v", err)
	}
	if _, err := v.Load("p/books.base"); !errors.Is(err, ErrNotNote) {
		t.Errorf("a base is no note: %v", err)
	}
	if err := v.Save("p/books.base", []byte("x")); !errors.Is(err, ErrNotNote) {
		t.Errorf("a base is never written: %v", err)
	}
}

// The file tree lists bases and canvases in one walk (IMP-160, S2-15).
func TestListBasesAndCanvases(t *testing.T) {
	v := newTestVault(t)
	write(t, v.Root, "p/books.base", "views: []\n")
	write(t, v.Root, "p/board.canvas", "{}\n")
	write(t, v.Root, "p/note.md", "# Note\n")
	write(t, v.Root, "q/map.canvas", "{}\n")

	all, err := v.ListBasesAndCanvases("")
	if err != nil || !slices.Equal(all, []string{"p/board.canvas", "p/books.base", "q/map.canvas"}) {
		t.Errorf("ListBasesAndCanvases = %v, %v", all, err)
	}
	if p, _ := v.ListBasesAndCanvases("p"); !slices.Equal(p, []string{"p/board.canvas", "p/books.base"}) {
		t.Errorf("ListBasesAndCanvases(p) = %v", p)
	}
}

// The list is kept for basesCanvasesMaxAge (IMP-249 point 2): a canvas
// written on disk with no watcher shows up once it is that old, or at once
// after ForgetBasesAndCanvases, the server's own folder moves.
func TestListBasesAndCanvases_Kept(t *testing.T) {
	v := newTestVault(t)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	v.files.now = func() time.Time { return now }
	write(t, v.Root, "p/books.base", "views: []\n")
	if all, _ := v.ListBasesAndCanvases(""); !slices.Equal(all, []string{"p/books.base"}) {
		t.Fatalf("first walk: %v", all)
	}
	write(t, v.Root, "p/board.canvas", "{}\n")
	write(t, v.Root, "q/map.canvas", "{}\n")
	if all, _ := v.ListBasesAndCanvases(""); !slices.Equal(all, []string{"p/books.base"}) {
		t.Errorf("within the age, the kept list: %v", all)
	}
	now = now.Add(basesCanvasesMaxAge)
	if all, _ := v.ListBasesAndCanvases(""); !slices.Equal(all, []string{"p/board.canvas", "p/books.base", "q/map.canvas"}) {
		t.Errorf("after the age, the disk: %v", all)
	}
	// One walk serves the projects: q's list comes from the kept one.
	if err := os.Remove(filepath.Join(v.Root, "q", "map.canvas")); err != nil {
		t.Fatal(err)
	}
	if q, _ := v.ListBasesAndCanvases("q"); !slices.Equal(q, []string{"q/map.canvas"}) {
		t.Errorf("q from the kept list: %v", q)
	}
	v.ForgetBasesAndCanvases()
	if q, _ := v.ListBasesAndCanvases("q"); len(q) != 0 {
		t.Errorf("q after a forget: %v", q)
	}
	if p, _ := v.ListBasesAndCanvases("p"); !slices.Equal(p, []string{"p/board.canvas", "p/books.base"}) {
		t.Errorf("p: %v", p)
	}
	if _, err := v.ListBasesAndCanvases("../x"); err == nil {
		t.Error("a project outside the vault is refused")
	}
}

// A walk that a drop overtook is not kept: it may have missed the change.
func TestFilesCache_DropOvertakesWalk(t *testing.T) {
	var c filesCache
	_, gen, ok := c.get()
	if ok {
		t.Fatal("an empty cache answers")
	}
	c.forget() // the watcher, while the walk ran
	c.put(gen, []string{"p/old.canvas"})
	if _, _, ok := c.get(); ok {
		t.Error("the overtaken walk was kept")
	}
	_, gen, _ = c.get()
	c.put(gen, []string{"p/a.canvas", "p/sub/b.base"})
	if c.forgetUnder("q") || c.forgetUnder("p/su") {
		t.Error("a folder holding none of the files dropped the list")
	}
	if !c.forgetUnder("p/sub") {
		t.Error("a folder holding p/sub/b.base did not drop the list")
	}
	if _, _, ok := c.get(); ok {
		t.Error("kept after forgetUnder")
	}
}

// The server's own folder moves drop the list: a project renamed or
// deleted takes its canvas along at once.
func TestListBasesAndCanvases_ProjectMoves(t *testing.T) {
	v := newTestVault(t)
	idx := openIndex(t)
	write(t, v.Root, "p/board.canvas", "{}\n")
	write(t, v.Root, "p/n.md", "# n\n")
	if err := v.ScanInto(idx); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.ListBasesAndCanvases(""); !slices.Equal(all, []string{"p/board.canvas"}) {
		t.Fatalf("before: %v", all)
	}
	if err := v.RenameProject(idx, "p", "r"); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.ListBasesAndCanvases(""); !slices.Equal(all, []string{"r/board.canvas"}) {
		t.Errorf("after the rename: %v", all)
	}
	if _, err := v.DeleteProject("r"); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.ListBasesAndCanvases(""); len(all) != 0 {
		t.Errorf("after the delete: %v", all)
	}
}

// A base or a canvas that is a link, or sits in a linked folder, is not
// read: it reached files outside the vault (IMP-163).
func TestLoadReadOnly_RefusesLinks(t *testing.T) {
	v := newTestVault(t)
	outside := t.TempDir()
	write(t, outside, "secret.base", "views: []\n")
	write(t, outside, "dir/board.canvas", "{}\n")
	write(t, v.Root, "p/note.md", "# Note\n")
	if err := os.Symlink(filepath.Join(outside, "secret.base"), filepath.Join(v.Root, "p", "secret.base")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if err := os.Symlink(filepath.Join(outside, "dir"), filepath.Join(v.Root, "p", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.LoadBase("p/secret.base"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a linked base: %v", err)
	}
	if _, err := v.LoadCanvas("p/linked/board.canvas"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a canvas in a linked folder: %v", err)
	}
	write(t, v.Root, "q/boards/other.canvas", "{}\n")
	if err := os.Symlink(filepath.Join(v.Root, "q", "boards"), filepath.Join(v.Root, "p", "inner")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.LoadCanvas("p/inner/other.canvas"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a canvas of another project through a linked folder: %v", err)
	}
	write(t, v.Root, "p/real.base", "views: []\n")
	if _, err := v.LoadBase("p/real.base"); err != nil {
		t.Errorf("a plain base: %v", err)
	}
}
