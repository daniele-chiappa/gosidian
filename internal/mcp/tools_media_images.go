package mcp

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/imaging"
	"github.com/gosidian/gosidian/internal/parser"
)

// ImageLimits cap the images memory_get gives with media: "images"
// (IMP-264): how many a call, the bytes of their JPEGs together, the longest
// side they are scaled to, and the pixels of an image the server decodes.
type ImageLimits struct {
	Max, MaxBytes, MaxSide, MaxPixels int
}

// defaultImageLimits are the ones of [mcp] images_* (config.Default).
var defaultImageLimits = ImageLimits{Max: 10, MaxBytes: 4 << 20, MaxSide: 1280, MaxPixels: 50_000_000}

// SetImageLimits configures the caps of the images memory_get gives. A zero
// keeps its default.
func (s *Server) SetImageLimits(l ImageLimits) {
	for _, f := range []struct {
		dst *int
		n   int
	}{{&s.images.Max, l.Max}, {&s.images.MaxBytes, l.MaxBytes}, {&s.images.MaxSide, l.MaxSide}, {&s.images.MaxPixels, l.MaxPixels}} {
		if f.n > 0 {
			*f.dst = f.n
		}
	}
}

// noteImages says which images of a note a result carries, in the order of
// its image blocks, and which it does not and why.
type noteImages struct {
	Given   []givenImage `json:"given"`
	LeftOut []leftImage  `json:"left_out,omitempty"`
	// MoreLeftOut counts the ones past maxLeftOutListed.
	MoreLeftOut int `json:"more_left_out,omitempty"`
}

type givenImage struct {
	Src    string `json:"src"` // as the note writes it
	Path   string `json:"path"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// ScaledFrom is the image's own size, "4032×3024", when it was larger.
	ScaledFrom string `json:"scaled_from,omitempty"`
}

type leftImage struct {
	Src    string `json:"src"`
	Reason string `json:"reason"`
}

const (
	// maxLeftOutListed is how many images left out are listed, and
	// maxSrcShown the bytes of a target shown: a data: URI holds the image.
	maxLeftOutListed = 50
	maxSrcShown      = 200
)

// The reasons an image is left out that depend on nothing. The first is the
// same for a file that is not there and for one the token may not read: the
// answer must not tell that a file of another project exists.
const (
	imageNotFound = "no such image among those this token can read"
	imageOutside  = "not a file of the vault: the server never fetches it"
)

func (n *noteImages) leave(src, reason string) {
	if len(n.LeftOut) == maxLeftOutListed {
		n.MoreLeftOut++
		return
	}
	n.LeftOut = append(n.LeftOut, leftImage{Src: truncateExcerpt(src, maxSrcShown), Reason: reason})
}

// withNoteImages is the result of memory_get with media: "images": nc, and
// the images the note at rel shows as JPEG image blocks after it. The result
// has no structured content, unlike the others: a client such as Claude Code
// shows only that one when there is one, and the images would be lost.
func (s *Server) withNoteImages(ctx context.Context, tok *auth.Token, rel string, content []byte, nc noteContent) (*mcp.CallToolResult, error) {
	images, blocks, err := s.noteImages(ctx, tok, rel, content)
	if err != nil {
		return nil, err
	}
	nc.Images = images
	text, err := json.Marshal(nc)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{Content: append([]mcp.Content{mcp.NewTextContent(string(text))}, blocks...)}, nil
}

// noteImages reads the images the note at rel shows, in order, up to the
// limits.
func (s *Server) noteImages(ctx context.Context, tok *auth.Token, rel string, content []byte) (*noteImages, []mcp.Content, error) {
	out := &noteImages{Given: []givenImage{}}
	var blocks []mcp.Content
	bytes, full := 0, "" // full: why no more images are taken
	for _, img := range s.shownImages(tok, rel, content) {
		if len(out.Given) == s.images.Max {
			full = fmt.Sprintf("past the %d images of one call (mcp.images_max)", s.images.Max)
		}
		if img.reason != "" || full != "" {
			out.leave(img.src, cmp.Or(img.reason, full))
			continue
		}
		pic, err := s.readPicture(ctx, img.file)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			out.leave(img.src, err.Error())
			continue
		}
		if bytes += len(pic.Data); bytes > s.images.MaxBytes {
			full = fmt.Sprintf("past the %d bytes of one call (mcp.images_max_bytes)", s.images.MaxBytes)
			out.leave(img.src, full)
			continue
		}
		g := givenImage{Src: truncateExcerpt(img.src, maxSrcShown), Path: img.file, Width: pic.Width, Height: pic.Height}
		if pic.SourceWidth != pic.Width || pic.SourceHeight != pic.Height {
			g.ScaledFrom = fmt.Sprintf("%d×%d", pic.SourceWidth, pic.SourceHeight)
		}
		out.Given = append(out.Given, g)
		blocks = append(blocks, mcp.NewImageContent(base64.StdEncoding.EncodeToString(pic.Data), "image/jpeg"))
	}
	return out, blocks, nil
}

// shownImage is an image a note shows: its target as written, and the
// attachment, or why there is none to give.
type shownImage struct{ src, file, reason string }

// shownImages are the images the note at rel shows, each once, in order: an
// image note's own, then those of the text.
func (s *Server) shownImages(tok *auth.Token, rel string, content []byte) []shownImage {
	var out []shownImage
	seen := map[shownImage]bool{}
	add := func(img shownImage) {
		key := shownImage{file: img.file}
		if img.file == "" {
			key = img
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, img)
		}
	}
	if ref, kind := s.vault.MediaRefForNote(rel, content, s.readable(tok)); kind == "image" {
		add(s.attachmentShown(tok, ref.Path, ref.Path))
	}
	for _, img := range parser.Images(content) {
		if shown, ok := s.shownImage(tok, rel, img); ok {
			add(shown)
		}
	}
	return out
}

// shownImage finds what an image of the note at rel names, as the web UI
// does: an attachment, else the image of an image note. False for an embed
// that is no image, such as a note's.
func (s *Server) shownImage(tok *auth.Token, rel string, img parser.ImageRef) (shownImage, bool) {
	src := img.Target
	if !img.Embed {
		if strings.HasPrefix(src, "//") || strings.HasPrefix(src, "data:") || strings.Contains(src, "://") {
			return shownImage{src: src, reason: imageOutside}, true
		}
		target := src
		if i := strings.IndexAny(target, "?#"); i >= 0 {
			target = target[:i]
		}
		return s.attachmentShown(tok, src, s.layoutImage(tok, rel, target)), true
	}
	if file, ok := s.vault.ResolveAttachment(src, auth.ProjectOf(rel), s.attachmentsOf(tok)); ok {
		return s.attachmentShown(tok, src, file), imageExt(file)
	}
	if note := s.viewResolve(tok)(rel, src); note != "" {
		if n, err := s.vault.Load(note); err == nil {
			if ref, kind := s.vault.MediaRefForNote(n.Path, n.Content, s.readable(tok)); kind == "image" {
				return s.attachmentShown(tok, src, ref.Path), true
			}
		}
	}
	return shownImage{src: src, reason: imageNotFound}, imageExt(src)
}

// attachmentShown is the image src names, file when tok may read it.
func (s *Server) attachmentShown(tok *auth.Token, src, file string) shownImage {
	if file = s.layoutAttachment(tok, file); file == "" {
		return shownImage{src: src, reason: imageNotFound}
	}
	return shownImage{src: src, file: file}
}

// readPicture reads an attachment as a JPEG for a model. One at a time in
// the whole server: a decoded image takes up to some 15 bytes a pixel.
func (s *Server) readPicture(ctx context.Context, file string) (*imaging.Picture, error) {
	select {
	case s.imageSlot <- struct{}{}:
		defer func() { <-s.imageSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	f, st, _, err := s.vault.OpenAttachment(file)
	if err != nil {
		return nil, errors.New(imageNotFound)
	}
	defer f.Close()
	if st.Size() > attach.MaxBytes() {
		return nil, fmt.Errorf("a file of %d bytes, over %d (uploads.max_attachment_bytes)", st.Size(), attach.MaxBytes())
	}
	data, err := io.ReadAll(io.LimitReader(f, attach.MaxBytes()))
	if err != nil {
		return nil, errors.New("the file cannot be read")
	}
	pic, err := imaging.JPEG(data, s.images.MaxSide, s.images.MaxPixels)
	var pixels *imaging.PixelsError
	if errors.As(err, &pixels) {
		return nil, fmt.Errorf("%w (mcp.images_max_pixels)", err)
	}
	return pic, err
}

// imageExt says whether a name ends as an image's, of a kind the server
// takes as an attachment or not.
func imageExt(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".heic", ".heif", ".avif", ".bmp", ".tif", ".tiff":
		return true
	}
	_, isImage, err := attach.ValidateExt(ext)
	return err == nil && isImage
}
