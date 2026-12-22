// 仕様: docs/spec/screenshot-capture.md、docs/spec/bugs/LOCAL-019_動的モードで操作を止めてから撮影までが遅く連続した操作で撮り漏れる.md
package capture

import (
	"image"
	"math"
	"slices"
	"sort"
)

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
type comparison struct {
	pixels          []byte
	compared        []byte
	grayscale       []byte
	comparedPending bool
	size            image.Point
	history         []float64
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
func (c *comparison) prepare(img image.Image) {
	bounds := img.Bounds()
	w, h := max(1, bounds.Dx()/2), max(1, bounds.Dy()/2)
	// Area-weighted half-size grayscale, followed by a 3x3 median with replicated edges.
	small := slices.Grow(c.grayscale[:0], w*h)[:w*h]
	out := slices.Grow(c.compared[:0], w*h)[:w*h]
	c.grayscale, c.compared = small, out
	c.comparedPending = true
	evenSize := bounds.Dx() == 2*w && bounds.Dy() == 2*h
	nrgba, isNRGBA := img.(*image.NRGBA)
	ycbcr, isYCbCr := img.(*image.YCbCr)
	switch {
	case evenSize && isNRGBA && nrgba.Opaque():
		opaqueHalfGray(nrgba, small, w, h)
	case evenSize && isYCbCr:
		ycbcrHalfGray(ycbcr, small, w, h)
	default:
		areaHalfGray(img, small, w, h)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v [9]int
			k := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					v[k] = int(small[min(h-1, max(0, y+dy))*w+min(w-1, max(0, x+dx))])
					k++
				}
			}
			sort.Ints(v[:])
			out[y*w+x] = byte(v[4])
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
// Only opaque, even-sized NRGBA images use integer 2x2 averaging.
// Pix starts at Rect.Min, including for subimages with a larger stride.
func opaqueHalfGray(img *image.NRGBA, small []byte, w, h int) {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := 0
			for dy := 0; dy < 2; dy++ {
				i := (2*y+dy)*img.Stride + 8*x
				for dx := 0; dx < 2; dx++ {
					p := img.Pix[i+4*dx:]
					sum += (int(p[0])*4899 + int(p[1])*9617 + int(p[2])*1868 + 8192) >> 14
				}
			}
			small[y*w+x] = byte((sum + 2) / 4)
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
// Even dimensions give all four input pixels equal area. RGBA64At preserves
// the RGB conversion of At().RGBA() without allocating a color interface.
func ycbcrHalfGray(img *image.YCbCr, small []byte, w, h int) {
	origin := img.Rect.Min
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := 0
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					p := img.RGBA64At(origin.X+2*x+dx, origin.Y+2*y+dy)
					sum += (int(p.R>>8)*4899 + int(p.G>>8)*9617 + int(p.B>>8)*1868 + 8192) >> 14
				}
			}
			small[y*w+x] = byte((sum + 2) / 4)
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
// Preserve area weighting and premultiplied color conversion for other images.
func areaHalfGray(img image.Image, small []byte, w, h int) {
	bounds := img.Bounds()
	for y := 0; y < h; y++ {
		y0, y1 := float64(y*bounds.Dy())/float64(h), float64((y+1)*bounds.Dy())/float64(h)
		for x := 0; x < w; x++ {
			x0, x1 := float64(x*bounds.Dx())/float64(w), float64((x+1)*bounds.Dx())/float64(w)
			sum, weight := 0.0, 0.0
			for sy := int(y0); sy < int(math.Ceil(y1)); sy++ {
				for sx := int(x0); sx < int(math.Ceil(x1)); sx++ {
					r, g, b, _ := img.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					gray := (int(r>>8)*4899 + int(g>>8)*9617 + int(b>>8)*1868 + 8192) >> 14
					a := (math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))) * (math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy)))
					sum += float64(gray) * a
					weight += a
				}
			}
			small[y*w+x] = byte(math.Round(sum / weight))
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
// Dynamic capture saves exactly the frame just compared, including filtered noise.
func (c *comparison) rebaseCompared() {
	if c.comparedPending {
		c.promoteCompared()
	}
	c.history = nil
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
// Swap buffers so the next comparison cannot overwrite the baseline.
func (c *comparison) promoteCompared() {
	c.pixels, c.compared = c.compared, c.pixels
	c.comparedPending = false
}

// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
func (c *comparison) baseline(img image.Image) {
	c.prepare(img)
	c.promoteCompared()
	c.size = img.Bounds().Size()
	c.history = nil
}

// 仕様: docs/spec/screenshot-capture.md#受入基準 — 比較基準の画像は静止確認に含めない。
func (c *comparison) changed(img image.Image, movingAverage bool) (changed, comparable bool) {
	c.prepare(img)
	p := c.compared
	if len(c.pixels) == 0 || img.Bounds().Size() != c.size {
		c.promoteCompared()
		c.size = img.Bounds().Size()
		c.history = nil
		return false, false
	}
	score := 0.0
	for i, v := range p {
		score += math.Abs(float64(v) - float64(c.pixels[i]))
	}
	score /= float64(len(p))
	if movingAverage {
		c.history = append(c.history, score)
		if len(c.history) > 3 {
			c.history = c.history[1:]
		}
		score = 0
		for _, v := range c.history {
			score += v
		}
		score /= float64(len(c.history))
	}
	if score > 0.25 {
		c.promoteCompared()
		return true, true
	}
	return false, true
}
