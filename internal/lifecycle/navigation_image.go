package lifecycle

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
)

// Only the two navigation glyphs are embedded, never user screenshots or chats.
//
//go:embed navigation_assets/*.png
var navigationAssets embed.FS

type navigationMatch struct {
	Point image.Point
	Score float64
	Size  int
}
type glyphMask struct {
	size       int
	bits       []bool
	foreground []int
	probes     []int
}

func pixelDifferent(img *image.RGBA, x, y int, bg [3]int) bool {
	i := img.PixOffset(x, y)
	return absInt(int(img.Pix[i])-bg[0]) > 42 || absInt(int(img.Pix[i+1])-bg[1]) > 42 || absInt(int(img.Pix[i+2])-bg[2]) > 42
}
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func patchBackground(img *image.RGBA, x, y, n int) [3]int {
	var bg [3]int
	for _, p := range []image.Point{{x, y}, {x + n - 1, y}, {x, y + n - 1}, {x + n - 1, y + n - 1}} {
		i := img.PixOffset(p.X, p.Y)
		for c := 0; c < 3; c++ {
			bg[c] += int(img.Pix[i+c])
		}
	}
	for c := range bg {
		bg[c] /= 4
	}
	return bg
}
func makeGlyphMask(src *image.RGBA, size int) glyphMask {
	m := glyphMask{size: size, bits: make([]bool, size*size)}
	b := src.Bounds()
	bg := patchBackground(src, b.Min.X, b.Min.Y, b.Dx())
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			idx := y*size + x
			m.bits[idx] = pixelDifferent(src, b.Min.X+x*b.Dx()/size, b.Min.Y+y*b.Dy()/size, bg)
			if m.bits[idx] {
				m.foreground = append(m.foreground, idx)
			}
		}
	}
	for i := 0; i < 12 && len(m.foreground) > 0; i++ {
		m.probes = append(m.probes, m.foreground[i*len(m.foreground)/12])
	}
	return m
}

// Search both position and scale, using foreground shape rather than icon colour.
// Ambiguous or low-confidence matches are rejected instead of guessing a click.
func matchNavigationGlyph(src image.Image, kind string, region image.Rectangle) (navigationMatch, error) {
	data, err := navigationAssets.ReadFile("navigation_assets/" + kind + ".png")
	if err != nil {
		return navigationMatch{}, err
	}
	icon, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return navigationMatch{}, err
	}
	glyph := image.NewRGBA(icon.Bounds())
	draw.Draw(glyph, glyph.Bounds(), icon, icon.Bounds().Min, draw.Src)
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	region = region.Intersect(img.Bounds())
	var best, second navigationMatch
	for size := 18; size <= 56; size++ {
		m := makeGlyphMask(glyph, size)
		for y := region.Min.Y; y+size <= region.Max.Y; y += 2 {
			for x := region.Min.X; x+size <= region.Max.X; x += 2 {
				bg := patchBackground(img, x, y, size)
				hits := 0
				for _, idx := range m.probes {
					if pixelDifferent(img, x+idx%size, y+idx/size, bg) {
						hits++
					}
				}
				if hits < 10 {
					continue
				}
				tp, fp, fn := 0, 0, 0
				for idx, expected := range m.bits {
					actual := pixelDifferent(img, x+idx%size, y+idx/size, bg)
					if expected && actual {
						tp++
					} else if expected {
						fn++
					} else if actual {
						fp++
					}
				}
				score := float64(2*tp) / float64(2*tp+fp+fn)
				if score < 0.82 {
					continue
				}
				candidate := navigationMatch{Point: image.Pt(x+size/2, y+size/2), Score: score, Size: size}
				near := func(a, b navigationMatch) bool {
					return math.Hypot(float64(a.Point.X-b.Point.X), float64(a.Point.Y-b.Point.Y)) < float64(size)
				}
				if score > best.Score {
					if best.Score > 0 && !near(candidate, best) {
						second = best
					}
					best = candidate
				} else if !near(candidate, best) && score > second.Score {
					second = candidate
				}
			}
		}
	}
	if best.Score < 0.88 || second.Score > best.Score-0.06 {
		return navigationMatch{}, fmt.Errorf("%s icon not identified unambiguously (best=%.2f second=%.2f)", kind, best.Score, second.Score)
	}
	return best, nil
}
