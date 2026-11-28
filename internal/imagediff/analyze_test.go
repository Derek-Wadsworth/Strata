package imagediff

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solid(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestAnalyzeIdentical(t *testing.T) {
	img := solid(80, 60, color.NRGBA{R: 40, G: 80, B: 120, A: 255})
	data := encodePNG(t, img)
	a, err := Analyze(data, data, 35)
	if err != nil {
		t.Fatal(err)
	}
	if a.DimensionMismatch {
		t.Fatal("unexpected dimension mismatch")
	}
	if a.PercentChanged > 0.01 || len(a.Regions) != 0 {
		t.Fatalf("identical images reported change: %+v", a)
	}
}

func TestAnalyzeKnownRegion(t *testing.T) {
	base := solid(100, 80, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
	changed := solid(100, 80, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
	// Bright square in top-left.
	for y := 5; y < 25; y++ {
		for x := 5; x < 25; x++ {
			changed.SetNRGBA(x, y, color.NRGBA{R: 255, G: 200, B: 0, A: 255})
		}
	}
	a, err := Analyze(encodePNG(t, base), encodePNG(t, changed), 20)
	if err != nil {
		t.Fatal(err)
	}
	if a.PercentChanged < 1 || a.PercentChanged > 15 {
		t.Fatalf("percentChanged = %.2f, want roughly 5%%", a.PercentChanged)
	}
	if len(a.Regions) < 1 {
		t.Fatalf("expected at least one region, got %+v", a.Regions)
	}
	r := a.Regions[0]
	if r.X > 30 || r.Y > 30 {
		t.Fatalf("region not near top-left: %+v", r)
	}
	if r.Label == "" {
		t.Fatal("missing label")
	}
}

func TestAnalyzeDimensionMismatch(t *testing.T) {
	a := encodePNG(t, solid(40, 30, color.NRGBA{R: 1, G: 2, B: 3, A: 255}))
	b := encodePNG(t, solid(50, 30, color.NRGBA{R: 1, G: 2, B: 3, A: 255}))
	res, err := Analyze(a, b, 35)
	if err != nil {
		t.Fatal(err)
	}
	if !res.DimensionMismatch {
		t.Fatal("expected dimension mismatch")
	}
	if len(res.Regions) != 0 {
		t.Fatalf("regions should be empty on mismatch: %+v", res.Regions)
	}
	if res.WidthA != 40 || res.WidthB != 50 {
		t.Fatalf("sizes = %dx%d vs %dx%d", res.WidthA, res.HeightA, res.WidthB, res.HeightB)
	}
}

func TestCacheHit(t *testing.T) {
	c := NewCache(8)
	img := solid(32, 32, color.NRGBA{R: 9, G: 9, B: 9, A: 255})
	data := encodePNG(t, img)
	first, err := Analyze(data, data, 35)
	if err != nil {
		t.Fatal(err)
	}
	c.Put("aaa", "bbb", 35, first)
	got, ok := c.Get("aaa", "bbb", 35)
	if !ok {
		t.Fatal("cache miss")
	}
	if got.PercentChanged != first.PercentChanged {
		t.Fatalf("cached = %+v", got)
	}
	if _, ok := c.Get("aaa", "bbb", 50); ok {
		t.Fatal("different sensitivity should miss")
	}
}

func TestDecodePNG(t *testing.T) {
	data := encodePNG(t, solid(16, 8, color.NRGBA{R: 255, A: 255}))
	d, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.Width != 16 || d.Height != 8 || d.Format != "png" {
		t.Fatalf("decoded = %+v", d)
	}
}
