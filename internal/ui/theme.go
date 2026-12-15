// 仕様: docs/spec/ui-theme.md、docs/spec/go-native-migration.md#go版の画面条件
package ui

import (
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// 仕様: docs/spec/ui-theme.md#配色 — 画面と部品の色をここで共有する。
const (
	colorPage     uint32 = 0x050d16
	colorPanel    uint32 = 0x0a1b2b
	colorPanelTop uint32 = 0x0d2438
	colorInput    uint32 = 0x0f2638
	colorBorder   uint32 = 0x17384f
	colorFocus    uint32 = 0x24506c
	colorText     uint32 = 0xd6e9f2
	colorMuted    uint32 = 0x7f9fb3
	colorAccent   uint32 = 0x22d3ee
	colorTeal     uint32 = 0x2dd4bf
	colorInfo     uint32 = 0x38bdf8
	colorDanger   uint32 = 0xd93a4c
	colorOnAccent uint32 = 0x03202b
	colorWhite    uint32 = 0xffffff
	colorLog      uint32 = 0x020a10
)

type oceanTheme struct {
	fyne.Theme
	font     fyne.Resource
	boldFont fyne.Resource
}

// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ — OS内の標準と太字を組にして使う。
func NewTheme() fyne.Theme {
	t := &oceanTheme{Theme: theme.DarkTheme()}
	var paths [][2]string
	if runtime.GOOS == "darwin" {
		paths = [][2]string{{"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc", "/System/Library/Fonts/ヒラギノ角ゴシック W6.ttc"}, {"/System/Library/Fonts/Hiragino Sans GB.ttc", ""}}
	} else {
		root := os.Getenv("WINDIR")
		paths = [][2]string{{filepath.Join(root, "Fonts", "YuGothM.ttc"), filepath.Join(root, "Fonts", "YuGothB.ttc")}, {filepath.Join(root, "Fonts", "meiryo.ttc"), filepath.Join(root, "Fonts", "meiryob.ttc")}, {filepath.Join(root, "Fonts", "msgothic.ttc"), ""}}
	}
	for _, pair := range paths {
		if t.font = loadOSFont(pair[0]); t.font != nil {
			t.boldFont = loadOSFont(pair[1])
			break
		}
	}
	return t
}

// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ — OSフォントを読み、外部取得・再配布はしない。
func loadOSFont(path string) fyne.Resource {
	if path == "" {
		return nil
	}
	if data, err := os.ReadFile(path); err == nil {
		// Fyne expects one SFNT face, rather than a font collection.
		if face := singleFont(data); face != nil {
			return fyne.NewStaticResource(filepath.Base(path)+".ttf", face)
		}
	}
	return nil
}
func rgb(v uint32) color.Color {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}
func (t *oceanTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnSuccess:
		return rgb(colorOnAccent)
	case theme.ColorNameForegroundOnError:
		return rgb(colorWhite)
	case theme.ColorNameBackground:
		return rgb(colorPage)
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return rgb(colorPanel)
	case theme.ColorNameInputBackground, theme.ColorNameButton, theme.ColorNameDisabledButton:
		return rgb(colorInput)
	case theme.ColorNameForeground:
		return rgb(colorText)
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder:
		return rgb(colorMuted)
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return rgb(colorAccent)
	case theme.ColorNameSelection:
		return rgb(colorFocus)
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return rgb(colorBorder)
	case theme.ColorNameError:
		return rgb(colorDanger)
	case theme.ColorNameSuccess:
		return rgb(colorTeal)
	}
	return t.Theme.Color(name, variant)
}

// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ
func (t *oceanTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		return t.Theme.Font(style)
	}
	if t.font != nil {
		if style.Bold && t.boldFont != nil {
			return t.boldFont
		}
		return t.font
	}
	return t.Theme.Font(style)
}

// 仕様: docs/spec/ui-theme.md#go版の画面調整 — 主要・保存・危険操作の配色を共有する。
type buttonTheme struct {
	fyne.Theme
	tone    uint32
	outline bool
}

func (t buttonTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNamePrimary {
		if t.outline {
			return rgb(colorPanel)
		}
		return rgb(t.tone)
	}
	if name == theme.ColorNameForegroundOnPrimary {
		if t.outline {
			return rgb(colorText)
		}
		if t.tone == colorDanger {
			return rgb(colorWhite)
		}
		return rgb(colorOnAccent)
	}
	return t.Theme.Color(name, variant)
}

// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ — ログにだけ文字サイズと余白を適用する。
type logTheme struct {
	fyne.Theme
}

func (t logTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameForeground {
		return rgb(colorTeal)
	}
	return t.Theme.Color(name, variant)
}

func (t logTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameText:
		return 12
	case theme.SizeNameInnerPadding:
		return 1
	case theme.SizeNamePadding, theme.SizeNameLineSpacing:
		return 0
	}
	return t.Theme.Size(name)
}

func toneButton(button *widget.Button, tone uint32) fyne.CanvasObject {
	button.Importance = widget.HighImportance
	return container.NewThemeOverride(button, buttonTheme{Theme: fyne.CurrentApp().Settings().Theme(), tone: tone})
}

func actionButton(text string, icon fyne.Resource, tone uint32, tapped func()) fyne.CanvasObject {
	return toneButton(widget.NewButtonWithIcon(text, icon, tapped), tone)
}

// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — 補助操作は細い色枠で示す。
func outlineButton(button *widget.Button, tone uint32) fyne.CanvasObject {
	button.Importance = widget.HighImportance
	border := canvas.NewRectangle(color.Transparent)
	border.CornerRadius = 6
	border.StrokeWidth = 1
	border.StrokeColor = rgb(tone)
	scoped := container.NewThemeOverride(button, buttonTheme{Theme: fyne.CurrentApp().Settings().Theme(), tone: tone, outline: true})
	return container.NewStack(scoped, border)
}
func outlineAction(text string, icon fyne.Resource, tone uint32, tapped func()) fyne.CanvasObject {
	return outlineButton(widget.NewButtonWithIcon(text, icon, tapped), tone)
}

func inset(amount float32, object fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(amount, amount, amount, amount), object)
}

func surface(object fyne.CanvasObject, fill uint32, padding float32) *fyne.Container {
	background := canvas.NewRectangle(rgb(fill))
	background.CornerRadius = 8
	background.StrokeWidth = 1
	background.StrokeColor = rgb(colorBorder)
	return container.NewStack(background, inset(padding, object))
}

// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — Python版と同じ上部の固定枠。
func headerSurface(object fyne.CanvasObject) *fyne.Container {
	gradient := canvas.NewVerticalGradient(rgb(colorPanelTop), rgb(colorPanel))
	border := canvas.NewRectangle(color.Transparent)
	border.StrokeWidth = 1
	border.StrokeColor = rgb(colorBorder)
	return container.NewStack(gradient, border, inset(8, object))
}

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — 正常時だけ入力欄のチェックを省く。
type inputTheme struct{ fyne.Theme }

func (t inputTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	if name == theme.IconNameConfirm {
		return fyne.NewStaticResource("empty-validation.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"></svg>`))
	}
	return t.Theme.Icon(name)
}

// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — カードの選択領域を32四方に揃える。
type cardCheckTheme struct{ fyne.Theme }

func (t cardCheckTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameInlineIcon {
		return 20
	}
	if name == theme.SizeNameInnerPadding {
		return 6
	}
	return t.Theme.Size(name)
}

func secondaryLabel(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Importance = widget.LowImportance
	label.Truncation = fyne.TextTruncateEllipsis
	return label
}
func (t *oceanTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		return 13
	}
	return t.Theme.Size(name)
}

type minLayout struct{ size fyne.Size }

// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — 端末と更新を左、撮影操作を右へ寄せる。
type captureActionsLayout struct{}

func (captureActionsLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	a, b, c := objects[0].MinSize(), objects[1].MinSize(), objects[2].MinSize()
	return fyne.NewSize(a.Width+b.Width+c.Width+40, max(a.Height, b.Height, c.Height))
}
func (captureActionsLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	refresh, actions := objects[1].MinSize(), objects[2].MinSize()
	deviceWidth := min(max(240, size.Width/3), size.Width-refresh.Width-actions.Width-40)
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(fyne.NewSize(deviceWidth, size.Height))
	objects[1].Move(fyne.NewPos(deviceWidth+10, size.Height-refresh.Height))
	objects[1].Resize(refresh)
	objects[2].Move(fyne.NewPos(size.Width-actions.Width, size.Height-actions.Height))
	objects[2].Resize(actions)
}

func (l minLayout) MinSize(_ []fyne.CanvasObject) fyne.Size { return l.size }
func (l minLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

// singleFont exposes the first collection face as an independent SFNT resource.
// Table offsets remain absolute by moving the collection behind a new directory.
func singleFont(data []byte) []byte {
	if len(data) < 12 {
		return nil
	}
	if string(data[:4]) != "ttcf" {
		return data
	}
	be := binary.BigEndian
	if len(data) < 16 || be.Uint32(data[8:12]) == 0 {
		return nil
	}
	start := uint64(be.Uint32(data[12:16]))
	if start+12 > uint64(len(data)) {
		return nil
	}
	count := int(be.Uint16(data[start+4 : start+6]))
	size := 12 + count*16
	if start+uint64(size) > uint64(len(data)) || uint64(len(data))+uint64(size) > 1<<32-1 {
		return nil
	}
	out := make([]byte, size+len(data))
	copy(out[:size], data[start:start+uint64(size)])
	copy(out[size:], data)
	head := -1
	for i := 0; i < count; i++ {
		entry := out[12+i*16 : 28+i*16]
		offset, length := uint64(be.Uint32(entry[8:12])), uint64(be.Uint32(entry[12:16]))
		if offset+length > uint64(len(data)) {
			return nil
		}
		be.PutUint32(entry[8:12], uint32(offset)+uint32(size))
		if string(entry[:4]) == "head" && length >= 12 {
			head = int(offset) + size
		}
	}
	if head >= 0 {
		be.PutUint32(out[head+8:head+12], 0)
		var sum uint32
		for i := 0; i < len(out); i += 4 {
			var word [4]byte
			copy(word[:], out[i:min(i+4, len(out))])
			sum += be.Uint32(word[:])
		}
		be.PutUint32(out[head+8:head+12], 0xB1B0AFBA-sum)
	}
	return out
}

// 仕様: docs/spec/ui-theme.md#go版の画面調整 — 英数字を等幅、日本語をOSフォントで表示する。
func logSegments(text string) []widget.RichTextSegment {
	var segments []widget.RichTextSegment
	var runes []rune
	mono := true
	flush := func() {
		if len(runes) == 0 {
			return
		}
		style := widget.RichTextStyleInline
		style.TextStyle.Monospace = mono
		segments = append(segments, &widget.TextSegment{Text: string(runes), Style: style})
		runes = nil
	}
	for _, r := range text {
		next := r < 128
		if next != mono {
			flush()
			mono = next
		}
		runes = append(runes, r)
	}
	flush()
	return segments
}
