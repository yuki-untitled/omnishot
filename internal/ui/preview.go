// 仕様: docs/spec/ui-theme.md#go版の画面調整、docs/spec/capture-metadata.md、docs/spec/bugs/LOCAL-043_プレビューで画像を削除すると削除した画像が表示され前後の移動が画面の並びと違う.md
package ui

import (
	"bytes"
	"fmt"
	"image"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/yuki-untitled/omnishot/internal/library"
)

type preview struct {
	ui                 *App
	window             fyne.Window
	file               string
	loaded             string
	index              int
	serial             uint64
	image              *canvas.Image
	title, info, count *widget.Label
	previous, next     *widget.Button
	item               library.Item
}

func (u *App) openPreview(file string) {
	if u.preview != nil {
		u.preview.file = file
		u.preview.refresh()
		u.preview.window.Show()
		u.preview.window.RequestFocus()
		return
	}
	p := &preview{ui: u, file: file, window: u.App.NewWindow("OmniShot · プレビュー")}
	u.preview = p
	p.image = canvas.NewImageFromImage(image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	p.image.FillMode = canvas.ImageFillContain
	p.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.title.Truncation = fyne.TextTruncateEllipsis
	p.info = secondaryLabel("")
	p.info.Truncation = fyne.TextTruncateOff
	p.info.Wrapping = fyne.TextWrapWord
	p.count = widget.NewLabel("0 / 0")
	move := func(delta int) {
		if len(u.visible) == 0 {
			return
		}
		p.index = min(len(u.visible)-1, max(0, p.index+delta))
		p.file = u.visible[p.index].File
		p.refresh()
	}
	p.previous = widget.NewButton("← 前", func() { move(-1) })
	p.next = widget.NewButton("次 →", func() { move(1) })
	bottom := container.NewVBox(surface(p.info, colorPanel, 6), container.NewHBox(p.previous, p.count, p.next, layout.NewSpacer(), outlineAction("PNG保存", theme.DownloadIcon(), colorFocus, func() { u.saveImage(p.item, p.window) }), outlineAction("削除", theme.DeleteIcon(), colorFocus, func() { u.delete([]string{p.file}, nil, p.window) }), widget.NewButton("閉じる", func() { p.window.Close() })))
	p.window.SetContent(inset(12, container.NewBorder(p.title, bottom, nil, nil, p.image)))
	p.window.Resize(fyne.NewSize(800, 780))
	p.window.Canvas().SetOnTypedKey(func(event *fyne.KeyEvent) {
		switch event.Name {
		case fyne.KeyLeft:
			move(-1)
		case fyne.KeyRight:
			move(1)
		case fyne.KeyEscape:
			p.window.Close()
		}
	})
	p.window.SetOnClosed(func() {
		if u.preview == p {
			u.preview = nil
		}
	})
	p.refresh()
	p.window.Show()
}
func (p *preview) refresh() {
	items := p.ui.visible
	if len(items) == 0 {
		p.window.Close()
		return
	}
	index := -1
	for i, item := range items {
		if item.File == p.file {
			index = i
			break
		}
	}
	if index < 0 {
		index = min(p.index, len(items)-1)
	}
	p.index = index
	p.item = items[index]
	p.file = p.item.File
	p.title.SetText(library.ExportName(p.item))
	p.count.SetText(fmt.Sprintf("%d / %d", index+1, len(items)))
	p.previous.Enable()
	p.next.Enable()
	if index == 0 {
		p.previous.Disable()
	}
	if index == len(items)-1 {
		p.next.Disable()
	}
	m := p.item.Meta
	name, version := m.DeviceName, m.OSVersion
	if name == "" {
		name = "不明"
	}
	if version == "" {
		version = "不明"
	}
	kind := "自動"
	if m.Manual {
		kind = "手動"
	}
	p.info.SetText(fmt.Sprintf("日時: %s\n端末: %s · %s %s · %d×%d · %s撮影", m.CapturedAt, name, m.OS, version, m.Width, m.Height, kind))
	p.window.Content().Refresh()
	if p.loaded == p.file {
		return
	}
	p.loaded = p.file
	p.image.Image = image.NewNRGBA(image.Rect(0, 0, 1, 1))
	p.image.Refresh()
	p.serial++
	serial := p.serial
	file := p.file
	p.ui.Background(func() {
		data, err := p.ui.Store.Read(file)
		if err != nil {
			return
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		p.ui.Do(func() {
			if p.ui.preview == p && p.serial == serial {
				p.image.Image = img
				p.image.Refresh()
			}
		})
	})
}
