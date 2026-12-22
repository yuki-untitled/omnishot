// 仕様: docs/spec/device-selection.md、docs/spec/setup-guide.md
package device

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/yuki-untitled/omnishot/internal/device/iosusb"
)

// 仕様: docs/spec/device-selection.md#実現内容what
var ErrDisconnected = errors.New("選択した端末が接続されていません。ケーブルを確認してください")

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func (m *Manager) Android(ctx context.Context, all bool) []Device {
	var stderr string
	if m.androidDirect == nil {
		var err error
		stderr, err = m.startADBServer(ctx)
		if err != nil {
			if m.Log != nil {
				m.Log("adbサーバーを起動できません: " + stderr + " " + err.Error())
			}
			return nil
		}
	}
	out, _, err := m.ADB(ctx, 5*time.Second, "devices", "-l")
	if err != nil && m.androidDirect != nil && m.Log != nil && ctx.Err() == nil {
		m.Log("Android端末を確認できません。USBケーブルと端末のUSBデバッグ設定を確認してください: " + err.Error())
	}
	parse := func(out []byte) []Device {
		result := []Device{}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || f[0] == "List" || !isADBUSBEntry(f[0], f[2:]) {
				continue
			}
			d := Device{ID: f[0], OS: "Android", State: f[1]}
			for _, s := range f[2:] {
				if strings.HasPrefix(s, "model:") {
					d.Name = strings.ReplaceAll(strings.TrimPrefix(s, "model:"), "_", " ")
				}
			}
			if d.State == "device" || all {
				result = append(result, d)
			} else if m.Log != nil {
				m.Log(androidHint(d.State))
			}
		}
		return result
	}
	devices := parse(out)
	if len(devices) == 0 && strings.Contains(stderr, "daemon started successfully") && pause(ctx, time.Second) {
		out, _, _ = m.ADB(ctx, 5*time.Second, "devices", "-l")
		devices = parse(out)
	}
	return devices
}

// 仕様: docs/spec/bugs/LOCAL-049_Windowsのadbが接続方法を出さずAndroid端末が一覧に出ない.md
func isADBUSBEntry(serial string, fields []string) bool {
	for _, field := range fields {
		if strings.HasPrefix(field, "usb:") {
			return true
		}
	}
	return !strings.Contains(serial, ":") && !strings.Contains(serial, "_tcp") && !strings.HasPrefix(serial, "emulator-")
}
func androidHint(state string) string {
	switch state {
	case "unauthorized":
		return "USBデバッグが許可されていません。端末の「USBデバッグを許可しますか？」で「許可」を押し、更新してください。"
	case "offline":
		return "Android端末がオフラインです。USBケーブルを接続し直してください。"
	case "authorizing":
		return "Android端末の認証を待っています。端末の画面を確認してください。"
	default:
		return "Android端末のUSB接続・権限を確認してください: " + state
	}
}
func (m *Manager) IOSDevices(ctx context.Context) []Device {
	return m.iosDevices(ctx, "")
}

// 仕様: docs/spec/device-selection.md#実現内容what
func (m *Manager) iosDevices(ctx context.Context, selected string) []Device {
	entries, _ := iosusb.Find(ctx, selected, false)
	devices := make([]Device, 0, len(entries))
	for _, entry := range entries {
		devices = append(devices, iosDevice(entry))
	}
	return devices
}

func iosDevice(entry iosusb.Device) Device {
	return Device{ID: entry.ID, Name: entry.Name, Version: entry.Version, OS: "iOS", State: "device"}
}

func (m *Manager) List(ctx context.Context) []Device {
	return append(m.IOSDevices(ctx), m.Android(ctx, false)...)
}
func (m *Manager) Resolve(ctx context.Context, id string) (Device, error) {
	return m.ResolveSelected(ctx, Device{ID: id})
}

// 仕様: docs/spec/device-selection.md#実現内容what
func (m *Manager) ResolveSelected(ctx context.Context, target Device) (Device, error) {
	id := target.ID
	if id == "" {
		return Device{}, errors.New("撮影する端末を選択してください")
	}
	list := m.List
	switch target.OS {
	case "iOS":
		list = func(ctx context.Context) []Device { return m.iosDevices(ctx, id) }
	case "Android":
		list = func(ctx context.Context) []Device { return m.Android(ctx, false) }
	}
	devices := list(ctx)
	if len(devices) == 0 && pause(ctx, time.Second) {
		devices = list(ctx)
	}
	for _, d := range devices {
		if d.ID == id {
			if d.OS == "Android" {
				b, _, _ := m.ADB(ctx, 3*time.Second, "-s", id, "shell", "getprop", "ro.build.version.release")
				d.Version = strings.TrimSpace(string(b))
			}
			return d, nil
		}
	}
	return Device{}, ErrDisconnected
}

type Setup struct {
	Device          Device
	Message, Action string
	// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
	InstallAppleDevices bool
}

func (m *Manager) Setup(ctx context.Context) []Setup {
	result := []Setup{}
	entries, usbErr := iosusb.Find(ctx, "", true)
	if usbErr != nil {
		// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
		s := Setup{Device: Device{OS: "iOS", Name: "接続サービス"}, Message: "USB接続サービスに接続できません。Macを再起動してから、もう一度確認してください。"}
		if runtime.GOOS == "windows" {
			s.Message = "iPhone用の接続サービスを利用できません。未導入の場合は「Appleデバイス」をインストールしてください。導入済みの場合はAppleデバイスを開くか、Windowsを再起動してください。その後「状態を更新」で再確認してください。"
			s.InstallAppleDevices = true
		}
		result = append(result, s)
	}
	for _, entry := range entries {
		s := Setup{Device: iosDevice(entry), Message: "端末のロックを解除し、「このコンピュータを信頼」を許可してください"}
		if entry.Name != "" {
			s.Message = "開発者モードを確認できません。端末の設定を確認してください"
		}
		if entry.DeveloperMode != nil {
			if *entry.DeveloperMode {
				s.Message = "準備完了"
			} else {
				s.Message = "開発者モードがオフです"
				s.Action = "デベロッパモードの項目を表示する"
			}
		}
		result = append(result, s)
	}
	for _, d := range m.Android(ctx, true) {
		s := Setup{Device: d, Message: androidHint(d.State)}
		if d.State == "device" {
			s.Message = "準備完了"
		}
		if d.State == "unauthorized" {
			s.Action = "許可を要求する"
		}
		result = append(result, s)
	}
	if len(result) == 0 {
		result = append(result, Setup{Message: "端末が見つかりません。データ通信対応のUSBケーブルで接続してください。"})
	}
	return result
}

// 仕様: docs/spec/setup-guide.md#android-の項目
func (m *Manager) SetupAction(ctx context.Context, d Device) (string, error) {
	if d.OS == "Android" {
		if m.androidDirect != nil {
			return m.authorizeADBUSB(ctx, d.ID)
		}
		if _, _, err := m.ADB(ctx, 10*time.Second, "kill-server"); err != nil {
			return "", err
		}
		_, err := m.startADBServer(ctx)
		return "端末の画面でUSBデバッグを許可してください", err
	}
	return iosusb.EnableDeveloperMode(ctx, d.ID)
}

// 仕様: docs/spec/native-window.md#実現内容what
func (m *Manager) Cleanup(ctx context.Context) {
	if m.androidDirect == nil {
		m.ADB(ctx, 5*time.Second, "kill-server")
	}
}
