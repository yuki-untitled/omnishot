// 仕様: docs/spec/device-selection.md、docs/spec/setup-guide.md
package device

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
)

func jsonLines(data []byte, fn func(map[string]json.RawMessage)) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		var obj map[string]json.RawMessage
		if json.Unmarshal(scanner.Bytes(), &obj) == nil {
			fn(obj)
		}
	}
}
func jsonString(obj map[string]json.RawMessage, key string) string {
	var s string
	json.Unmarshal(obj[key], &s)
	return s
}
func (m *Manager) Android(ctx context.Context, all bool) []Device {
	stderr, err := m.startADBServer(ctx)
	if err != nil {
		if m.Log != nil {
			m.Log("adbサーバーを起動できません: " + stderr + " " + err.Error())
		}
		return nil
	}
	out, _, _ := m.ADB(ctx, 5*time.Second, "devices", "-l")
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
	connections, _ := usbConnections(ctx)
	out, _, err := m.run(ctx, 3*time.Second, "go-ios", false, "list")
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var devices []Device
	jsonLines(out, func(obj map[string]json.RawMessage) {
		var ids []string
		json.Unmarshal(obj["deviceList"], &ids)
		for _, id := range ids {
			if (selected != "" && id != selected) || seen[id] || connections != nil && connections[id] != "USB" {
				continue
			}
			seen[id] = true
			d := Device{ID: id, OS: "iOS", State: "device"}
			info, _, _ := m.IOS(ctx, d, 3*time.Second, false, "info")
			jsonLines(info, func(o map[string]json.RawMessage) {
				if s := jsonString(o, "DeviceName"); s != "" {
					d.Name = s
				}
				if s := jsonString(o, "ProductVersion"); s != "" {
					d.Version = s
				}
			})
			devices = append(devices, d)
		}
	})
	return devices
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
	return Device{}, errors.New("選択した端末が接続されていません。ケーブルを確認してください")
}

type Setup struct {
	Device          Device
	Message, Action string
	// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
	InstallAppleDevices bool
}

func (m *Manager) Setup(ctx context.Context) []Setup {
	result := []Setup{}
	_, usbErr := usbConnections(ctx)
	if usbErr != nil {
		// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
		s := Setup{Device: Device{OS: "iOS", Name: "接続サービス"}, Message: "USB接続サービスに接続できません。Macを再起動してから、もう一度確認してください。"}
		if runtime.GOOS == "windows" {
			s.Message = "iPhone用の接続サービスを利用できません。未導入の場合は「Appleデバイス」をインストールしてください。導入済みの場合はAppleデバイスを開くか、Windowsを再起動してください。その後「状態を更新」で再確認してください。"
			s.InstallAppleDevices = true
		}
		result = append(result, s)
	}
	for _, d := range m.IOSDevices(ctx) {
		s := Setup{Device: d, Message: "端末のロックを解除し、「このコンピュータを信頼」を許可してください"}
		if d.Name != "" {
			s.Message = "開発者モードを確認できません。端末の設定を確認してください"
			b, _, _ := m.IOS(ctx, d, 3*time.Second, false, "devmode", "get")
			jsonLines(b, func(obj map[string]json.RawMessage) {
				var enabled bool
				if raw, ok := obj["DeveloperModeEnabled"]; ok && json.Unmarshal(raw, &enabled) == nil {
					if enabled {
						s.Message = "準備完了"
					} else {
						s.Message = "開発者モードがオフです"
						s.Action = "デベロッパモードの項目を表示する"
					}
				}
			})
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
func (m *Manager) SetupAction(ctx context.Context, d Device) (string, error) {
	if d.OS == "Android" {
		if _, _, err := m.ADB(ctx, 10*time.Second, "kill-server"); err != nil {
			return "", err
		}
		_, err := m.startADBServer(ctx)
		return "端末の画面でUSBデバッグを許可してください", err
	}
	found := false
	for _, current := range m.IOSDevices(ctx) {
		if current.ID == d.ID {
			found = true
		}
	}
	if !found {
		return "", errors.New("端末が接続されていません")
	}
	b, se, err := m.IOS(ctx, d, 30*time.Second, false, "devmode", "enable")
	message := string(b) + se
	if strings.Contains(message, "Developer Mode menu has been revealed") {
		return "設定に開発者モードの項目を表示しました。端末の設定から有効にしてください", nil
	}
	jsonLines([]byte(message), func(obj map[string]json.RawMessage) {
		level := strings.ToLower(jsonString(obj, "level"))
		if level == "error" || level == "fatal" {
			err = fmt.Errorf("%s", jsonString(obj, "msg"))
		}
	})
	if err != nil {
		return "", fmt.Errorf("開発者モードを有効化できませんでした: %w", err)
	}
	return "端末の再起動後、開発者モードの確認画面で有効化してください", nil
}
func (m *Manager) Cleanup(ctx context.Context) {
	// Agent mode MUST be off here: otherwise stopping an absent tunnel starts a new one (LOCAL-030).
	m.run(ctx, 5*time.Second, "go-ios", false, "tunnel", "stopagent")
	m.ADB(ctx, 5*time.Second, "kill-server")
}
func (m *Manager) endpoint(ctx context.Context, d Device) string {
	out, _, _ := m.run(ctx, 5*time.Second, "go-ios", true, "tunnel", "ls")
	var entries []struct {
		UDID    string `json:"udid"`
		Address string `json:"address"`
		Port    int    `json:"rsdPort"`
	}
	for _, line := range strings.Split(string(out), "\n") {
		if json.Unmarshal([]byte(line), &entries) == nil && len(entries) > 0 {
			break
		}
	}
	for _, e := range entries {
		if e.UDID == d.ID && e.Address != "" && e.Port > 0 {
			return fmt.Sprintf("%s:%d", e.Address, e.Port)
		}
	}
	return ""
}
func (m *Manager) recoverTunnel(ctx context.Context, d Device, reason string) bool {
	old := m.endpoint(ctx, d)
	stale := strings.Contains(strings.ToLower(reason), "could not connect to rsd")
	if stale {
		m.Log("iOSの古い接続を解消しています…")
		m.run(ctx, 5*time.Second, "go-ios", false, "tunnel", "stopagent")
	} else if old != "" {
		return false
	}
	m.Log("iOSトンネルの起動を待っています…")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && pause(ctx, 500*time.Millisecond) {
		ep := m.endpoint(ctx, d)
		if ep != "" && (!stale || ep != old) {
			return true
		}
	}
	return false
}
