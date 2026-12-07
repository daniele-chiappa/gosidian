package vault

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gosidian/gosidian/internal/parser"
)

type Note struct {
	Path string // relative to vault root, forward-slashed, e.g. "folder/note.md"
	// Title is the file name without its extension: the index keys a link
	// by it (DisplayTitle gives the frontmatter's title).
	Title   string
	Content []byte
	ModTime time.Time
	Size    int64
}

// ETag returns an opaque version stamp for the note. Format is
// "<mtime_ns>-<size>". Clients receive this in memory_get responses and may
// pass it back as if_match on writes to get optimistic-locking safety
// (request rejected if the note changed since they last read it).
func (n *Note) ETag() string {
	return etagOf(n.ModTime, n.Size)
}

// DisplayTitle is the title a reader of the note is shown: its
// frontmatter's, else its file name, as the index stores it (IMP-219).
func (n *Note) DisplayTitle() string {
	if t := parser.TitleForPath(n.Path, n.Content); t != "" {
		return t
	}
	return n.Title
}

// NoteStat describes a note file without reading it.
type NoteStat struct {
	Path    string
	Size    int64
	ModTime time.Time
}

// ETag is the stamp Note.ETag returns for the same file.
func (n NoteStat) ETag() string { return etagOf(n.ModTime, n.Size) }

func etagOf(mod time.Time, size int64) string {
	return fmt.Sprintf("%d-%d", mod.UnixNano(), size)
}

func titleFromPath(rel string) string {
	base := filepath.Base(rel)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// loadNote reads the note at rel. Its stamp is the open file's, so the
// ETag describes the bytes read even when a save renames another file in
// at the same time, and a path lookup is saved.
func loadNote(root, rel string) (*Note, error) {
	data, st, err := readRegular(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	return &Note{
		Path:    filepath.ToSlash(rel),
		Title:   titleFromPath(rel),
		Content: data,
		ModTime: st.ModTime(),
		Size:    st.Size(),
	}, nil
}

// errNoFile is a note's path that holds a named pipe, a socket or a device:
// no note, as one that is not there, so a read finds none and a write makes
// one. A folder stays an error of its own (EISDIR), as before.
var errNoFile = fmt.Errorf("not a regular file: %w", fs.ErrNotExist)

// readRegular reads the regular file at abs, with the stat of the open
// file. A named pipe called like a note held its open until a writer came,
// which stopped the boot scan for ever: the open does not wait (openNoWait),
// and anything but a regular file or a folder is errNoFile.
func readRegular(abs string) ([]byte, fs.FileInfo, error) {
	f, err := openNoWait(abs)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	switch {
	case st.IsDir():
		return nil, nil, &fs.PathError{Op: "read", Path: abs, Err: syscall.EISDIR}
	case !st.Mode().IsRegular():
		return nil, nil, &fs.PathError{Op: "read", Path: abs, Err: errNoFile}
	}
	data, err := readAll(f, st.Size())
	if err != nil {
		return nil, nil, err
	}
	return data, st, nil
}

// readAll reads f to its end as os.ReadFile does, sized by the size its
// stat gave plus a byte for the read that finds the end, so a note takes no
// more memory than os.ReadFile gave it.
func readAll(f *os.File, size int64) ([]byte, error) {
	data := make([]byte, 0, max(int(size)+1, 512))
	for {
		n, err := f.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if err == io.EOF {
			return data, nil
		}
		if err != nil {
			return nil, err
		}
		if len(data) == cap(data) {
			data = append(data, 0)[:len(data)] // grew meanwhile
		}
	}
}
