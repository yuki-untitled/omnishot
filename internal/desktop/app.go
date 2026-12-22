// 仕様: docs/spec/web-ui-migration.md、docs/spec/native-window.md
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yuki-untitled/omnishot/internal/capture"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"github.com/yuki-untitled/omnishot/internal/update"
)

type State struct {
	// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	Progress capture.Progress `json:"progress"`
	Devices  []device.Device  `json:"devices"`
	Groups   []library.Group  `json:"groups"`
	Logs     []string         `json:"logs"`
	Busy     string           `json:"busy"`
	Running  bool             `json:"running"`
	Closing  bool             `json:"closing"`
	Version  string           `json:"version"`
	Release  *update.Release  `json:"release"`
	// 仕様: docs/spec/gallery.md#一覧の更新負荷
	GalleryRevision uint64                   `json:"galleryRevision"`
	GalleryAddition *library.GalleryAddition `json:"galleryAddition,omitempty"`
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
	return a.getState(filter, newest, nil)
}

// 仕様: docs/spec/gallery.md#一覧の更新負荷
func (a *App) GetStateSince(filter string, newest bool, revision uint64) State {
	return a.getState(filter, newest, &revision)
}

// 仕様: docs/spec/gallery.md#一覧の更新負荷
func (a *App) getState(filter string, newest bool, revision *uint64) State {
	a.mu.Lock()
	s := State{Devices: append([]device.Device{}, a.devices...), Logs: append([]string{}, a.logs...), Busy: a.busy, Closing: a.closing, Version: a.version, Release: a.release}
	a.mu.Unlock()
	s.Running = a.engine.Running()
	// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	s.Progress = a.engine.Progress()
	s.Groups, s.GalleryAddition, s.GalleryRevision = a.store.GallerySince(filter, newest, revision)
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

// 仕様: docs/spec/manual-capture.md、docs/spec/screenshot-capture.md、docs/spec/device-selection.md#実現内容what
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
	target := device.Device{ID: id}
	a.mu.Lock()
	for _, candidate := range a.devices {
		if candidate.ID == id {
			target = candidate
			break
		}
	}
	a.mu.Unlock()
	if kind == "auto" {
		err = a.engine.Start(a.ctx, target)
	} else {
		err = a.engine.Manual(a.ctx, target)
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
