// 仕様: docs/spec/ui-theme.md#go版の画面調整、 docs/spec/setup-guide.md（診断の更新・明示確認・使い方の4タブ）
package ui

import (
	"context"
	"embed"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/yuki-untitled/omnishot/internal/device"
)

//go:embed help/*.md
var helpFiles embed.FS

func (u *App) Help(index int) {
	if u.helpWindow != nil {
		u.helpWindow.Close()
	}
	window := u.App.NewWindow("OmniShot · 使い方")
	u.helpWindow = window
	names := []string{"使い方", "iPhone の準備", "Android の準備", "困ったとき"}
	files := []string{"usage", "ios", "android", "trouble"}
	tabs := container.NewAppTabs()
	for i, name := range names {
		data, _ := helpFiles.ReadFile("help/" + files[i] + ".md")
		text := widget.NewRichTextFromMarkdown(string(data))
		text.Wrapping = fyne.TextWrapWord
		tabs.Append(container.NewTabItem(name, container.NewVScroll(text)))
	}
	tabs.SelectIndex(index)
	window.SetContent(inset(12, container.NewBorder(nil, container.NewHBox(layout.NewSpacer(), widget.NewButton("閉じる", window.Close)), nil, nil, tabs)))
	window.Resize(fyne.NewSize(760, 640))
	window.SetOnClosed(func() {
		if u.helpWindow == window {
			u.helpWindow = nil
		}
	})
	window.Show()
}
func (u *App) Setup() {
	if u.setupWindow != nil {
		u.setupWindow.Show()
		u.setupWindow.RequestFocus()
		return
	}
	window := u.App.NewWindow("OmniShot · 接続確認")
	u.setupWindow = window
	ctx, cancel := context.WithCancel(u.ctx)
	var closed atomic.Bool
	window.SetOnClosed(func() {
		closed.Store(true)
		cancel()
		if u.setupWindow == window {
			u.setupWindow = nil
		}
	})
	columns := container.NewGridWithColumns(2)
	content := container.NewVScroll(columns)
	window.SetContent(inset(12, container.NewBorder(nil, container.NewHBox(layout.NewSpacer(), widget.NewButton("閉じる", window.Close)), nil, nil, content)))
	window.Resize(fyne.NewSize(720, 460))
	window.Show()
	results := map[string]string{}
	actionBusy := false
	render := func(states []device.Setup) {
		columns.RemoveAll()
		for _, osName := range []string{"iOS", "Android"} {
			label := osName
			if osName == "iOS" {
				label = "iPhone"
			}
			box := container.NewVBox(widget.NewLabelWithStyle(label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
			found := false
			for _, state := range states {
				state := state
				if state.Device.OS != osName {
					continue
				}
				found = true
				d := state.Device
				if d.ID != "" {
					box.Add(widget.NewLabel(d.Label()))
				}
				message := state.Message
				if d.ID != "" {
					if d.OS == "iOS" {
						message = "接続: ✓\n信頼: ?\nデベロッパモード: ?\n" + message
						if d.Name != "" {
							message = "接続: ✓\n信頼: ✓\nデベロッパモード: ?\n" + state.Message
						}
						if state.Action != "" {
							message = "接続: ✓\n信頼: ✓\nデベロッパモード: オフ\n" + state.Message
						}
						if state.Message == "準備完了" {
							message = "接続: ✓\n信頼: ✓\nデベロッパモード: ✓\n撮影の準備ができています"
						}
					} else {
						message = "接続: ✓\n" + message
						if d.State == "device" {
							message = "接続: ✓\nUSBデバッグ: ✓\n許可: ✓\n撮影の準備ができています"
						} else if d.State == "unauthorized" {
							message = "接続: ✓\nUSBデバッグ: ✓\n許可: 未許可\n" + state.Message
						}
					}
				}
				text := widget.NewLabel(message)
				text.Wrapping = fyne.TextWrapWord
				box.Add(text)
				if state.Message == "準備完了" {
					delete(results, d.ID)
				} else if result := results[d.ID]; result != "" {
					text := widget.NewLabel(result)
					text.Wrapping = fyne.TextWrapWord
					box.Add(text)
				}
				if state.Action != "" {
					button := widget.NewButton(state.Action, func() {
						if u.Engine.Running() {
							dialog.ShowInformation("接続確認", "自動撮影中は実行できません。", window)
							return
						}
						if actionBusy {
							return
						}
						message := "設定にデベロッパモードの項目を表示します。パスコードのないiPhoneでは、開発者モードが有効になり、自動的に再起動する場合があります。続けますか？"
						if d.OS == "Android" {
							message = "adbサーバーを再起動します。Android Studioなど、同じPCの他のツールと端末の接続も一時的に切れます。続けますか？"
						}
						dialog.ShowConfirm(state.Action, message, func(ok bool) {
							if !ok || closed.Load() {
								return
							}
							actionBusy = true
							u.Background(func() {
								result, err := u.Engine.SetupAction(ctx, d)
								u.Do(func() {
									actionBusy = false
									if closed.Load() {
										return
									}
									if err != nil {
										dialog.ShowError(err, window)
									} else {
										results[d.ID] = result
										dialog.ShowInformation("接続確認", result, window)
									}
								})
							})
						}, window)
					})
					if actionBusy {
						button.Disable()
					}
					box.Add(button)
				}
				box.Add(widget.NewSeparator())
			}
			if !found {
				message := "端末が接続されていません。USBでiPhoneを接続してください。"
				if osName == "Android" {
					message = "端末が接続されていません。USBでAndroid端末を接続し、USBデバッグをオンにしてください。"
				}
				text := widget.NewLabel(message)
				text.Wrapping = fyne.TextWrapWord
				box.Add(text)
			}
			index := 1
			if osName == "Android" {
				index = 2
			}
			box.Add(widget.NewButton("手順を見る", func() { u.Help(index) }))
			columns.Add(surface(box, colorPanel, 10))
		}
	}
	render(nil)
	u.Background(func() {
		for {
			states := u.Manager.Setup(ctx)
			if ctx.Err() != nil {
				return
			}
			u.Do(func() {
				if !closed.Load() {
					render(states)
				}
			})
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	})
}
