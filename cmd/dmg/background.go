// 仕様: docs/spec/mac-distribution.md#期待する動作what
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	windowWidth   = 680
	windowHeight  = 440
	appX          = 180
	applicationsX = 500
	iconsY        = 226
	retinaScale   = 2
)

// 仕様: docs/spec/mac-distribution.md#受入基準
// TIFF preserves a 2x raster at 144 dpi so Finder uses point-sized geometry.
func makeBackground(dir string) (string, error) {
	japanese, err := japaneseFont()
	if err != nil {
		return "", err
	}
	brand, err := opentype.Parse(gomedium.TTF)
	if err != nil {
		return "", err
	}
	const contentHeight = windowHeight - 28 // Finder title bar.
	img := image.NewRGBA(image.Rect(0, 0, windowWidth*retinaScale, contentHeight*retinaScale))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			// A restrained aqua glow fades to white around the icon row.
			dx, dy := float64(x)/retinaScale-340, float64(y)/retinaScale-200
			glow := math.Exp(-(dx*dx/100000 + dy*dy/35000))
			img.SetRGBA(x, y, color.RGBA{uint8(255 - 10*glow), uint8(255 - 5*glow), uint8(255 - 3*glow), 255})
		}
	}
	navy := color.RGBA{22, 44, 61, 255}
	muted := color.RGBA{91, 111, 123, 255}
	for _, line := range []struct {
		text           string
		face           *opentype.Font
		size, baseline float64
		ink            color.RGBA
	}{
		{"OmniShot", brand, 34, 65, navy},
		{"Applicationsへドラッグしてインストール", japanese, 16, 102, navy},
		{"コピーが完了したら、このディスクを取り出してください。", japanese, 12, 362, muted},
		{"アプリケーションフォルダからOmniShotを起動できます。", japanese, 12, 384, muted},
	} {
		if err := centeredText(img, line.text, line.face, line.size, line.baseline, line.ink); err != nil {
			return "", err
		}
	}
	// Rounded shaft and chevron, centred between the actual Finder icons.
	teal := color.RGBA{27, 146, 155, 255}
	stroke(img, 312, iconsY, 368, iconsY, 3, teal)
	stroke(img, 355, iconsY-13, 368, iconsY, 3, teal)
	stroke(img, 355, iconsY+13, 368, iconsY, 3, teal)
	stroke(img, 112, 336, 568, 336, 0.5, color.RGBA{221, 231, 233, 255})
	pngPath := filepath.Join(dir, "background.png")
	f, err := os.Create(pngPath)
	if err != nil {
		return "", err
	}
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	tiffPath := filepath.Join(dir, "background.tiff")
	if err := run("sips", "-s", "format", "tiff", "-s", "dpiWidth", "144", "-s", "dpiHeight", "144", pngPath, "--out", tiffPath); err != nil {
		return "", err
	}
	return tiffPath, nil
}

// 仕様: docs/spec/mac-distribution.md#期待する動作what
// Use the macOS Japanese font at build time; no font file is redistributed.
func japaneseFont() (*opentype.Font, error) {
	paths, err := filepath.Glob("/System/Library/Fonts/*W3.ttc")
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		collection, err := opentype.ParseCollection(data)
		if err != nil {
			return nil, err
		}
		return collection.Font(0)
	}
	return nil, fmt.Errorf("macOS Japanese W3 font not found")
}

// 仕様: docs/spec/mac-distribution.md#期待する動作what
func centeredText(img *image.RGBA, text string, source *opentype.Font, size, baseline float64, ink color.RGBA) error {
	face, err := opentype.NewFace(source, &opentype.FaceOptions{Size: size, DPI: 72 * retinaScale, Hinting: font.HintingNone})
	if err != nil {
		return err
	}
	defer face.Close()
	d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: face}
	d.Dot = fixed.Point26_6{X: (fixed.I(img.Bounds().Dx()) - d.MeasureString(text)) / 2, Y: fixed.Int26_6(baseline * retinaScale * 64)}
	d.DrawString(text)
	return nil
}

// 仕様: docs/spec/mac-distribution.md#期待する動作what
func stroke(img *image.RGBA, x1, y1, x2, y2, width float64, ink color.RGBA) {
	x1 *= retinaScale
	y1 *= retinaScale
	x2 *= retinaScale
	y2 *= retinaScale
	radius := width * retinaScale / 2
	for y := int(math.Min(y1, y2) - radius - 1); y <= int(math.Max(y1, y2)+radius+1); y++ {
		for x := int(math.Min(x1, x2) - radius - 1); x <= int(math.Max(x1, x2)+radius+1); x++ {
			t := ((float64(x)-x1)*(x2-x1) + (float64(y)-y1)*(y2-y1)) / ((x2-x1)*(x2-x1) + (y2-y1)*(y2-y1))
			t = math.Max(0, math.Min(1, t))
			distance := math.Hypot(float64(x)-x1-t*(x2-x1), float64(y)-y1-t*(y2-y1))
			alpha := math.Max(0, math.Min(1, radius+0.5-distance))
			previous := img.RGBAAt(x, y)
			img.SetRGBA(x, y, color.RGBA{
				uint8(float64(previous.R)*(1-alpha) + float64(ink.R)*alpha),
				uint8(float64(previous.G)*(1-alpha) + float64(ink.G)*alpha),
				uint8(float64(previous.B)*(1-alpha) + float64(ink.B)*alpha), 255,
			})
		}
	}
}
