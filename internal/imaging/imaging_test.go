package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

var (
	red   = color.RGBA{R: 255, A: 255}
	green = color.RGBA{G: 255, A: 255}
	blue  = color.RGBA{B: 255, A: 255}
	white = color.RGBA{R: 255, G: 255, B: 255, A: 255}
)

// corners is a w×h image with a colour in each quarter: red and green above,
// blue and white below.
func corners(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := [2][2]color.RGBA{{red, green}, {blue, white}}[y*2/h][x*2/w]
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// near says whether the pixel of img at the fractions fx, fy is about c.
func near(img image.Image, fx, fy float64, c color.RGBA) bool {
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Min.X+int(fx*float64(b.Dx())), b.Min.Y+int(fy*float64(b.Dy()))).RGBA()
	d := func(a uint32, b uint8) bool { x := int(a>>8) - int(b); return x > -40 && x < 40 }
	return d(r, c.R) && d(g, c.G) && d(bl, c.B)
}

// withEXIF is a JPEG of img with an EXIF segment as a phone writes it: the
// orientation, and a GPS directory with the latitude's reference and value.
func withEXIF(t *testing.T, img image.Image, order binary.AppendByteOrder, orientation uint16) []byte {
	t.Helper()
	mark := "II*\x00"
	if order == binary.AppendByteOrder(binary.BigEndian) {
		mark = "MM\x00*"
	}
	entry := func(b []byte, tag, kind uint16, count, value uint32) []byte {
		b = order.AppendUint32(order.AppendUint16(order.AppendUint16(b, tag), kind), count)
		if kind == 3 { // a SHORT is at the start of the value's four bytes
			return order.AppendUint16(order.AppendUint16(b, uint16(value)), 0)
		}
		return order.AppendUint32(b, value)
	}
	tiff := order.AppendUint32([]byte(mark), 8)
	tiff = order.AppendUint16(tiff, 2)
	tiff = entry(tiff, 0x0112, 3, 1, uint32(orientation))
	tiff = entry(tiff, 0x8825, 4, 1, 38) // the GPS directory, after this one
	tiff = order.AppendUint32(tiff, 0)
	tiff = order.AppendUint16(tiff, 1)
	tiff = entry(tiff, 0x0002, 2, 12, 56)
	tiff = order.AppendUint32(tiff, 0)
	tiff = append(tiff, "GPS-12-34-56"...)

	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, binary.BigEndian.AppendUint16(nil, uint16(len(seg)+2))...)
	return append(append(out, seg...), b.Bytes()[2:]...)
}

func decode(t *testing.T, p *Picture) image.Image {
	t.Helper()
	img, format, err := image.Decode(bytes.NewReader(p.Data))
	if err != nil || format != "jpeg" {
		t.Fatalf("not a JPEG: %s %v", format, err)
	}
	if b := img.Bounds(); b.Dx() != p.Width || b.Dy() != p.Height {
		t.Fatalf("%v, said %d×%d", b, p.Width, p.Height)
	}
	return img
}

// Each orientation shows the corners where a viewer that honours it does,
// and neither the EXIF data nor the position is left.
func TestJPEG_OrientationAppliedAndMetadataDropped(t *testing.T) {
	for o, want := range map[uint16][4]color.RGBA{ // top left, top right, bottom left, bottom right
		1: {red, green, blue, white}, 2: {green, red, white, blue},
		3: {white, blue, green, red}, 4: {blue, white, red, green},
		5: {red, blue, green, white}, 6: {blue, red, white, green},
		7: {white, green, blue, red}, 8: {green, white, red, blue},
		9: {red, green, blue, white}, // not an orientation
	} {
		for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			src := withEXIF(t, corners(400, 200), order, o)
			if !bytes.Contains(src, []byte("GPS-12-34-56")) {
				t.Fatal("the fixture has no position")
			}
			p, err := JPEG(src, 100, 1_000_000)
			if err != nil {
				t.Fatal(err)
			}
			img := decode(t, p)
			w, h, sw, sh := 100, 50, 400, 200
			if o >= 5 && o <= 8 {
				w, h, sw, sh = h, w, sh, sw
			}
			if p.Width != w || p.Height != h || p.SourceWidth != sw || p.SourceHeight != sh {
				t.Errorf("orientation %d: %d×%d from %d×%d", o, p.Width, p.Height, p.SourceWidth, p.SourceHeight)
			}
			for i, at := range [4][2]float64{{.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
				if !near(img, at[0], at[1], want[i]) {
					t.Errorf("orientation %d %v: corner %d is %v, want %v", o, order, i, img.At(int(at[0]*float64(w)), int(at[1]*float64(h))), want[i])
				}
			}
			if bytes.Contains(p.Data, []byte("Exif")) || bytes.Contains(p.Data, []byte("GPS")) {
				t.Errorf("orientation %d: the metadata is still there", o)
			}
		}
	}
}

// A small image is not enlarged, and loses its metadata all the same.
func TestJPEG_SmallImage(t *testing.T) {
	p, err := JPEG(withEXIF(t, corners(60, 40), binary.LittleEndian, 1), 1280, 1_000_000)
	if err != nil || p.Width != 60 || p.Height != 40 || bytes.Contains(p.Data, []byte("Exif")) {
		t.Fatalf("%+v %v", p, err)
	}
	// A line stays a line.
	if p, err = JPEG(pngOf(t, image.NewRGBA(image.Rect(0, 0, 4000, 1))), 100, 1_000_000); err != nil || p.Width != 100 || p.Height != 1 {
		t.Errorf("%+v %v", p, err)
	}
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestJPEG_TransparentIsWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := 0; i < len(img.Pix)/2; i += 4 {
		copy(img.Pix[i:], []byte{255, 0, 0, 255})
	}
	p, err := JPEG(pngOf(t, img), 20, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if out := decode(t, p); !near(out, .5, .25, red) || !near(out, .5, .75, white) {
		t.Errorf("%v above, %v below", out.At(10, 5), out.At(10, 15))
	}
}

// An animation gives its first frame, which may be smaller than the GIF.
func TestJPEG_GIFFirstFrame(t *testing.T) {
	frame := func(r image.Rectangle, c color.Color) *image.Paletted {
		p := image.NewPaletted(r, color.Palette{c})
		return p
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{
		Image:  []*image.Paletted{frame(image.Rect(10, 10, 50, 30), green), frame(image.Rect(0, 0, 60, 40), red)},
		Delay:  []int{1, 1},
		Config: image.Config{Width: 60, Height: 40},
	}); err != nil {
		t.Fatal(err)
	}
	p, err := JPEG(b.Bytes(), 1280, 1_000_000)
	if err != nil || p.Width != 40 || p.Height != 20 || !near(decode(t, p), .5, .5, green) {
		t.Fatalf("%+v %v", p, err)
	}
}

// A few bytes that declare a huge image are refused from the header: the
// data after it is not even there.
func TestJPEG_BombIsNotDecoded(t *testing.T) {
	ihdr := []byte("IHDR")
	ihdr = binary.BigEndian.AppendUint32(ihdr, 60_000)
	ihdr = binary.BigEndian.AppendUint32(ihdr, 60_000)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	bomb := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	bomb = binary.BigEndian.AppendUint32(append(bomb, ihdr...), crc32.ChecksumIEEE(ihdr))
	_, err := JPEG(bomb, 1280, 50_000_000)
	var pixels *PixelsError
	if !errors.As(err, &pixels) || pixels.Width != 60_000 {
		t.Fatalf("%v", err)
	}
	if _, err := JPEG(pngOf(t, corners(100, 100)), 50, 9_999); !errors.As(err, &pixels) {
		t.Errorf("one pixel over: %v", err)
	}
	if _, err := JPEG(pngOf(t, corners(100, 100)), 50, 10_000); err != nil {
		t.Errorf("at the cap: %v", err)
	}
}

func TestJPEG_FormatsItCannotRead(t *testing.T) {
	for name, tc := range map[string]struct{ data, format string }{
		"heic": {"\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic", "HEIC"},
		"avif": {"\x00\x00\x00\x18ftypavif\x00\x00\x00\x00", "AVIF"},
		"webp": {"RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00", "WebP"},
		"svg":  {"<?xml version=\"1.0\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\"/>", "SVG"},
		"text": {"not an image", ""}, "empty": {"", ""},
	} {
		_, err := JPEG([]byte(tc.data), 100, 1000)
		var format *FormatError
		if !errors.As(err, &format) || format.Format != tc.format {
			t.Errorf("%s: %v", name, err)
		}
	}
	whole := pngOf(t, corners(100, 100))
	if _, err := JPEG(whole[:len(whole)/2], 100, 1_000_000); err == nil {
		t.Error("half a PNG was read")
	}
}

// Broken EXIF data is no orientation, and never a panic.
func TestOrientation_Broken(t *testing.T) {
	whole := withEXIF(t, corners(20, 10), binary.LittleEndian, 6)
	for n := range 120 {
		orientation(whole[:n])
		cut := bytes.Clone(whole)
		cut[n] ^= 0xFF
		orientation(cut)
	}
	if o := orientation(whole); o != 6 {
		t.Errorf("orientation %d", o)
	}
	// Fill bytes before the segment are allowed.
	if o := orientation(append([]byte{0xFF, 0xD8, 0xFF, 0xFF}, whole[2:]...)); o != 6 {
		t.Errorf("after fill bytes: %d", o)
	}
}

// A GIF's frame, or a JPEG, may say it has no pixels and decode all the
// same: an error, not a division by zero.
func TestJPEG_NoPixels(t *testing.T) {
	for _, size := range []string{"\x00\x00\x2C\x01", "\x2C\x01\x00\x00", "\x00\x00\x00\x00"} {
		empty := "GIF89a\x2C\x01\x2C\x01\x80\x00\x00\x00\x00\x00\xFF\xFF\xFF\x2C\x00\x00\x00\x00" + size + "\x00\x02\x01\x2C\x00\x3B"
		if _, _, err := image.Decode(bytes.NewReader([]byte(empty))); err != nil {
			t.Fatalf("the fixture does not decode: %v", err)
		}
		if _, err := JPEG([]byte(empty), 100, 1_000_000); !errors.Is(err, ErrEmpty) {
			t.Errorf("a frame of size %q: %v", size, err)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, corners(40, 20), nil); err != nil {
		t.Fatal(err)
	}
	sof := bytes.Index(b.Bytes(), []byte{0xFF, 0xC0})
	for _, at := range []int{sof + 5, sof + 7} { // the height, the width
		cut := bytes.Clone(b.Bytes())
		cut[at], cut[at+1] = 0, 0
		if _, err := JPEG(cut, 10, 1_000_000); err == nil {
			t.Errorf("a JPEG with no pixels was read (byte %d)", at)
		}
	}
}

// Shrink refuses what it cannot average over: a target with no pixels, or
// larger than the image.
func TestShrink_Contract(t *testing.T) {
	img := corners(40, 20)
	for _, size := range [][2]int{{0, 10}, {10, 0}, {-1, 10}, {41, 20}, {40, 21}} {
		if _, err := Shrink(img, size[0], size[1]); err == nil {
			t.Errorf("%v accepted", size)
		}
	}
	for _, size := range [][2]int{{40, 20}, {1, 1}, {39, 19}} {
		if out, err := Shrink(img, size[0], size[1]); err != nil || out.Rect.Dx() != size[0] || out.Rect.Dy() != size[1] {
			t.Errorf("%v: %v", size, err)
		}
	}
	if _, err := Shrink(image.NewRGBA(image.Rect(5, 5, 5, 9)), 1, 1); !errors.Is(err, ErrEmpty) {
		t.Errorf("no pixels: %v", err)
	}
}
