package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
)

// orientation is the EXIF orientation of a JPEG, 1 to 8: how a phone says
// it was held. 1, upright, for one that has none and for any other image.
func orientation(data []byte) int {
	if !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		return 1
	}
	// The segments before the image's data: FF, the marker, the length with
	// its own two bytes.
	for data = data[2:]; len(data) >= 4 && data[0] == 0xFF && data[1] != 0xDA; {
		if data[1] == 0xFF { // a fill byte
			data = data[1:]
			continue
		}
		end := 2 + int(binary.BigEndian.Uint16(data[2:]))
		if end < 4 || end > len(data) {
			break
		}
		if tiff, ok := bytes.CutPrefix(data[4:end], []byte("Exif\x00\x00")); ok && data[1] == 0xE1 {
			return tiffOrientation(tiff)
		}
		data = data[end:]
	}
	return 1
}

// tiffOrientation reads the orientation from the first directory of an EXIF
// segment's TIFF data.
func tiffOrientation(tiff []byte) int {
	const tag, entry = 0x0112, 12
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	at := uint64(order.Uint32(tiff[4:]))
	if at+2 > uint64(len(tiff)) {
		return 1
	}
	dir := tiff[at+2:]
	for range order.Uint16(tiff[at:]) {
		if len(dir) < entry {
			break
		}
		if order.Uint16(dir) == tag {
			if v := int(order.Uint16(dir[8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
		dir = dir[entry:]
	}
	return 1
}

// upright turns src as its EXIF orientation says.
func upright(src *image.RGBA, orientation int) *image.RGBA {
	if orientation == 1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 { // on its side
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range dst.Rect.Dy() {
		for x := range dst.Rect.Dx() {
			sx, sy := x, y
			switch orientation {
			case 2: // mirrored
				sx = w - 1 - x
			case 3: // upside down
				sx, sy = w-1-x, h-1-y
			case 4: // mirrored, upside down
				sy = h - 1 - y
			case 5: // mirrored, on its left side
				sx, sy = y, x
			case 6: // on its left side: a quarter turn clockwise
				sx, sy = y, h-1-x
			case 7: // mirrored, on its right side
				sx, sy = w-1-y, h-1-x
			case 8: // on its right side: a quarter turn back
				sx, sy = w-1-y, x
			}
			copy(dst.Pix[dst.PixOffset(x, y):][:4], src.Pix[src.PixOffset(sx, sy):][:4])
		}
	}
	return dst
}
