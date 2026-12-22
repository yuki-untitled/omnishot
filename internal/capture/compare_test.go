// 仕様: docs/spec/screenshot-capture.md、docs/spec/bugs/LOCAL-019_動的モードで操作を止めてから撮影までが遅く連続した操作で撮り漏れる.md
package capture

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"testing"
)

func solid(w, h int, shade uint8) image.Image {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	return img
}
func TestComparisonDetectsChangeAndRebases(t *testing.T) {
	var c comparison
	a, b := solid(8, 8, 0), solid(8, 8, 255)
	if changed, comparable := c.changed(a, false); changed || comparable {
		t.Fatal("first frame must establish baseline")
	}
	if changed, comparable := c.changed(a, false); changed || !comparable {
		t.Fatal("identical frame changed")
	}
	if changed, comparable := c.changed(b, false); !changed || !comparable {
		t.Fatal("screen transition not detected")
	}
	if changed, comparable := c.changed(b, false); changed || !comparable {
		t.Fatal("stationary frame changed")
	}
	c.baseline(a)
	if changed, comparable := c.changed(b, false); !changed || !comparable {
		t.Fatal("first transition after capture was lost")
	}
	if changed, comparable := c.changed(solid(12, 8, 255), false); changed || comparable {
		t.Fatal("rotation must establish a new baseline")
	}
}
func TestComparisonMedianRejectsIsolatedNoise(t *testing.T) {
	var c comparison
	a := image.NewGray(image.Rect(0, 0, 16, 16))
	c.baseline(a)
	a.SetGray(6, 6, color.Gray{Y: 255})
	if changed, _ := c.changed(a, false); changed {
		t.Fatal("isolated noise triggered a transition")
	}
}
func TestStaticHistoryIsClearedAfterCapture(t *testing.T) {
	var c comparison
	a, b := solid(8, 8, 0), solid(8, 8, 255)
	c.changed(a, true)
	if changed, _ := c.changed(b, true); !changed {
		t.Fatal("transition not detected")
	}
	c.baseline(b)
	if changed, _ := c.changed(b, true); changed {
		t.Fatal("old score survived capture")
	}
}

// 仕様: docs/spec/screenshot-capture.md#受入基準 — サイズ変更で以前の判定履歴を破棄する。
func TestComparisonResizeClearsStaticHistory(t *testing.T) {
	var c comparison
	c.changed(solid(8, 8, 0), true)
	c.changed(solid(8, 8, 255), true)
	c.changed(solid(12, 8, 255), true)
	if changed, comparable := c.changed(solid(12, 8, 255), true); changed || !comparable {
		t.Fatal("old score survived rotation")
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
// Hiding the concrete type forces the original area-weighted conversion.
type genericComparisonImage struct{ image.Image }

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
func comparisonImage(img image.Image) []byte {
	var c comparison
	c.prepare(img)
	return c.compared
}

func TestComparisonImageMatchesGeneric(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))
	for _, size := range []image.Point{{2, 2}, {4, 6}, {16, 8}, {31, 17}, {32, 18}, {1, 1}, {1, 6}, {8, 1}, {720, 1612}, {1612, 720}} {
		for _, transparent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/transparent=%t", size.X, size.Y, transparent), func(t *testing.T) {
				// A subimage exercises nonzero origin, an offset Pix slice, and padded stride.
				parent := image.NewNRGBA(image.Rect(-5, -7, size.X+8, size.Y+9))
				rng.Read(parent.Pix)
				if !transparent {
					for i := 3; i < len(parent.Pix); i += 4 {
						parent.Pix[i] = 255
					}
				}
				img := parent.SubImage(image.Rect(-2, -3, size.X-2, size.Y-3)).(*image.NRGBA)
				if got, want := comparisonImage(img), comparisonImage(genericComparisonImage{img}); !bytes.Equal(got, want) {
					t.Fatal("comparison pixels differ from original conversion")
				}
			})
		}
	}
	// Other image types keep the generic path.
	rect := image.Rect(3, 5, 19, 17)
	n := image.NewNRGBA(rect)
	rng.Read(n.Pix)
	rgba := image.NewRGBA(rect)
	draw.Draw(rgba, rect, n, rect.Min, draw.Src)
	gray := image.NewGray(rect)
	rng.Read(gray.Pix)
	for _, img := range []image.Image{rgba, gray} {
		if got, want := comparisonImage(img), comparisonImage(genericComparisonImage{img}); !bytes.Equal(got, want) {
			t.Fatalf("%T comparison differs", img)
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
func TestComparisonYCbCrMatchesGeneric(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))
	for _, ratio := range []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410,
	} {
		parent := image.NewYCbCr(image.Rect(1, 2, 44, 59), ratio)
		rng.Read(parent.Y)
		rng.Read(parent.Cb)
		rng.Read(parent.Cr)
		for _, rect := range []image.Rectangle{image.Rect(3, 5, 5, 7), image.Rect(3, 5, 39, 57), image.Rect(3, 5, 38, 58)} {
			img := parent.SubImage(rect)
			var got, want comparison
			got.prepare(img)
			want.prepare(genericComparisonImage{img})
			if !bytes.Equal(got.grayscale, want.grayscale) || !bytes.Equal(got.compared, want.compared) {
				t.Fatalf("comparison differs for %s, bounds %s", ratio, rect)
			}
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
func BenchmarkComparisonYCbCr(b *testing.B) {
	img := image.NewYCbCr(image.Rect(0, 0, 750, 1334), image.YCbCrSubsampleRatio420)
	rng := rand.New(rand.NewSource(12345))
	rng.Read(img.Y)
	rng.Read(img.Cb)
	rng.Read(img.Cr)
	for _, generic := range []bool{false, true} {
		var input image.Image = img
		if generic {
			input = genericComparisonImage{img}
		}
		b.Run(fmt.Sprintf("generic=%t", generic), func(b *testing.B) {
			var c comparison
			c.baseline(input)
			c.changed(input, false)
			b.ReportAllocs()
			for b.Loop() {
				c.changed(input, false)
			}
		})
	}
}

// 仕様: docs/spec/screenshot-capture.md#比較処理の性能と互換性
func BenchmarkComparisonImage(b *testing.B) {
	for _, noise := range []bool{false, true} {
		img := image.NewNRGBA(image.Rect(0, 0, 720, 1612))
		rng := rand.New(rand.NewSource(12345))
		rng.Read(img.Pix)
		for y := 0; y < 1612; y++ {
			for x := 0; x < 720; x++ {
				i := y*img.Stride + x*4
				if !noise {
					for c := 0; c < 3; c++ {
						img.Pix[i+c] = byte((x/36 + y/80 + c*3) % 8 * 30)
					}
				}
				img.Pix[i+3] = 255
			}
		}
		for _, generic := range []bool{false, true} {
			var input image.Image = img
			if generic {
				input = genericComparisonImage{img}
			}
			b.Run(fmt.Sprintf("noise=%t/generic=%t", noise, generic), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					comparisonImage(input)
				}
			})
			b.Run(fmt.Sprintf("noise=%t/generic=%t/continuous", noise, generic), func(b *testing.B) {
				var c comparison
				c.baseline(input)
				c.changed(input, false)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					c.changed(input, false)
				}
			})
		}
	}
}

// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
func TestRebaseComparedMatchesSavedFrame(t *testing.T) {
	var reused, original comparison
	for _, img := range []image.Image{solid(8, 8, 0), solid(8, 8, 1), solid(8, 8, 255), solid(12, 8, 100)} {
		reused.changed(img, true)
		original.changed(img, true)
		reused.rebaseCompared()
		original.baseline(img)
		if !bytes.Equal(reused.pixels, original.pixels) || reused.size != original.size || len(reused.history) != 0 {
			t.Fatal("saved comparison baseline changed")
		}
	}
}
