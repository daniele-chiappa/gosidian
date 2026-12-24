package pipeline

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"

	"github.com/gosidian/gosidian/internal/imaging"
)

// The images a vision model reads cost tokens by their pixels (about one
// token per 32×32 for Qwen-VL): a 4K screenshot passes the 4096-token
// context Ollama gives a model by default, and a 36-megapixel one costs tens
// of thousands of tokens anywhere (IMP-179). llm.describe_media scales such
// an image down for the model only; the attachment stays as it is.

// maxDecodePixels caps the images scaled down: decoding one takes four bytes
// a pixel.
const maxDecodePixels = 80_000_000

// downscale returns data as a PNG of at most maxPixels pixels, its aspect
// kept, when it has more; else data itself, unchanged is true.
func downscale(data []byte, maxPixels int) (out []byte, unchanged bool, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("reading the image's size: %w", err)
	}
	w, h := cfg.Width, cfg.Height
	if maxPixels <= 0 || w*h <= maxPixels {
		return data, true, nil
	}
	if w*h > maxDecodePixels {
		return nil, false, fmt.Errorf("the image is %d×%d, more than %d pixels", w, h, maxDecodePixels)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false, err
	}
	// A GIF's first frame may be smaller than the GIF, and small enough.
	w, h = img.Bounds().Dx(), img.Bounds().Dy()
	scale := min(math.Sqrt(float64(maxPixels)/float64(max(w*h, 1))), 1)
	tw, th := max(int(float64(w)*scale), 1), max(int(float64(h)*scale), 1)
	small, err := imaging.Shrink(img, tw, th)
	if err != nil {
		return nil, false, err
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, small); err != nil {
		return nil, false, err
	}
	return b.Bytes(), false, nil
}
