// 仕様: docs/spec/web-ui-migration.md、docs/spec/native-window.md
package desktop

import (
	"context"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/frontend"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"github.com/yuki-untitled/omnishot/internal/update"
)

func Run(version string) error {
	temp, err := os.MkdirTemp("", "omnishot-")
	if err != nil {
		return startupError(err)
	}
	defer os.RemoveAll(temp)
	config, err := device.ConfigDir()
	if err != nil {
		return startupError(err)
	}
	store, err := library.New(filepath.Join(temp, "captures"))
	if err != nil {
		return startupError(err)
	}
	// 仕様: docs/spec/android-direct-connection.md#配布物
	manager := &device.Manager{Config: config}
	if bundle.AndroidDirect {
		manager.EnableAndroidDirect()
	} else {
		manager.Bin, err = bundle.PrepareTools(temp)
		if err != nil {
			return startupError(err)
		}
	}
	a := newApp(manager, store, temp, version)
	defer a.shutdown()
	assets, err := fs.Sub(frontend.Files, "dist")
	if err != nil {
		return err
	}
	if _, err := fs.Stat(assets, "index.html"); err != nil {
		return startupError(fmt.Errorf("画面が未生成です。frontendでnpm ciとnpm run buildを実行してください: %w", err))
	}
	return wails.Run(&options.App{
		Title: "OmniShot", Width: 1280, Height: 860, MinWidth: 940, MinHeight: 600,
		HideWindowOnClose: false, BackgroundColour: &options.RGBA{R: 5, G: 13, B: 22, A: 255},
		Mac:         &mac.Options{Appearance: mac.NSAppearanceNameDarkAqua, DisableEscapeExitsFullscreen: true},
		Windows:     &windows.Options{Theme: windows.Dark, WebviewUserDataPath: filepath.Join(temp, "webview")},
		AssetServer: &assetserver.Options{Assets: assets, Handler: a.imageHandler()},
		Bind:        []interface{}{a},
		OnStartup: func(ctx context.Context) {
			a.mu.Lock()
			a.runtime = ctx
			a.workers.Add(2)
			a.mu.Unlock()
			a.log("OmniShotを起動しました")
			go func() { defer a.workers.Done(); _ = a.RefreshDevices() }()
			go func() {
				defer a.workers.Done()
				release := update.Check(a.ctx, version)
				a.mu.Lock()
				a.release = release
				a.mu.Unlock()
				a.changed()
			}()
			signals := make(chan os.Signal, 1)
			signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
			go func() {
				defer signal.Stop(signals)
				select {
				case <-signals:
					wr.Quit(ctx)
				case <-a.ctx.Done():
				}
			}()
		},
		OnBeforeClose: func(ctx context.Context) bool {
			select {
			case <-a.closeDone:
				return false
			default:
			}
			wr.EventsEmit(ctx, "omnishot:closing")
			go func() { a.shutdown(); wr.Quit(ctx) }()
			return true
		},
		OnShutdown: func(context.Context) { a.shutdown() },
	})
}

// 仕様: docs/spec/web-ui-migration.md（起動エラーを画面で確認できる）
func startupError(cause error) error {
	return wails.Run(&options.App{
		Title: "OmniShot", Width: 540, Height: 260,
		AssetServer: &assetserver.Options{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<!doctype html><html lang=ja><meta charset=utf-8><title>OmniShot</title><body><h1>OmniShotを起動できませんでした</h1><p>"+html.EscapeString(cause.Error())+"</p></body></html>")
		})},
		OnDomReady: func(ctx context.Context) {
			_, _ = wr.MessageDialog(ctx, wr.MessageDialogOptions{Type: wr.ErrorDialog, Title: "起動できませんでした", Message: cause.Error()})
			wr.Quit(ctx)
		},
	})
}
