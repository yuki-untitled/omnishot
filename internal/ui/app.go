// 仕様: docs/spec/go-native-migration.md、docs/spec/device-selection.md、docs/spec/screenshot-capture.md
package ui

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/yuki-untitled/omnishot/assets"
	"github.com/yuki-untitled/omnishot/internal/capture"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"github.com/yuki-untitled/omnishot/internal/update"
)

type App struct {
	App                                                       fyne.App
	Window                                                    fyne.Window
	Engine                                                    *capture.Engine
	Store                                                     *library.Store
	Manager                                                   *device.Manager
	ctx                                                       context.Context
	cancel                                                    context.CancelFunc
	workers                                                   sync.WaitGroup
	closed                                                    atomic.Bool
	pending                                                   atomic.Bool
	logMu                                                     sync.Mutex
	logs                                                      []string
	logList                                                   *widget.List
	logPanel                                                  *fyne.Container
	logToggle                                                 *widget.Button
	hintLayer                                                 *fyne.Container
	devices                                                   []device.Device
	deviceSelect                                              *widget.Select
	refresh, start, stop, manual                              *widget.Button
	status                                                    *canvas.Text
	statusDot                                                 *canvas.Circle
	count                                                     *widget.Label
	selectAll, clearSelection, deleteSelection, saveSelection *widget.Button
	empty                                                     *fyne.Container
	emptyTitle, emptyHint                                     *widget.Label
	filter, sort                                              *widget.Select
	selected                                                  map[string]bool
	gallery                                                   *widget.List
	galleryColumns                                            int
	rows                                                      []galleryRow
	visible                                                   []library.Item
	cards                                                     map[*imageCard]bool
	dragSource, dragTarget                                    string
	preview                                                   *preview
	setupWindow, helpWindow                                   fyne.Window
	refreshing, busy, starting                                bool
	notification                                              *fyne.Container
}

func New(app fyne.App, window fyne.Window, m *device.Manager, s *library.Store) *App {
	ctx, cancel := context.WithCancel(context.Background())
	u := &App{App: app, Window: window, Manager: m, Store: s, ctx: ctx, cancel: cancel, selected: map[string]bool{}, cards: map[*imageCard]bool{}}
	u.Engine = capture.New(m, s, u.Log, u.ScheduleRefresh)
	u.Engine.Failed = func(err error) { u.Do(func() { u.captureError(err) }) }
	s.Warning = func(err error) { u.Log("撮影情報の保存に失敗しました: " + err.Error()) }
	m.Log = u.Log
	u.build()
	u.Log("OmniShotを起動しました")
	u.RefreshDevices()
	return u
}
func (u *App) Background(fn func()) {
	if u.closed.Load() {
		return
	}
	u.workers.Add(1)
	go func() { defer u.workers.Done(); fn() }()
}
func (u *App) Do(fn func()) {
	if u.closed.Load() {
		return
	}
	fyne.Do(func() {
		if !u.closed.Load() {
			fn()
		}
	})
}
func (u *App) Log(message string) {
	u.logMu.Lock()
	u.logs = append(u.logs, time.Now().Format("15:04:05")+"  "+message)
	if len(u.logs) > 100 {
		u.logs = u.logs[len(u.logs)-100:]
	}
	u.logMu.Unlock()
	u.Do(func() { u.logList.Refresh(); u.logList.ScrollToBottom() })
}
func (u *App) ScheduleRefresh() {
	if u.pending.Swap(true) {
		return
	}
	u.Do(func() { u.pending.Store(false); u.refreshGallery(); u.controls() })
}
func (u *App) Error(err error) {
	if err != nil {
		dialog.ShowError(err, u.Window)
	}
}
func (u *App) selectedID() string {
	for _, d := range u.devices {
		if d.Label() == u.deviceSelect.Selected {
			return d.ID
		}
	}
	return ""
}
func (u *App) controls() {
	running := u.Engine.Running()
	enabled := !u.refreshing && !u.busy && !u.starting && len(u.devices) > 0
	set := func(w fyne.Disableable, on bool) {
		if on {
			w.Enable()
		} else {
			w.Disable()
		}
	}
	set(u.deviceSelect, !running && !u.busy && !u.starting && !u.refreshing)
	set(u.refresh, !running && !u.busy && !u.starting && !u.refreshing)
	set(u.start, enabled && !running)
	set(u.stop, running)
	set(u.manual, enabled)
	text := "停止中"
	if u.starting {
		text = "接続中…"
	} else if u.busy {
		text = "手動撮影中…"
	} else if running {
		text = "撮影中"
	}
	if u.refreshing {
		text = "端末を確認中…"
	}
	tone := colorMuted
	if running || u.starting {
		tone = colorAccent
	}
	if u.busy {
		tone = colorInfo
	}
	u.status.Text = text
	u.status.Color = rgb(tone)
	u.status.Refresh()
	u.statusDot.FillColor = rgb(tone)
	u.statusDot.Refresh()
}
func (u *App) RefreshDevices() {
	if u.refreshing || u.Engine.Running() || u.closed.Load() {
		return
	}
	previous := u.selectedID()
	u.refreshing = true
	u.controls()
	u.Background(func() {
		devices := u.Manager.List(u.ctx)
		u.Do(func() {
			u.devices = devices
			options := []string{}
			selected := ""
			for _, d := range devices {
				options = append(options, d.Label())
				if d.ID == previous {
					selected = d.Label()
				}
			}
			if len(devices) == 1 {
				selected = devices[0].Label()
			}
			u.deviceSelect.Options = options
			u.deviceSelect.ClearSelected()
			u.deviceSelect.PlaceHolder = "撮影する端末を選択"
			if len(devices) == 0 {
				u.deviceSelect.PlaceHolder = "端末が見つかりません"
			}
			if selected != "" {
				u.deviceSelect.SetSelected(selected)
			}
			u.deviceSelect.Refresh()
			u.refreshing = false
			u.controls()
		})
	})
}
func (u *App) captureError(err error) {
	if err != nil {
		u.Log(err.Error())
	}
	u.Error(err)
	if err != nil && strings.Contains(err.Error(), "接続されていません") {
		u.RefreshDevices()
	}
}
func (u *App) build() {
	u.status = canvas.NewText("停止中", rgb(colorMuted))
	u.status.TextSize = 13
	u.statusDot = canvas.NewCircle(rgb(colorMuted))
	u.statusDot.Resize(fyne.NewSize(7, 7))
	u.deviceSelect = widget.NewSelect(nil, func(string) {})
	u.deviceSelect.PlaceHolder = "撮影する端末を選択"
	u.refresh = widget.NewButtonWithIcon("更新", theme.ViewRefreshIcon(), u.RefreshDevices)
	u.manual = widget.NewButtonWithIcon("手動撮影", theme.MediaPhotoIcon(), func() {
		id := u.selectedID()
		u.busy = true
		u.controls()
		u.Background(func() {
			err := u.Engine.Manual(u.ctx, id)
			u.Do(func() { u.busy = false; u.controls(); u.captureError(err) })
		})
	})
	u.start = widget.NewButtonWithIcon("自動撮影", theme.MediaPlayIcon(), func() {
		id := u.selectedID()
		u.starting = true
		u.controls()
		u.Background(func() {
			err := u.Engine.Start(u.ctx, id)
			u.Do(func() { u.starting = false; u.controls(); u.captureError(err) })
		})
	})
	u.start.Importance = widget.HighImportance
	u.stop = widget.NewButtonWithIcon("停止", theme.MediaStopIcon(), func() { u.stop.Disable(); u.Background(func() { u.Engine.Stop(); u.ScheduleRefresh() }) })
	icon := canvas.NewImageFromResource(fyne.NewStaticResource("icon.png", assets.Icon))
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(32, 32))
	brand := canvas.NewText("OmniShot", rgb(colorText))
	brand.TextSize = 23
	brand.TextStyle.Bold = true
	title := container.NewHBox(icon, brand, layout.NewSpacer(), widget.NewButton("接続確認", u.Setup), widget.NewButtonWithIcon("使い方", theme.HelpIcon(), func() { u.Help(0) }), actionButton("アプリ終了", theme.LogoutIcon(), colorDanger, func() { u.Window.Close() }))
	mode := widget.NewSelect([]string{"静的", "動的"}, nil)
	mode.SetSelected("静的")
	interval, settling, frames, prefix := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
	interval.SetText("0.3")
	settling.SetText("1")
	frames.SetText("3")
	prefix.SetPlaceHolder("例: ログイン手順")
	validate := func(entry *widget.Entry, lo, hi float64, integer bool) {
		entry.Validator = func(text string) error {
			n, err := strconv.ParseFloat(text, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < lo || n > hi || integer && n != float64(int(n)) {
				return fmt.Errorf("%g〜%gを入力してください", lo, hi)
			}
			return nil
		}
	}
	validate(interval, .1, 30, false)
	validate(settling, .1, 30, false)
	validate(frames, 1, 10, true)
	configure := func() {
		if interval.Validate() != nil || settling.Validate() != nil || frames.Validate() != nil {
			return
		}
		i, _ := strconv.ParseFloat(interval.Text, 64)
		s, _ := strconv.ParseFloat(settling.Text, 64)
		n, _ := strconv.Atoi(frames.Text)
		u.Engine.Configure(capture.Config{Mode: mode.Selected, Prefix: prefix.Text, Interval: time.Duration(i * float64(time.Second)), Settling: time.Duration(s * float64(time.Second)), Frames: n})
	}
	for _, entry := range []*widget.Entry{interval, settling, frames, prefix} {
		entry.OnChanged = func(string) { configure() }
	}
	field := func(name string, object fyne.CanvasObject) *fyne.Container {
		caption := canvas.NewText(name, rgb(colorMuted))
		caption.TextSize = 12
		// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理
		if entry, ok := object.(*widget.Entry); ok {
			object = container.NewThemeOverride(entry, inputTheme{Theme: u.App.Settings().Theme()})
		}
		return container.NewVBox(container.New(layout.NewCustomPaddedLayout(0, 0, 8, 0), caption), object)
	}
	staticSetting := field("静止待ち時間（秒）", settling)
	dynamicSetting := field("判定回数（回）", frames)
	dynamicSetting.Hide()
	mode.OnChanged = func(string) {
		if mode.Selected == "静的" {
			staticSetting.Show()
			dynamicSetting.Hide()
		} else {
			staticSetting.Hide()
			dynamicSetting.Show()
		}
		configure()
	}
	// 仕様: docs/spec/ui-theme.md#go版の余白と操作の強弱 — Python版の条件順にそろえる。
	settings := container.NewGridWithColumns(4, field("チェック間隔（秒）", interval), container.NewStack(staticSetting, dynamicSetting), field("モード", mode), field("ファイル名の接頭辞", prefix))
	// A fixed dot holder keeps its size instead of stretching it with the text.
	dot := container.New(minLayout{fyne.NewSize(7, 7)}, u.statusDot)
	status := surface(container.New(minLayout{fyne.NewSize(96, 32)}, container.NewCenter(container.NewHBox(container.NewCenter(dot), u.status))), colorPanel, 2)
	actions := container.New(captureActionsLayout{}, field("端末", u.deviceSelect), u.refresh, container.NewHBox(toneButton(u.manual, colorInfo), toneButton(u.start, colorAccent), toneButton(u.stop, colorDanger), status))
	u.count = widget.NewLabel("0枚 / 選択0枚")
	u.count.Importance = widget.LowImportance
	u.filter = widget.NewSelect([]string{"すべて", "iOS", "Android"}, func(string) { u.refreshGallery() })
	u.filter.SetSelected("すべて")
	u.sort = widget.NewSelect([]string{"新しい順", "古い順"}, func(string) { u.Store.ResetOrder(); u.refreshGallery() })
	u.sort.SetSelected("新しい順")
	u.selectAll = widget.NewButton("全選択", func() {
		for _, item := range u.visible {
			u.selected[item.File] = true
		}
		u.refreshGallery()
	})
	u.clearSelection = widget.NewButton("選択解除", func() { u.selected = map[string]bool{}; u.refreshGallery() })
	u.deleteSelection = widget.NewButtonWithIcon("削除", theme.DeleteIcon(), func() { u.delete(u.selectedFiles(), nil) })
	u.saveSelection = widget.NewButtonWithIcon("ZIP保存", theme.DownloadIcon(), func() { u.export(u.selectedFiles(), false, "OmniShot.zip") })
	bar := container.NewHBox(toneButton(u.selectAll, colorInfo), u.clearSelection, toneButton(u.deleteSelection, colorDanger), toneButton(u.saveSelection, colorInfo), u.count, layout.NewSpacer(), u.filter, u.sort)
	// 仕様: docs/spec/ui-theme.md#go版の文字とログの読みやすさ — 一覧全体へログ専用の文字と行間を適用する。
	u.logList = widget.NewList(func() int { u.logMu.Lock(); defer u.logMu.Unlock(); return len(u.logs) }, func() fyne.CanvasObject {
		label := widget.NewRichText()
		label.Truncation = fyne.TextTruncateEllipsis
		return label
	}, func(id widget.ListItemID, obj fyne.CanvasObject) {
		u.logMu.Lock()
		defer u.logMu.Unlock()
		if id < len(u.logs) {
			label := obj.(*widget.RichText)
			label.Segments = logSegments(u.logs[id])
			label.Refresh()
		}
	})
	u.logList.HideSeparators = true
	u.logPanel = surface(container.New(minLayout{fyne.NewSize(0, 64)}, container.NewThemeOverride(u.logList, logTheme{Theme: u.App.Settings().Theme()})), colorLog, 4)
	u.notification = container.NewVBox()
	capturePanel := surface(container.NewVBox(settings, actions), colorPanel, 8)
	note := secondaryLabel("選択した画像をzipファイルでダウンロードできます。ファイル名をクリックして変更できます。")
	note.Alignment = fyne.TextAlignTrailing
	// 仕様: docs/spec/ui-theme.md#go版の位置アイコン画像整理 — ログを隠した領域を画像一覧へ渡す。
	u.logToggle = widget.NewButton("ログを隠す", func() {
		if u.logPanel.Visible() {
			u.logPanel.Hide()
			u.logToggle.SetText("ログを表示")
		} else {
			u.logPanel.Show()
			u.logToggle.SetText("ログを隠す")
			u.logList.ScrollToBottom()
		}
		u.Window.Content().Refresh()
	})
	top := headerSurface(container.NewVBox(u.notification, title, capturePanel, bar, u.logPanel, container.NewBorder(nil, nil, nil, u.logToggle, note)))
	u.hintLayer = container.NewWithoutLayout()
	u.buildGallery()
	u.emptyTitle = widget.NewLabelWithStyle("撮影した画像がここに並びます", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	u.emptyHint = secondaryLabel("USBで端末を接続し、手動撮影または自動撮影を始めてください。")
	u.emptyHint.Alignment = fyne.TextAlignCenter
	u.emptyHint.Truncation = fyne.TextTruncateOff
	emptyIcon := canvas.NewImageFromResource(theme.MediaPhotoIcon())
	emptyIcon.SetMinSize(fyne.NewSize(40, 40))
	emptyIcon.FillMode = canvas.ImageFillContain
	u.empty = container.NewCenter(container.NewVBox(container.NewCenter(emptyIcon), u.emptyTitle, u.emptyHint))
	content := container.NewBorder(top, nil, nil, nil, container.New(&galleryWidthLayout{ui: u}, u.gallery, u.empty))
	u.Window.SetContent(container.NewStack(container.New(minLayout{fyne.NewSize(940, 600)}, inset(20, content)), u.hintLayer))
	u.refreshGallery()
	u.controls()
}
func (u *App) CheckUpdate(version string) {
	u.Background(func() {
		release := update.Check(u.ctx, version)
		if release == nil {
			return
		}
		u.Do(func() {
			row := container.NewHBox(widget.NewLabel(fmt.Sprintf("新しい版 %s があります（現在 %s）", release.Tag, version)), layout.NewSpacer(), widget.NewButton("ダウンロードページ", func() { link, _ := url.Parse(release.URL); u.App.OpenURL(link) }), widget.NewButton("閉じる", func() { u.notification.RemoveAll() }))
			u.notification.Add(row)
		})
	})
}

// Shutdown cancels all producers and waits before deleting caller-owned temporary data.
func (u *App) Shutdown(cleanup func() error) {
	if u.closed.Swap(true) {
		return
	}
	u.cancel()
	u.Window.SetContent(container.NewCenter(widget.NewLabel("撮影を停止して終了しています…")))
	go func() {
		u.Engine.Stop()
		u.workers.Wait()
		u.Engine.Stop()
		u.Engine.WaitManual()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		u.Manager.Cleanup(ctx)
		err := cleanup()
		fyne.Do(func() {
			if err != nil {
				d := dialog.NewError(err, u.Window)
				d.SetOnClosed(func() { u.App.Quit() })
				d.Show()
			} else {
				u.App.Quit()
			}
		})
	}()
}
