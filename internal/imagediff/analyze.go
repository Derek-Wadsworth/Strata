package imagediff

import (
	"fmt"
	"image"
	"math"
)

const (
	maxAnalysisSide = 640
	maxRegions      = 12
)

// Region is a clustered changed area in full-resolution coordinates.
type Region struct {
	ID      int     `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	AreaPct float64 `json:"areaPct"`
	Label   string  `json:"label"`
}

// Analysis is a pixel comparison between two images.
type Analysis struct {
	WidthA             int      `json:"widthA"`
	HeightA            int      `json:"heightA"`
	WidthB             int      `json:"widthB"`
	HeightB            int      `json:"heightB"`
	Width              int      `json:"width"`  // display / overlay space (max of sides when equal; else A)
	Height             int      `json:"height"`
	FormatA            string   `json:"formatA"`
	FormatB            string   `json:"formatB"`
	DimensionMismatch  bool     `json:"dimensionMismatch"`
	AnalysisWidth      int      `json:"analysisWidth"`
	AnalysisHeight     int      `json:"analysisHeight"`
	Scale              float64  `json:"scale"`
	Sensitivity        int      `json:"sensitivity"`
	Threshold          float64  `json:"threshold"`
	ChangedPixels      int      `json:"changedPixels"`
	PercentChanged     float64  `json:"percentChanged"`
	Regions            []Region `json:"regions"`
}

// Analyze compares two image payloads.
// sensitivity is 0–100 (higher = fewer / stronger changes). Defaults to 35 when out of range.
func Analyze(a, b []byte, sensitivity int) (Analysis, error) {
	if sensitivity < 0 || sensitivity > 100 {
		sensitivity = 35
	}
	da, err := Decode(a)
	if err != nil {
		return Analysis{}, fmt.Errorf("image A: %w", err)
	}
	db, err := Decode(b)
	if err != nil {
		return Analysis{}, fmt.Errorf("image B: %w", err)
	}

	out := Analysis{
		WidthA:            da.Width,
		HeightA:           da.Height,
		WidthB:            db.Width,
		HeightB:           db.Height,
		Width:             da.Width,
		Height:            da.Height,
		FormatA:           da.Format,
		FormatB:           db.Format,
		DimensionMismatch: da.Width != db.Width || da.Height != db.Height,
		Sensitivity:       sensitivity,
		Regions:           []Region{},
	}
	if out.DimensionMismatch {
		// Still report both sizes; skip pixel clustering — UI falls back to 2-up.
		return out, nil
	}

	w, h := da.Width, da.Height
	scale := 1.0
	if max(w, h) > maxAnalysisSide {
		scale = float64(maxAnalysisSide) / float64(max(w, h))
	}
	aw := max(1, int(math.Round(float64(w)*scale)))
	ah := max(1, int(math.Round(float64(h)*scale)))

	sa := resample(da.Image, aw, ah)
	sb := resample(db.Image, aw, ah)
	threshold := 8 + (float64(sensitivity)/100)*70

	mask := make([]byte, aw*ah)
	changed := 0
	for y := 0; y < ah; y++ {
		for x := 0; x < aw; x++ {
			i := (y*aw + x) * 4
			if colorDist(sa.Pix[i:i+3], sb.Pix[i:i+3]) >= threshold {
				mask[y*aw+x] = 1
				changed++
			}
		}
	}

	regions := findRegions(mask, aw, ah, scale)
	regions = mergeOverlaps(regions)
	sortByAreaDesc(regions)
	if len(regions) > maxRegions {
		regions = regions[:maxRegions]
	}

	total := float64(aw * ah)
	out.AnalysisWidth = aw
	out.AnalysisHeight = ah
	out.Scale = scale
	out.Threshold = threshold
	out.ChangedPixels = changed
	if total > 0 {
		out.PercentChanged = (float64(changed) / total) * 100
	}
	out.Regions = make([]Region, 0, len(regions))
	fullPixels := float64(w * h)
	for i, r := range regions {
		areaPct := 0.0
		if fullPixels > 0 {
			areaPct = (r.area / fullPixels) * 100
		}
		out.Regions = append(out.Regions, Region{
			ID:      i + 1,
			X:       r.x,
			Y:       r.y,
			W:       r.w,
			H:       r.h,
			AreaPct: areaPct,
			Label:   regionLabel(r, aw, ah, scale),
		})
	}
	return out, nil
}

func colorDist(a, b []uint8) float64 {
	dr := float64(int(a[0]) - int(b[0]))
	dg := float64(int(a[1]) - int(b[1]))
	db := float64(int(a[2]) - int(b[2]))
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func resample(src *image.NRGBA, w, h int) *image.NRGBA {
	sb := src.Bounds()
	if sb.Dx() == w && sb.Dy() == h {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := sb.Min.Y + y*sb.Dy()/h
		for x := 0; x < w; x++ {
			sx := sb.Min.X + x*sb.Dx()/w
			si := src.PixOffset(sx, sy)
			di := dst.PixOffset(x, y)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

type rawRegion struct {
	x, y, w, h float64
	area       float64
}

func findRegions(mask []byte, w, h int, scale float64) []rawRegion {
	visited := make([]byte, len(mask))
	minArea := max(12, (w*h)*8/10000)
	var regions []rawRegion

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			start := y*w + x
			if mask[start] == 0 || visited[start] != 0 {
				continue
			}
			minX, maxX, minY, maxY := x, x, y, y
			area := 0
			queue := []int{start}
			visited[start] = 1
			for len(queue) > 0 {
				p := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				px := p % w
				py := p / w
				area++
				if px < minX {
					minX = px
				}
				if px > maxX {
					maxX = px
				}
				if py < minY {
					minY = py
				}
				if py > maxY {
					maxY = py
				}
				for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := px+d[0], py+d[1]
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					ni := ny*w + nx
					if mask[ni] == 0 || visited[ni] != 0 {
						continue
					}
					visited[ni] = 1
					queue = append(queue, ni)
				}
			}
			if area < minArea {
				continue
			}
			const pad = 2
			rx0 := float64(max(0, minX-pad)) / scale
			ry0 := float64(max(0, minY-pad)) / scale
			rx1 := float64(min(w, maxX+1+pad)) / scale
			ry1 := float64(min(h, maxY+1+pad)) / scale
			regions = append(regions, rawRegion{
				x:    rx0,
				y:    ry0,
				w:    rx1 - rx0,
				h:    ry1 - ry0,
				area: float64(area) / (scale * scale),
			})
		}
	}
	return regions
}

func mergeOverlaps(regions []rawRegion) []rawRegion {
	out := append([]rawRegion(nil), regions...)
	merged := true
	for merged {
		merged = false
		for i := 0; i < len(out); i++ {
			for j := i + 1; j < len(out); j++ {
				if overlapRatio(out[i], out[j]) <= 0.25 {
					continue
				}
				a, b := out[i], out[j]
				x1 := math.Min(a.x, b.x)
				y1 := math.Min(a.y, b.y)
				x2 := math.Max(a.x+a.w, b.x+b.w)
				y2 := math.Max(a.y+a.h, b.y+b.h)
				out[i] = rawRegion{x: x1, y: y1, w: x2 - x1, h: y2 - y1, area: a.area + b.area}
				out = append(out[:j], out[j+1:]...)
				merged = true
				break
			}
			if merged {
				break
			}
		}
	}
	return out
}

func overlapRatio(a, b rawRegion) float64 {
	x1 := math.Max(a.x, b.x)
	y1 := math.Max(a.y, b.y)
	x2 := math.Min(a.x+a.w, b.x+b.w)
	y2 := math.Min(a.y+a.h, b.y+b.h)
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	inter := (x2 - x1) * (y2 - y1)
	smaller := math.Min(a.w*a.h, b.w*b.h)
	if smaller <= 0 {
		return 0
	}
	return inter / smaller
}

func sortByAreaDesc(regions []rawRegion) {
	for i := 0; i < len(regions); i++ {
		for j := i + 1; j < len(regions); j++ {
			if regions[j].area > regions[i].area {
				regions[i], regions[j] = regions[j], regions[i]
			}
		}
	}
}

func regionLabel(r rawRegion, aw, ah int, scale float64) string {
	cx := ((r.x+r.w/2)*scale)/float64(aw)
	cy := ((r.y+r.h/2)*scale)/float64(ah)
	horiz := "center"
	if cx < 0.33 {
		horiz = "left"
	} else if cx > 0.66 {
		horiz = "right"
	}
	vert := "middle"
	if cy < 0.33 {
		vert = "top"
	} else if cy > 0.66 {
		vert = "bottom"
	}
	if vert == "middle" && horiz == "center" {
		return "Center region"
	}
	return fmt.Sprintf("%s-%s region", capitalize(vert), horiz)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'a' && b[0] <= 'z' {
		b[0] -= 'a' - 'A'
	}
	return string(b)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
