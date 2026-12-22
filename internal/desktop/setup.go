// 仕様: docs/spec/setup-guide.md、docs/spec/web-ui-migration.md#保守性と操作の仕上げ
package desktop

import (
	"errors"
	"runtime"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yuki-untitled/omnishot/internal/device"
)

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
		// 仕様: docs/spec/setup-guide.md#android-の項目
		message, err = a.manager.AndroidAuthorizationMessage(a.ctx)
		if err != nil {
			return "", err
		}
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

// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
func (a *App) OpenAppleDevices() {
	if runtime.GOOS == "windows" {
		wr.BrowserOpenURL(a.runtime, "https://apps.microsoft.com/detail/9NP83LWLPZ9K")
	}
}
