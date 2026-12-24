// Package imaging makes the images of the vault small enough for a model to
// read, with the standard library alone: the attachments stay as they are.
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // JPEG reads them, the first frame of an animation
	"image/jpeg"
	_ "image/png"
	"net/http"
)

// jpegQuality keeps the text of a screenshot readable.
const jpegQuality = 85

// ErrEmpty is an image with no pixels: a GIF's frame may say so and decode.
var ErrEmpty = errors.New("the image has no pixels")

// FormatError is an image in a format the server does not read.
type FormatError struct{ Format string } // "HEIC"; "" when it is not known

func (e *FormatError) Error() string {
	if e.Format == "" {
		return "not a JPEG, PNG or GIF image"
	}
	return e.Format + " cannot be converted by the server, which reads JPEG, PNG and GIF"
}

// PixelsError is an image too large to decode.
type PixelsError struct{ Width, Height, Max int }

func (e *PixelsError) Error() string {
	return fmt.Sprintf("%d×%d is over %d pixels", e.Width, e.Height, e.Max)
}

// Picture is an image made by JPEG.
type Picture struct {
	Data          []byte
	Width, Height int
	// SourceWidth and SourceHeight are the image's own, turned upright.
	SourceWidth, SourceHeight int
}

// JPEG gives an image as a JPEG whose longest side is at most maxSide,
// upright as its EXIF orientation says, on white where it is transparent.
// Only the pixels are kept: the EXIF data, the GPS position in it, the
// comments and the colour profile are not. The size is read from the header
// first, and an image over maxPixels is not decoded (*PixelsError): a few
// KiB can declare gigabytes.
func JPEG(data []byte, maxSide, maxPixels int) (*Picture, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) {
		return nil, &FormatError{Format: unreadFormat(data)}
	}
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, &PixelsError{Width: cfg.Width, Height: cfg.Height, Max: maxPixels}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// A GIF's first frame may be smaller than the GIF.
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	tw, th := w, h
	if long := max(w, h); long > maxSide {
		tw, th = max(w*maxSide/long, 1), max(h*maxSide/long, 1)
	}
	small, err := Shrink(img, tw, th)
	if err != nil {
		return nil, err
	}
	turn := orientation(data)
	small = upright(small, turn)
	onWhite(small)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, small, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, err
	}
	if turn >= 5 {
		w, h = h, w
	}
	return &Picture{Data: b.Bytes(), Width: small.Rect.Dx(), Height: small.Rect.Dy(), SourceWidth: w, SourceHeight: h}, nil
}

// Shrink scales img to tw×th pixels, neither over img's own. The pixels of
// each target pixel's area are averaged: a box filter, which keeps text
// readable when an image shrinks by a large factor. The rows are converted
// a few at a time, so it takes little memory over img's. An image with no
// pixels is ErrEmpty.
func Shrink(img image.Image, tw, th int) (*image.RGBA, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, ErrEmpty
	}
	if tw < 1 || th < 1 || tw > w || th > h {
		return nil, fmt.Errorf("an image of %d×%d cannot shrink to %d×%d", w, h, tw, th)
	}
	rows := image.NewRGBA(image.Rect(0, 0, w, (h+th-1)/th))
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	for ty := range th {
		y0 := ty * h / th
		n := (ty+1)*h/th - y0
		draw.Draw(rows, image.Rect(0, 0, w, n), img, image.Pt(b.Min.X, b.Min.Y+y0), draw.Src)
		for tx := range tw {
			x0, x1 := tx*w/tw, (tx+1)*w/tw
			var sum [4]int
			for y := range n {
				row := rows.Pix[y*rows.Stride+x0*4 : y*rows.Stride+x1*4]
				for i := 0; i < len(row); i += 4 {
					sum[0] += int(row[i])
					sum[1] += int(row[i+1])
					sum[2] += int(row[i+2])
					sum[3] += int(row[i+3])
				}
			}
			o := ty*dst.Stride + tx*4
			for c := range 4 {
				dst.Pix[o+c] = uint8(sum[c] / (n * (x1 - x0)))
			}
		}
	}
	return dst, nil
}

// onWhite puts a white page behind img, in place: JPEG has no
// transparency, and the colours alone would come out on black.
func onWhite(img *image.RGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		rest := 255 - img.Pix[i+3] // the colours are premultiplied
		img.Pix[i] += rest
		img.Pix[i+1] += rest
		img.Pix[i+2] += rest
		img.Pix[i+3] = 255
	}
}

// unreadFormat names the format of an image the standard library does not
// read, from its first bytes (a phone's HEIC is often named .jpg); "" for
// any other data.
func unreadFormat(data []byte) string {
	head := data[:min(len(data), 1024)]
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "avif", "avis":
			return "AVIF"
		case "heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1":
			return "HEIC"
		}
	}
	switch {
	case http.DetectContentType(head) == "image/webp":
		return "WebP"
	case bytes.Contains(head, []byte("<svg")):
		return "SVG"
	}
	return ""
}
