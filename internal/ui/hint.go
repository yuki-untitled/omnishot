// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理
package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// hoverHint keeps a non-interactive, wrapped hint beside its owner inside the canvas.
type hoverHint struct {
	canvas fyne.Canvas
	view   *fyne.Container
	layer  *fyne.Container
}

func (h *hoverHint) show(owner fyne.CanvasObject, layer *fyne.Container, text, help string) {
	h.hide()
	if layer == nil {
		return
	}
	h.layer = layer
	app := fyne.CurrentApp()
	h.canvas = app.Driver().CanvasForObject(owner)
	if h.canvas == nil {
		return
	}
	width := min(float32(440), h.canvas.Size().Width-32)
	label := widget.NewLabel(wrapHintText(text, width-32))
	content := container.NewVBox(label)
	if help != "" {
		note := secondaryLabel(help)
		content.Add(note)
	}
	h.view = surface(content, colorPanel, 8)
	h.view.Resize(fyne.NewSize(width, h.view.MinSize().Height))
	if h.view.Size().Height > h.canvas.Size().Height-32 {
		h.view = surface(container.NewVScroll(content), colorPanel, 8)
		h.view.Resize(fyne.NewSize(width, h.canvas.Size().Height-32))
	}
	pos := app.Driver().AbsolutePositionForObject(owner)
	x := max(float32(8), min(pos.X, h.canvas.Size().Width-width-8))
	y := pos.Y + owner.Size().Height + 4
	if y+h.view.Size().Height > h.canvas.Size().Height-8 {
		y = max(float32(8), pos.Y-h.view.Size().Height-4)
	}
	h.view.Move(fyne.NewPos(x, y))
	// A normal content layer keeps hover hints from capturing clicks or mouse movement.
	h.layer.Add(h.view)
}

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 全角・連続文字も表示幅で折り返す。
func wrapHintText(text string, width float32) string {
	var lines []string
	line := ""
	for _, r := range text {
		if r == '\n' {
			lines = append(lines, line)
			line = ""
			continue
		}
		next := line + string(r)
		if line != "" && fyne.MeasureText(next, 13, fyne.TextStyle{}).Width > width {
			lines = append(lines, line)
			line = string(r)
		} else {
			line = next
		}
	}
	return strings.Join(append(lines, line), "\n")
}

func (h *hoverHint) hide() {
	if h.view != nil {
		h.layer.Remove(h.view)
		h.view = nil
	}
}
