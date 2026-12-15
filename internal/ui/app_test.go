// 仕様: docs/spec/ui-theme.md#go版の画面調整、docs/spec/go-native-migration.md#go版の画面条件
package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"github.com/yuki-untitled/omnishot/internal/capture"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
)

// Software rendering checks layout without opening windows or accessing devices.
func TestGalleryStatesAndLayout(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	app.Settings().SetTheme(NewTheme())
	store, err := library.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u := &App{App: app, Window: app.NewWindow("OmniShot"), Manager: &device.Manager{}, Store: store, ctx: ctx, cancel: cancel, selected: map[string]bool{}, cards: map[*imageCard]bool{}}
	u.Engine = capture.New(u.Manager, store, func(string) {}, func() {})
	// Disable asynchronous thumbnails in this layout-only fixture.
	u.closed.Store(true)
	u.build()
	// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ — 日本語と英数字を含む3行を描画する。
	u.logs = []string{"15:04:05  OmniShotを起動しました", "15:04:06  端末の接続を確認してください", "15:04:07  iOS / Android の撮影準備を確認しています"}
	u.logList.Refresh()
	if !u.empty.Visible() || !u.selectAll.Disabled() || !u.deleteSelection.Disabled() || !u.saveSelection.Disabled() {
		t.Fatal("empty gallery actions")
	}
	for _, size := range []fyne.Size{fyne.NewSize(940, 600), fyne.NewSize(1280, 860)} {
		u.Window.Resize(size)
		snapshot(t, u, fmt.Sprintf("empty-%d", int(size.Width)))
		checkLayout(t, u, size)
	}
	screen := image.NewNRGBA(image.Rect(0, 0, 180, 320))
	draw.Draw(screen, screen.Bounds(), image.NewUniform(color.NRGBA{R: 240, G: 245, B: 250, A: 255}), image.Point{}, draw.Src)
	for i := 0; i < 5; i++ {
		draw.Draw(screen, image.Rect(16, 40+i*46, 164, 72+i*46), image.NewUniform(color.NRGBA{R: 30, G: uint8(120 + i*15), B: 180, A: 255}), image.Point{}, draw.Src)
	}
	session := store.Begin()
	for i := 0; i < 14; i++ {
		item, err := store.Save(screen, "画面", library.Metadata{OS: "iOS", Manual: i%2 == 0}, session)
		if err != nil {
			t.Fatal(err)
		}
		if i == 13 {
			u.selected[item.File] = true
		}
	}
	u.refreshGallery()
	if u.empty.Visible() || u.deleteSelection.Disabled() || u.saveSelection.Disabled() {
		t.Fatal("populated gallery actions")
	}
	for _, size := range []fyne.Size{fyne.NewSize(940, 600), fyne.NewSize(1280, 860)} {
		u.Window.Resize(size)
		checkLayout(t, u, size)
		// Resizing may create additional virtual rows; fill their thumbnails too.
		for card := range u.cards {
			card.image.Image = screen
			card.image.Refresh()
		}
		// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — 列数変更でも画像順と選択を保つ。
		index := 0
		for _, row := range u.rows {
			for _, item := range row.items {
				if index >= len(u.visible) || item.File != u.visible[index].File {
					t.Fatal("resizing changed image order")
				}
				index++
			}
		}
		if index != 14 || len(u.selectedFiles()) != 1 {
			t.Fatal("resizing lost images or selection")
		}
		expectedColumns := 6
		if size.Width == 1280 {
			expectedColumns = 8
		}
		if u.galleryColumns != expectedColumns {
			t.Fatalf("wrong gallery columns at %v: %d", size, u.galleryColumns)
		}
		rendered := u.Window.Canvas().Capture()
		pixels := 0
		for y := int(u.App.Driver().AbsolutePositionForObject(u.gallery).Y); y < rendered.Bounds().Dy(); y++ {
			for x := 0; x < rendered.Bounds().Dx(); x++ {
				r, g, b, _ := rendered.At(x, y).RGBA()
				if r == 30*257 && g == 120*257 && b == 180*257 {
					pixels++
				}
			}
		}
		if pixels < 100 {
			t.Fatal("gallery fixture images were not rendered")
		}
		snapshot(t, u, fmt.Sprintf("gallery-%d", int(size.Width)))
		// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 折りたたみで選択と履歴を保つ。
		height := u.gallery.Size().Height
		test.Tap(u.logToggle)
		checkLayout(t, u, size)
		if u.logPanel.Visible() || u.gallery.Size().Height < height+64 || len(u.selectedFiles()) != 1 || len(u.logs) != 3 {
			t.Fatal("hiding logs lost space, selection, or history")
		}
		snapshot(t, u, fmt.Sprintf("gallery-logs-hidden-%d", int(size.Width)))
		test.Tap(u.logToggle)
		checkLayout(t, u, size)
		if !u.logPanel.Visible() || u.gallery.Size().Height != height || len(u.logs) != 3 {
			t.Fatal("showing logs did not restore the layout and history")
		}
	}
	// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 全名の案内と再利用時の破棄。
	hintChecked := false
	for card := range u.cards {
		pos := app.Driver().AbsolutePositionForObject(card)
		if !card.Visible() || pos.Y < 400 || pos.Y+card.Size().Height > u.Window.Canvas().Size().Height {
			continue
		}
		original := card.name.label.Text
		fullName := strings.Repeat("長い日本語の画像名_", 12) + ".png"
		card.name.SetText(fullName)
		if strings.ReplaceAll(wrapHintText(fullName, 408), "\n", "") != fullName {
			t.Fatal("wrapping lost characters from the full name")
		}
		card.name.MouseIn(nil)
		if card.name.hint.view == nil {
			t.Fatal("full name hint was not shown")
		}
		view := card.name.hint.view
		_ = u.Window.Canvas().Capture()
		p, s := view.Position(), view.Size()
		if p.X < 0 || p.Y < 0 || p.X+s.Width > u.Window.Canvas().Size().Width || p.Y+s.Height > u.Window.Canvas().Size().Height {
			t.Fatal("full name hint escaped the canvas")
		}
		snapshot(t, u, "gallery-full-name")
		card.name.SetText(original)
		if card.name.hint.view != nil || len(u.hintLayer.Objects) != 0 {
			t.Fatal("reused name retained an old hint")
		}
		card.handle.MouseIn(nil)
		if card.handle.hint.view == nil {
			t.Fatal("drag instruction was not shown")
		}
		card.handle.MouseOut()
		if len(u.hintLayer.Objects) != 0 {
			t.Fatal("drag instruction remained after mouse out")
		}
		hintChecked = true
		break
	}
	if !hintChecked {
		t.Fatal("no visible card available to check hints")
	}
	u.openPreview(u.visible[0].File)
	u.preview.image.Image = screen
	u.preview.image.Refresh()
	writeSnapshot(t, u.preview.window, "preview")
	u.preview.window.Close()
	u.Help(0)
	writeSnapshot(t, u.helpWindow, "help")
	u.helpWindow.Close()
	card := newImageCard(u)
	card.item.File = u.selectedFiles()[0]
	card.refreshBorder()
	if card.border.StrokeColor != rgb(colorAccent) {
		t.Fatal("selected card lost outline")
	}
	u.dragTarget = card.item.File
	card.refreshBorder()
	if card.border.StrokeColor != rgb(colorInfo) {
		t.Fatal("drag target lost outline")
	}
	u.filter.SetSelected("Android")
	if !u.empty.Visible() || u.emptyTitle.Text != "Androidの画像はありません" || !u.selectAll.Disabled() {
		t.Fatal("filtered empty state")
	}
	// Hidden selections remain available for export and delete.
	if u.saveSelection.Disabled() {
		t.Fatal("filter discarded selection")
	}
}

func checkLayout(t *testing.T, u *App, size fyne.Size) {
	t.Helper()
	// Capture forces pending software layouts before measuring.
	_ = u.Window.Canvas().Capture()
	if u.gallery.Size().Height < 180 {
		t.Fatalf("gallery too short at %v: %v", size, u.gallery.Size())
	}
	objects := []fyne.CanvasObject{u.deviceSelect, u.refresh, u.manual, u.start, u.stop, u.selectAll, u.saveSelection, u.filter, u.sort}
	for _, object := range objects {
		p := u.App.Driver().AbsolutePositionForObject(object)
		s := object.Size()
		if s.Width < object.MinSize().Width || p.X < 0 || p.X+s.Width > size.Width || p.Y+s.Height > size.Height {
			t.Fatalf("control outside usable area at %v: %T %v %v min %v", size, object, p, s, object.MinSize())
		}
	}
}
func snapshot(t *testing.T, u *App, name string) {
	t.Helper()
	writeSnapshot(t, u.Window, name)
}
func writeSnapshot(t *testing.T, window fyne.Window, name string) {
	t.Helper()
	dir := os.Getenv("OMNISHOT_UI_SNAPSHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, window.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}
