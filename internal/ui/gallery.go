// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱、docs/spec/gallery.md、docs/spec/session-grouping.md、docs/spec/bugs/LOCAL-043_プレビューで画像を削除すると削除した画像が表示され前後の移動が画面の並びと違う.md
package ui

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/yuki-untitled/omnishot/internal/library"
)

type galleryRow struct {
	header bool
	group  library.Group
	items  []library.Item
}
type galleryView struct {
	widget.BaseWidget
	content      *fyne.Container
	header, grid *fyne.Container
	cards        []*imageCard
}

// 仕様: docs/spec/gallery.md — 仮想化された行もFyneの描画対象にする。
func (v *galleryView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(v.content)
}

// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — 元の130幅・12間隔の多列表示。
type galleryWidthLayout struct{ ui *App }

func (*galleryWidthLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 0) }
func (l *galleryWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	columns := max(1, int((size.Width-16+12)/(130+12)))
	if columns != l.ui.galleryColumns {
		l.ui.galleryColumns = columns
		l.ui.refreshGallery()
	}
	for _, object := range objects {
		object.Move(fyne.NewPos(0, 0))
		object.Resize(size)
	}
}

type cardGridLayout struct{ columns int }

func (l *cardGridLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(float32(l.columns*130+(l.columns-1)*12), 272)
}
func (l *cardGridLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	width := (size.Width - float32(l.columns-1)*12) / float32(l.columns)
	column := 0
	for _, object := range objects {
		if !object.Visible() {
			continue
		}
		object.Move(fyne.NewPos(float32(column)*(width+12), 0))
		object.Resize(fyne.NewSize(width, size.Height))
		column++
	}
}

func (u *App) buildGallery() {
	u.galleryColumns = 1
	u.gallery = widget.NewList(func() int { return len(u.rows) }, func() fyne.CanvasObject {
		header := container.NewStack()
		grid := container.New(&cardGridLayout{columns: u.galleryColumns})
		v := &galleryView{header: header, grid: grid}
		v.ExtendBaseWidget(v)
		for i := 0; i < u.galleryColumns; i++ {
			card := newImageCard(u)
			v.cards = append(v.cards, card)
			grid.Add(card)
		}
		v.content = container.New(layout.NewCustomPaddedLayout(4, 4, 8, 8), container.NewStack(header, grid))
		return v
	}, func(id widget.ListItemID, obj fyne.CanvasObject) {
		if id >= len(u.rows) {
			return
		}
		row := u.rows[id]
		v := obj.(*galleryView)
		if row.header {
			v.grid.Hide()
			for _, card := range v.cards {
				card.Hide()
			}
			v.header.Show()
			v.header.Objects = []fyne.CanvasObject{u.groupHeader(row.group)}
			v.header.Refresh()
		} else {
			v.header.Hide()
			v.grid.Show()
			v.grid.Layout = &cardGridLayout{columns: u.galleryColumns}
			for len(v.cards) < u.galleryColumns {
				card := newImageCard(u)
				v.cards = append(v.cards, card)
				v.grid.Add(card)
			}
			for i, card := range v.cards {
				if i < len(row.items) {
					card.Show()
					card.set(row.items[i])
				} else {
					card.Hide()
				}
			}
			v.grid.Refresh()
		}
	})
	u.gallery.HideSeparators = true
}

// All gallery callbacks and view state mutations run on the Fyne event goroutine.
func (u *App) refreshGallery() {
	if u.gallery == nil || u.filter == nil || u.sort == nil {
		return
	}
	groups := u.Store.Groups(u.filter.Selected, u.sort.Selected == "新しい順")
	u.rows = nil
	u.visible = nil
	for _, g := range groups {
		u.rows = append(u.rows, galleryRow{header: true, group: g})
		u.visible = append(u.visible, g.Items...)
		for i := 0; i < len(g.Items); i += u.galleryColumns {
			u.rows = append(u.rows, galleryRow{items: g.Items[i:min(i+u.galleryColumns, len(g.Items))]})
		}
	}
	existing := map[string]bool{}
	for _, g := range u.Store.Groups("すべて", false) {
		for _, item := range g.Items {
			existing[item.File] = true
		}
	}
	for file := range u.selected {
		if !existing[file] {
			delete(u.selected, file)
		}
	}
	for i, row := range u.rows {
		h := float32(280)
		if row.header {
			h = 48
		}
		u.gallery.SetItemHeight(i, h)
	}
	u.count.SetText(fmt.Sprintf("%d枚 / 選択%d枚", len(u.visible), len(u.selected)))
	u.gallery.Refresh()
	// 仕様: docs/spec/ui-theme.md#go版の画面調整 — 空状態と一括操作の可否。
	if u.empty != nil {
		if len(u.visible) == 0 {
			u.empty.Show()
			if len(existing) == 0 {
				u.emptyTitle.SetText("撮影した画像がここに並びます")
				u.emptyHint.SetText("USBで端末を接続し、手動撮影または自動撮影を始めてください。")
			} else {
				u.emptyTitle.SetText(u.filter.Selected + "の画像はありません")
				u.emptyHint.SetText("絞り込みを「すべて」にすると、ほかの画像を表示できます。")
			}
		} else {
			u.empty.Hide()
		}
	}
	if u.selectAll != nil {
		u.selectAll.Enable()
		if len(u.visible) == 0 {
			u.selectAll.Disable()
		}
		for _, button := range []*widget.Button{u.clearSelection, u.deleteSelection, u.saveSelection} {
			button.Enable()
			if len(u.selected) == 0 {
				button.Disable()
			}
		}
	}
	if u.preview != nil {
		u.preview.refresh()
	}
}
func (u *App) selectedFiles() []string {
	var files []string
	for _, g := range u.Store.Groups("すべて", u.sort.Selected == "新しい順") {
		for _, item := range g.Items {
			if u.selected[item.File] {
				files = append(files, item.File)
			}
		}
	}
	return files
}
func (u *App) groupHeader(g library.Group) *fyne.Container {
	files := make([]string, len(g.Items))
	all := true
	for i, item := range g.Items {
		files[i] = item.File
		all = all && u.selected[item.File]
	}
	title := g.Session.Label()
	var label fyne.CanvasObject = widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	if g.Session.ID != 0 {
		label = newNameLabel(title, u.hintLayer, func() {
			entry := widget.NewEntry()
			entry.SetText(g.Session.Name)
			entry.Validator = func(s string) error {
				if len([]rune(s)) > 50 {
					return fmt.Errorf("50文字以内で入力してください")
				}
				return nil
			}
			d := dialog.NewForm("セッション名", "保存", "キャンセル", []*widget.FormItem{widget.NewFormItem("名前", entry)}, func(ok bool) {
				if ok {
					u.Store.RenameSession(g.Session.ID, entry.Text)
					u.refreshGallery()
				}
			}, u.Window)
			d.Resize(fyne.NewSize(480, 180))
			d.Show()
		})
	}
	toggle := "全選択"
	if all {
		toggle = "選択解除"
	}
	zipTitle := g.Session.Name
	if zipTitle == "" {
		zipTitle = fmt.Sprintf("セッション%d", g.Session.ID)
	}
	if g.Session.ID == 0 {
		zipTitle = "未分類"
	}
	zipTitle = strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(zipTitle) + ".zip"
	info := fmt.Sprintf("%d枚", len(g.Items))
	if g.Session.ID != 0 {
		info = g.Session.Started.Format("2006-01-02 15:04:05") + " · " + info
	}
	actions := container.NewHBox(outlineAction(toggle, nil, colorFocus, func() {
		for _, f := range files {
			if all {
				delete(u.selected, f)
			} else {
				u.selected[f] = true
			}
		}
		u.refreshGallery()
	}), outlineAction("削除", theme.DeleteIcon(), colorFocus, func() { u.delete(files, nil) }), outlineAction("ZIP保存", theme.DownloadIcon(), colorFocus, func() { u.export(u.Store.SessionFiles(g.Session.ID), true, zipTitle) }))
	infoLabel := widget.NewLabel(info)
	infoLabel.Importance = widget.LowImportance
	return container.NewBorder(nil, nil, nil, actions, container.NewBorder(nil, nil, nil, infoLabel, label))
}
func (u *App) delete(files []string, after func(), parents ...fyne.Window) {
	parent := u.Window
	if len(parents) > 0 {
		parent = parents[0]
	}
	if len(files) == 0 {
		return
	}
	dialog.ShowConfirm("画像の削除", fmt.Sprintf("%d枚の画像を削除しますか？", len(files)), func(ok bool) {
		if !ok {
			return
		}
		u.Background(func() {
			err := u.Store.Delete(files)
			u.Do(func() {
				u.Error(err)
				if err == nil {
					for _, f := range files {
						delete(u.selected, f)
					}
					u.refreshGallery()
					if after != nil {
						after()
					}
				}
			})
		})
	}, parent)
}
func (u *App) export(files []string, numbered bool, name string) {
	if len(files) == 0 {
		return
	}
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			u.Error(err)
			return
		}
		if w == nil {
			return
		}
		u.Background(func() {
			err := u.Store.Export(w, files, numbered)
			closeErr := w.Close()
			if err == nil {
				err = closeErr
			}
			u.Do(func() { u.Error(err) })
		})
	}, u.Window)
	d.SetFileName(name)
	d.Show()
}
func (u *App) saveImage(item library.Item, parents ...fyne.Window) {
	parent := u.Window
	if len(parents) > 0 {
		parent = parents[0]
	}
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			u.Error(err)
			return
		}
		if w == nil {
			return
		}
		u.Background(func() {
			data, err := u.Store.Read(item.File)
			if err == nil {
				_, err = io.Copy(w, bytes.NewReader(data))
			}
			closeErr := w.Close()
			if err == nil {
				err = closeErr
			}
			u.Do(func() { u.Error(err) })
		})
	}, parent)
	d.SetFileName(library.ExportName(item))
	d.Show()
}
func (u *App) rename(item library.Item) {
	entry := widget.NewEntry()
	entry.SetText(item.Name)
	d := dialog.NewForm("表示名を編集", "保存", "キャンセル", []*widget.FormItem{widget.NewFormItem("名前", entry)}, func(ok bool) {
		if ok {
			u.Error(u.Store.Rename(item.File, entry.Text))
			u.refreshGallery()
		}
	}, u.Window)
	d.Resize(fyne.NewSize(520, 180))
	d.Show()
}

type imageCard struct {
	widget.BaseWidget
	ui       *App
	item     library.Item
	loaded   string
	serial   uint64
	image    *canvas.Image
	name     *nameLabel
	check    *widget.Check
	manual   fyne.CanvasObject
	handle   *dragHandle
	content  *fyne.Container
	border   *canvas.Rectangle
	updating bool
}

func newImageCard(u *App) *imageCard {
	c := &imageCard{ui: u}
	c.ExtendBaseWidget(c)
	u.cards[c] = true
	c.image = canvas.NewImageFromImage(image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	c.image.FillMode = canvas.ImageFillContain
	c.image.SetMinSize(fyne.NewSize(100, 220))
	c.check = widget.NewCheck("", func(on bool) {
		if c.updating {
			return
		}
		if on {
			u.selected[c.item.File] = true
		} else {
			delete(u.selected, c.item.File)
		}
		u.refreshGallery()
	})
	c.name = newNameLabel("", u.hintLayer, func() { u.rename(c.item) })
	badge := canvas.NewRectangle(rgb(colorInfo))
	badge.CornerRadius = 10
	badgeText := canvas.NewText("手動", rgb(colorOnAccent))
	badgeText.TextSize = 10
	c.manual = container.NewStack(badge, container.New(minLayout{fyne.NewSize(32, 24)}, container.NewCenter(badgeText)))
	c.handle = newDragHandle(c)
	c.border = canvas.NewRectangle(rgb(colorInput))
	c.border.CornerRadius = 8
	c.border.StrokeWidth = 1
	c.border.StrokeColor = rgb(colorBorder)
	bottom := container.NewBorder(nil, nil, nil, c.handle, c.name)
	// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 画像上の操作位置を共通の余白に揃える。
	check := container.NewThemeOverride(c.check, cardCheckTheme{Theme: u.App.Settings().Theme()})
	overlay := container.New(&cardOverlayLayout{}, c.manual, check)
	imageArea := container.NewStack(c.image, overlay)
	c.content = container.NewStack(c.border, inset(2, container.NewBorder(nil, bottom, nil, nil, imageArea)))
	return c
}
func (c *imageCard) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(c.content) }
func (c *imageCard) MinSize() fyne.Size                  { return fyne.NewSize(130, 272) }
func (c *imageCard) Tapped(*fyne.PointEvent)             { c.ui.openPreview(c.item.File) }

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 仮想化で隠れるカードの案内を閉じる。
func (c *imageCard) Hide() {
	c.name.hint.hide()
	c.handle.hint.hide()
	c.BaseWidget.Hide()
}
func (c *imageCard) set(item library.Item) {
	c.handle.hint.hide()
	c.item = item
	name := item.Name
	if name == "" {
		name = item.File
	}
	c.name.SetText(name)
	c.updating = true
	c.check.SetChecked(c.ui.selected[item.File])
	c.updating = false
	if item.Meta.Manual {
		c.manual.Show()
	} else {
		c.manual.Hide()
	}
	if item.Session == 0 {
		c.handle.Hide()
	} else {
		c.handle.Show()
	}
	c.refreshBorder()
	if c.loaded == item.File {
		return
	}
	c.loaded = item.File
	c.serial++
	serial := c.serial
	c.image.Image = image.NewNRGBA(image.Rect(0, 0, 1, 1))
	c.image.Refresh()
	c.ui.Background(func() {
		data, err := c.ui.Store.Read(item.File)
		if err != nil {
			return
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		thumb := thumbnail(img, 280, 440)
		c.ui.Do(func() {
			if c.serial == serial && c.item.File == item.File {
				c.image.Image = thumb
				c.image.Refresh()
			}
		})
	})
}

// 仕様: docs/spec/ui-theme.md#go版の画面調整
func (c *imageCard) refreshBorder() {
	c.border.StrokeWidth = 1
	c.border.StrokeColor = rgb(colorBorder)
	if c.ui.selected[c.item.File] {
		c.border.StrokeColor = rgb(colorAccent)
		c.border.StrokeWidth = 2
	}
	if c.ui.dragTarget == c.item.File {
		c.border.StrokeColor = rgb(colorInfo)
		c.border.StrokeWidth = 2
	}
	c.border.Refresh()
}
func thumbnail(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	scale := min(float64(maxW)/float64(b.Dx()), float64(maxH)/float64(b.Dy()), 1.0)
	w, h := max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out.Set(x, y, img.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h))
		}
	}
	return out
}

type dragHandle struct {
	widget.BaseWidget
	card *imageCard
	hint hoverHint
}

// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱
func newDragHandle(c *imageCard) *dragHandle {
	h := &dragHandle{card: c}
	h.ExtendBaseWidget(h)
	return h
}
func (h *dragHandle) CreateRenderer() fyne.WidgetRenderer {
	grip := container.New(&gripLayout{})
	for i := 0; i < 6; i++ {
		grip.Add(canvas.NewCircle(rgb(colorMuted)))
	}
	return widget.NewSimpleRenderer(grip)
}
func (h *dragHandle) Cursor() desktop.Cursor { return desktop.PointerCursor }
func (h *dragHandle) MouseIn(*desktop.MouseEvent) {
	h.hint.show(h, h.card.ui.hintLayer, "ドラッグして並べ替え", "")
}
func (h *dragHandle) MouseMoved(*desktop.MouseEvent) {}
func (h *dragHandle) MouseOut()                      { h.hint.hide() }
func (h *dragHandle) Hide()                          { h.hint.hide(); h.BaseWidget.Hide() }
func (h *dragHandle) Dragged(event *fyne.DragEvent) {
	h.hint.hide()
	u := h.card.ui
	u.dragSource = h.card.item.File
	u.dragTarget = ""
	for c := range u.cards {
		if c == h.card || !c.Visible() || c.item.Session != h.card.item.Session {
			continue
		}
		pos := u.App.Driver().AbsolutePositionForObject(c)
		size := c.Size()
		p := event.AbsolutePosition
		listPos := u.App.Driver().AbsolutePositionForObject(u.gallery)
		if p.Y < listPos.Y || p.Y > listPos.Y+u.gallery.Size().Height {
			continue
		}
		if p.X >= pos.X && p.X <= pos.X+size.Width && p.Y >= pos.Y && p.Y <= pos.Y+size.Height {
			u.dragTarget = c.item.File
		}
	}
	for c := range u.cards {
		c.refreshBorder()
	}
}
func (h *dragHandle) DragEnd() {
	u := h.card.ui
	if u.dragSource != "" && u.dragTarget != "" {
		u.Store.Move(u.dragSource, u.dragTarget, u.sort.Selected == "新しい順")
	}
	u.dragSource = ""
	u.dragTarget = ""
	u.refreshGallery()
}

var _ fyne.Draggable = (*dragHandle)(nil)
var _ fyne.Tappable = (*imageCard)(nil)

// nameLabel keeps long display/session names within their row while remaining clickable.
type nameLabel struct {
	widget.BaseWidget
	label     *widget.Label
	onTapped  func()
	hint      hoverHint
	hintLayer *fyne.Container
}

func newNameLabel(text string, hintLayer *fyne.Container, tapped func()) *nameLabel {
	n := &nameLabel{label: widget.NewLabel(text), onTapped: tapped, hintLayer: hintLayer}
	n.label.Truncation = fyne.TextTruncateEllipsis
	n.ExtendBaseWidget(n)
	return n
}
func (n *nameLabel) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(n.label) }
func (n *nameLabel) MinSize() fyne.Size                  { return fyne.NewSize(60, 32) }

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 再利用・編集時に古い名前を残さない。
func (n *nameLabel) SetText(text string)     { n.hint.hide(); n.label.SetText(text) }
func (n *nameLabel) Tapped(*fyne.PointEvent) { n.hint.hide(); n.onTapped() }
func (n *nameLabel) Cursor() desktop.Cursor  { return desktop.PointerCursor }
func (n *nameLabel) MouseIn(*desktop.MouseEvent) {
	n.hint.show(n, n.hintLayer, n.label.Text, "クリックして名前を編集")
}
func (n *nameLabel) MouseMoved(*desktop.MouseEvent) {}
func (n *nameLabel) MouseOut()                      { n.hint.hide() }
func (n *nameLabel) Hide()                          { n.hint.hide(); n.BaseWidget.Hide() }

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理
type cardOverlayLayout struct{}

func (*cardOverlayLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 0) }
func (*cardOverlayLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	objects[0].Move(fyne.NewPos(6, 10))
	objects[0].Resize(objects[0].MinSize())
	objects[1].Move(fyne.NewPos(size.Width-38, 6))
	objects[1].Resize(fyne.NewSize(32, 32))
}

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 28四方に6点のグリップを描く。
type gripLayout struct{}

func (*gripLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(28, 28) }
func (*gripLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for i, dot := range objects {
		dot.Resize(fyne.NewSize(3, 3))
		dot.Move(fyne.NewPos(size.Width/2-5+float32(i%2)*7, size.Height/2-8+float32(i/2)*6))
	}
}
