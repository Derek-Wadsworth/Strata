package imagediff

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const maxDecodePixels = 40_000_000 // ~40MP safety cap

// Decoded is a decoded raster plus format metadata.
type Decoded struct {
	Image  *image.NRGBA
	Width  int
	Height int
	Format string
}

// Decode reads image bytes into an NRGBA bitmap.
func Decode(data []byte) (Decoded, error) {
	if len(data) == 0 {
		return Decoded{}, fmt.Errorf("empty image data")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Decoded{}, fmt.Errorf("decode config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Decoded{}, fmt.Errorf("invalid dimensions %dx%d", cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return Decoded{}, fmt.Errorf("image too large: %dx%d", cfg.Width, cfg.Height)
	}
	img, format2, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Decoded{}, fmt.Errorf("decode: %w", err)
	}
	if format == "" {
		format = format2
	}
	nrgba := toNRGBA(img)
	b := nrgba.Bounds()
	return Decoded{
		Image:  nrgba,
		Width:  b.Dx(),
		Height: b.Dy(),
		Format: format,
	}, nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min.Eq(image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
