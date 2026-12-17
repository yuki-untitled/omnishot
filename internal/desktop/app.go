// 仕様: docs/spec/web-ui-migration.md、docs/spec/native-window.md
package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yuki-untitled/omnishot/internal/capture"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"github.com/yuki-untitled/omnishot/internal/update"
)

type Settings struct {
	Mode     string  `json:"mode"`
	Prefix   string  `json:"prefix"`
	Interval float64 `json:"interval"`
	Settling float64 `json:"settling"`
	Frames   int     `json:"frames"`
}

type State struct {
	Devices []device.Device `json:"devices"`
	Groups  []library.Group `json:"groups"`
	Logs    []string        `json:"logs"`
	Busy    string          `json:"busy"`
	Running bool            `json:"running"`
	Closing bool            `json:"closing"`
	Version string          `json:"version"`
	Release *update.Release `json:"release"`
}

// App exposes only application operations; lifecycle hooks are not bound to JavaScript.
type App struct {
	mu            sync.Mutex
	workers       sync.WaitGroup
	closeOnce     sync.Once
	closeDone     chan struct{}
	ctx, runtime  context.Context
	cancel        context.CancelFunc
	manager       *device.Manager
	store         *library.Store
	engine        *capture.Engine
	temp, version string
	devices       []device.Device
	logs          []string
	busy          string
	closing       bool
	release       *update.Release
}

func newApp(manager *device.Manager, store *library.Store, temp, version string) *App {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx, cancel: cancel, manager: manager, store: store, temp: temp, version: version, closeDone: make(chan struct{})}
	a.engine = capture.New(manager, store, a.log, a.changed)
	a.engine.Failed = func(err error) { a.log(err.Error()); a.report(err) }
	manager.Log = a.log
	store.Warning = func(err error) { a.log("撮影情報の保存に失敗しました: " + err.Error()) }
	return a
}

func (a *App) changed() {
	a.mu.Lock()
	ctx, closing := a.runtime, a.closing
	a.mu.Unlock()
	if ctx != nil && !closing {
		wr.EventsEmit(ctx, "omnishot:changed")
	}
}
func (a *App) log(message string) {
	a.mu.Lock()
	a.logs = append(a.logs, time.Now().Format("15:04:05")+"  "+message)
	if len(a.logs) > 100 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-100:]...)
	}
	a.mu.Unlock()
	a.changed()
}
func (a *App) report(err error) {
	if err == nil {
		return
	}
	a.mu.Lock()
	ctx, closed := a.runtime, a.closing
	a.mu.Unlock()
	if ctx != nil && !closed {
		wr.EventsEmit(ctx, "omnishot:error", err.Error())
	}
	if strings.Contains(err.Error(), "接続されていません") {
		_ = a.RefreshDevices()
	}
}

// The same lock protects admission and shutdown, so no work can outlive cleanup.
func (a *App) begin(kind string) (func(), error) {
	a.mu.Lock()
	if a.closing || a.busy != "" {
		a.mu.Unlock()
		return nil, errors.New("処理中です。完了してから操作してください")
	}
	a.busy = kind
	a.workers.Add(1)
	a.mu.Unlock()
	a.changed()
	return func() { a.mu.Lock(); a.busy = ""; a.mu.Unlock(); a.changed(); a.workers.Done() }, nil
}

func (a *App) GetState(filter string, newest bool) State {
	a.mu.Lock()
	s := State{Devices: append([]device.Device{}, a.devices...), Logs: append([]string{}, a.logs...), Busy: a.busy, Closing: a.closing, Version: a.version, Release: a.release}
	a.mu.Unlock()
	s.Running = a.engine.Running()
	s.Groups = a.store.Groups(filter, newest)
	if s.Groups == nil {
		s.Groups = []library.Group{}
	}
	return s
}

// 仕様: docs/spec/device-selection.md
func (a *App) RefreshDevices() error {
	done, err := a.begin("端末を確認中…")
	if err != nil {
		return err
	}
	defer done()
	if a.engine.Running() {
		return errors.New("撮影中は端末を更新できません")
	}
	devices := a.manager.List(a.ctx)
	a.mu.Lock()
	a.devices = devices
	a.mu.Unlock()
	return a.ctx.Err()
}

func (s Settings) config() (capture.Config, error) {
	// Hidden controls must not invalidate the active mode.
	if s.Mode == "静的" {
		s.Frames = 3
	} else if s.Mode == "動的" {
		s.Settling = 1
	}
	valid := func(v, lo, hi float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= lo && v <= hi }
	if (s.Mode != "静的" && s.Mode != "動的") || !valid(s.Interval, .1, 30) || !valid(s.Settling, .1, 30) || s.Frames < 1 || s.Frames > 10 {
		return capture.Config{}, errors.New("チェック間隔・静止待ち時間は0.1〜30秒、判定回数は1〜10回で指定してください")
	}
	return capture.Config{Mode: s.Mode, Prefix: s.Prefix, Interval: time.Duration(s.Interval * float64(time.Second)), Settling: time.Duration(s.Settling * float64(time.Second)), Frames: s.Frames}, nil
}
func (a *App) Configure(settings Settings) error {
	c, err := settings.config()
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return errors.New("終了処理中です")
	}
	a.engine.Configure(c)
	return nil
}

// 仕様: docs/spec/manual-capture.md、docs/spec/screenshot-capture.md
func (a *App) Capture(kind, id string, settings Settings) error {
	if id == "" {
		return errors.New("撮影する端末を選択してください")
	}
	c, err := settings.config()
	if err != nil {
		return err
	}
	status := "手動撮影中…"
	if kind == "auto" {
		status = "接続中…"
	} else if kind != "manual" {
		return errors.New("不正な撮影操作です")
	}
	done, err := a.begin(status)
	if err != nil {
		return err
	}
	a.engine.Configure(c)
	if kind == "auto" {
		err = a.engine.Start(a.ctx, id)
	} else {
		err = a.engine.Manual(a.ctx, id)
	}
	done()
	if err != nil && strings.Contains(err.Error(), "接続されていません") {
		_ = a.RefreshDevices()
	}
	return err
}
func (a *App) Stop() error {
	done, err := a.begin("停止中…")
	if err != nil {
		return err
	}
	defer done()
	a.engine.Stop()
	return nil
}

// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md
func (a *App) Rename(file, name string) error {
	done, err := a.begin("名前を変更中…")
	if err != nil {
		return err
	}
	defer done()
	return a.store.Rename(file, name)
}
func (a *App) RenameSession(id int, name string) error {
	done, err := a.begin("名前を変更中…")
	if err != nil {
		return err
	}
	defer done()
	a.store.RenameSession(id, name)
	return nil
}
func (a *App) Move(source, target string, newest bool) error {
	done, err := a.begin("並べ替え中…")
	if err != nil {
		return err
	}
	defer done()
	return a.store.Move(source, target, newest)
}
func (a *App) ResetOrder() error {
	done, err := a.begin("表示順を変更中…")
	if err != nil {
		return err
	}
	defer done()
	a.store.ResetOrder()
	return nil
}
func (a *App) Delete(files []string) error {
	if len(files) == 0 {
		return nil
	}
	done, err := a.begin("削除を確認中…")
	if err != nil {
		return err
	}
	defer done()
	choice, err := wr.MessageDialog(a.runtime, wr.MessageDialogOptions{Type: wr.QuestionDialog, Title: "画像を削除", Message: fmt.Sprintf("%d枚の画像を削除します。この操作は取り消せません。", len(files)), Buttons: []string{"キャンセル", "削除"}, DefaultButton: "キャンセル", CancelButton: "キャンセル"})
	if err != nil || choice != "削除" {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return err
	}
	return a.store.Delete(files)
}

func (a *App) Export(files []string, session int, png bool) error {
	if len(files) == 0 {
		return nil
	}
	done, err := a.begin("保存先を選択中…")
	if err != nil {
		return err
	}
	defer done()
	name, ext := "OmniShot.zip", "*.zip"
	if session >= 0 {
		// Session exports always use the complete session and its stored order.
		files = a.store.SessionFiles(session)
		for _, g := range a.store.Groups("すべて", false) {
			if g.Session.ID == session {
				name = g.Session.Label() + ".zip"
			}
		}
	}
	if png {
		if len(files) != 1 {
			return errors.New("PNG保存は1枚ずつ行ってください")
		}
		ext = "*.png"
		for _, g := range a.store.Groups("すべて", false) {
			for _, item := range g.Items {
				if item.File == files[0] {
					name = library.ExportName(item)
				}
			}
		}
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, name)
	path, err := wr.SaveFileDialog(a.runtime, wr.SaveDialogOptions{Title: "画像を保存", DefaultFilename: name, Filters: []wr.FileFilter{{DisplayName: ext, Pattern: ext}}})
	if err != nil || path == "" {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return err
	}
	// Stage beside the destination so failures never truncate an existing export.
	f, err := os.CreateTemp(filepath.Dir(path), ".omnishot-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if png {
		var b []byte
		b, err = a.store.Read(files[0])
		if err == nil {
			_, err = f.Write(b)
		}
	} else {
		err = a.store.Export(f, files, session >= 0)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// 仕様: docs/spec/setup-guide.md（端末の変更は明示確認する）
func (a *App) Diagnose() ([]device.Setup, error) {
	done, err := a.begin("接続状態を確認中…")
	if err != nil {
		return nil, err
	}
	defer done()
	return a.manager.Setup(a.ctx), a.ctx.Err()
}
func (a *App) SetupAction(id string) (string, error) {
	done, err := a.begin("接続を設定中…")
	if err != nil {
		return "", err
	}
	defer done()
	if a.engine.Running() {
		return "", errors.New("撮影中は接続の変更を実行できません")
	}
	var selected device.Device
	for _, state := range a.manager.Setup(a.ctx) {
		if state.Device.ID == id && state.Action != "" {
			selected = state.Device
		}
	}
	if selected.ID == "" {
		return "", errors.New("設定できる端末が見つかりません")
	}
	message := "設定にデベロッパモードの項目を表示します。パスコードのないiPhoneでは、開発者モードが有効になり、自動的に再起動する場合があります。続けますか？"
	if selected.OS == "Android" {
		message = "adbサーバーを再起動します。Android Studioなど、他のツールと端末の接続も一時的に切れます。続けますか？"
	}
	choice, err := wr.MessageDialog(a.runtime, wr.MessageDialogOptions{Type: wr.QuestionDialog, Title: "接続設定", Message: message, Buttons: []string{"キャンセル", "続ける"}, DefaultButton: "キャンセル", CancelButton: "キャンセル"})
	if err != nil || choice != "続ける" {
		return "", err
	}
	if err := a.ctx.Err(); err != nil {
		return "", err
	}
	return a.engine.SetupAction(a.ctx, selected)
}
func (a *App) OpenRelease() {
	a.mu.Lock()
	release := a.release
	a.mu.Unlock()
	if release != nil {
		wr.BrowserOpenURL(a.runtime, release.URL)
	}
}
func (a *App) Quit() { wr.Quit(a.runtime) }

// 仕様: docs/spec/native-window.md#実現内容what
func (a *App) shutdown() {
	a.closeOnce.Do(func() {
		defer close(a.closeDone)
		a.mu.Lock()
		a.closing = true
		a.mu.Unlock()
		a.cancel()
		a.engine.Stop()
		a.workers.Wait()
		a.engine.Stop()
		a.engine.WaitManual()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		a.manager.Cleanup(ctx)
		if err := os.RemoveAll(a.temp); err != nil {
			fmt.Fprintln(os.Stderr, "一時データの削除:", err)
		}
	})
	<-a.closeDone
}
