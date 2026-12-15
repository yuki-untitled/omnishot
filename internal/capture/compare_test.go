// 仕様: docs/spec/screenshot-capture.md、docs/spec/bugs/LOCAL-019_動的モードで操作を止めてから撮影までが遅く連続した操作で撮り漏れる.md
package capture

import (
	"image"
	"image/color"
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
