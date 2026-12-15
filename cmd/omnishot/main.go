// 仕様: docs/spec/go-native-migration.md、docs/spec/native-window.md
package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/assets"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"github.com/yuki-untitled/omnishot/internal/ui"
)

var version = "dev"

func main() {
	application := app.NewWithID("io.github.yuki-untitled.omnishot")
	application.SetIcon(fyne.NewStaticResource("icon.png", assets.Icon))
	application.Settings().SetTheme(ui.NewTheme())
	window := application.NewWindow("OmniShot")
	window.Resize(fyne.NewSize(1280, 860))
	window.SetMaster()
	temp, err := os.MkdirTemp("", "omnishot-")
	if err != nil {
		startupError(application, window, err)
		return
	}
	defer os.RemoveAll(temp)
	if err = bundle.ExtractTools(temp); err != nil {
		startupError(application, window, err)
		return
	}
	config, err := device.ConfigDir()
	if err != nil {
		startupError(application, window, err)
		return
	}
	store, err := library.New(filepath.Join(temp, "captures"))
	if err != nil {
		startupError(application, window, err)
		return
	}
	manager := &device.Manager{Bin: temp, Config: config}
	screen := ui.New(application, window, manager, store)
	window.SetCloseIntercept(func() { screen.Shutdown(func() error { return os.RemoveAll(temp) }) })
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() { <-signals; fyne.Do(func() { window.Close() }) }()
	screen.CheckUpdate(version)
	window.ShowAndRun()
}
func startupError(application fyne.App, window fyne.Window, err error) {
	window.SetContent(container.NewCenter(widget.NewLabel("起動できませんでした")))
	d := dialog.NewError(fmt.Errorf("OmniShotの起動準備に失敗しました: %w", err), window)
	d.SetOnClosed(application.Quit)
	d.Show()
	window.ShowAndRun()
}
