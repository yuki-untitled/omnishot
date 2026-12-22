// Windows icon generation preserves the source artwork and rounds every size.
// 仕様: docs/spec/windows-distribution.md#実現内容what
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// 仕様: docs/spec/windows-distribution.md#受入基準
func generate() error {
	source, err := os.ReadFile("myicon.icns")
	if err != nil {
		return err
	}
	if len(source) < 8 || string(source[:4]) != "icns" || int(binary.BigEndian.Uint32(source[4:8])) != len(source) {
		return fmt.Errorf("invalid ICNS header")
	}
	sizes := []int{16, 32, 64, 128, 256}
	sourceImages := make(map[int]image.Image)
	for offset := 8; offset < len(source); {
		if len(source)-offset < 8 {
			return fmt.Errorf("truncated ICNS chunk")
		}
		length := int(binary.BigEndian.Uint32(source[offset+4 : offset+8]))
		if length < 8 || length > len(source)-offset {
			return fmt.Errorf("invalid ICNS chunk length")
		}
		data := source[offset+8 : offset+length]
		if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			config, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				return err
			}
			for _, size := range sizes {
				if config.Width != size || config.Height != size {
					continue
				}
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					return err
				}
				sourceImages[size] = img
			}
		}
		offset += length
	}
	// Older ICNS files can store the smallest size as a legacy bitmap.
	if small, next := sourceImages[16], sourceImages[32]; small == nil && next != nil {
		scaled := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), next, next.Bounds(), draw.Src, nil)
		sourceImages[16] = scaled
	}
	images := make(map[int][]byte, len(sizes))
	for _, size := range sizes {
		img := sourceImages[size]
		if img == nil {
			return fmt.Errorf("missing %dpx icon", size)
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, rounded(img)); err != nil {
			return err
		}
		images[size] = encoded.Bytes()
	}
	header := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(header[2:4], 1)
	binary.LittleEndian.PutUint16(header[4:6], uint16(len(sizes)))
	offset := len(header)
	for i, size := range sizes {
		entry := header[6+16*i : 6+16*(i+1)]
		// ICO stores 256 pixels as zero in its one-byte dimension fields.
		entry[0], entry[1] = byte(size%256), byte(size%256)
		binary.LittleEndian.PutUint16(entry[4:6], 1)
		binary.LittleEndian.PutUint16(entry[6:8], 32)
		binary.LittleEndian.PutUint32(entry[8:12], uint32(len(images[size])))
		binary.LittleEndian.PutUint32(entry[12:16], uint32(offset))
		offset += len(images[size])
	}
	var output bytes.Buffer
	output.Write(header)
	for _, size := range sizes {
		output.Write(images[size])
	}
	return os.WriteFile("packaging/windows/OmniShot.ico", output.Bytes(), 0644)
}

// 仕様: docs/spec/windows-distribution.md#受入基準
// Match the Mac distribution's 22% radius, preserving RGB and existing alpha.
func rounded(source image.Image) image.Image {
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
