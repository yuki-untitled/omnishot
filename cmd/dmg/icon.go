// 仕様: docs/spec/mac-distribution.md#受入基準
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/leaanthony/dmg/icns"
)

// 仕様: docs/spec/mac-distribution.md#受入基準
// Work on a distribution copy so changing an icon never invalidates the source bundle.
func prepareRoundedApp(app, stage string) (string, string, error) {
	copyPath := filepath.Join(stage, "OmniShot.app")
	if err := run("ditto", app, copyPath); err != nil {
		return "", "", err
	}
	iconPath := filepath.Join(copyPath, "Contents", "Resources", "OmniShot.icns")
	pngPath := filepath.Join(stage, "icon.png")
	if err := run("sips", "-s", "format", "png", iconPath, "--out", pngPath); err != nil {
		return "", "", err
	}
	f, err := os.Open(pngPath)
	if err != nil {
		return "", "", err
	}
	source, err := png.Decode(f)
	f.Close()
	if err != nil {
		return "", "", err
	}
	data, err := icns.IcnsFromImage(roundIcon(source))
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(iconPath, data, 0644); err != nil {
		return "", "", err
	}
	if err := run("codesign", "--force", "--sign", "-", "--timestamp=none", copyPath); err != nil {
		return "", "", err
	}
	if err := run("codesign", "--verify", "--deep", "--strict", copyPath); err != nil {
		return "", "", err
	}
	return copyPath, iconPath, nil
}

// 仕様: docs/spec/mac-distribution.md#受入基準
// Clip the image to a rounded rectangle with a 22% corner radius and antialiased edges.
func roundIcon(source image.Image) image.Image {
	bounds := source.Bounds()
	result := image.NewNRGBA(bounds)
	radius := float64(min(bounds.Dx(), bounds.Dy())) * 0.22
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			px, py := float64(x-bounds.Min.X)+0.5, float64(y-bounds.Min.Y)+0.5
			cx := math.Max(radius, math.Min(float64(bounds.Dx())-radius, px))
			cy := math.Max(radius, math.Min(float64(bounds.Dy())-radius, py))
			coverage := math.Max(0, math.Min(1, radius+0.5-math.Hypot(px-cx, py-cy)))
			pixel := color.NRGBAModel.Convert(source.At(x, y)).(color.NRGBA)
			pixel.A = uint8(math.Round(float64(pixel.A) * coverage))
			result.SetNRGBA(x, y, pixel)
		}
	}
	return result
}
