// 仕様: docs/spec/android-direct-connection.md
package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/yuki-untitled/omnishot/internal/device/usbadb"
)

const adbServerAddress = "127.0.0.1:5037"

type androidDirect struct {
	mu     sync.Mutex
	active *adbUSBConnection
	mode   string
}

type adbUSBConnection struct {
	serial string
	banner string
	link   usbadb.Link
	conn   *usbadb.Conn
}

func (u *adbUSBConnection) close() {
	u.conn.Close(u.link.Abort)
	u.link.Close()
}

// 仕様: docs/spec/android-direct-connection.md#配布物
func (m *Manager) EnableAndroidDirect() {
	if usbadb.Supported {
		m.androidDirect = &androidDirect{}
	}
}

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func dialADBServer(ctx context.Context) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp4", adbServerAddress)
	if errors.Is(err, adbServerConnectionRefused) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ローカルのADBサーバーへの接続を確認できませんでした: %w", err)
	}
	return conn, nil
}

func (m *Manager) reportAndroidMode(mode string) {
	direct := m.androidDirect
	changed := direct.mode != mode
	direct.mode = mode
	if changed && m.Log != nil {
		m.Log("Androidの接続方法: " + mode)
	}
}

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func (m *Manager) requestAndroidDirect(ctx context.Context, timeout time.Duration, args ...string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if len(args) == 2 && args[0] == "devices" && args[1] == "-l" {
		out, err := m.listAndroidDirect(ctx)
		return out, "", err
	}
	serial, service, limit, err := adbCaptureRequest(args)
	if err != nil {
		return nil, "", err
	}
	direct := m.androidDirect
	direct.mu.Lock()
	defer direct.mu.Unlock()
	if active := direct.active; active != nil {
		if active.serial != serial {
			return nil, "", errors.New("撮影中のAndroid端末と一致しません")
		}
		out, err := active.conn.Exec(ctx, service, limit)
		return out, "", err
	}
	server, err := dialADBServer(ctx)
	if err != nil {
		return nil, "", err
	}
	if server != nil {
		m.reportAndroidMode("ADBサーバー")
		out, err := readADBServer(ctx, server, serial, service, int64(limit))
		return out, "", err
	}
	m.reportAndroidMode("USB直接接続")
	u, err := m.openADBUSB(ctx, serial)
	if err != nil {
		return nil, "", err
	}
	defer u.close()
	out, err := u.conn.Exec(ctx, service, limit)
	return out, "", err
}

func adbCaptureRequest(args []string) (serial, service string, limit int, err error) {
	if len(args) < 4 || args[0] != "-s" || args[1] == "" {
		return "", "", 0, errors.New("対応していないAndroidの要求です")
	}
	command := strings.Join(args[3:], " ")
	switch {
	case args[2] == "shell" && command == "getprop ro.build.version.release":
		return args[1], "exec:" + command, 4096, nil
	case args[2] == "exec-out" && (command == "screencap" || command == "screencap -p" || command == "sh -c screencap | gzip -1"):
		return args[1], "exec:" + command, 162 << 20, nil
	default:
		return "", "", 0, errors.New("対応していないAndroidの撮影要求です")
	}
}

func (m *Manager) listAndroidDirect(ctx context.Context) ([]byte, error) {
	direct := m.androidDirect
	direct.mu.Lock()
	defer direct.mu.Unlock()
	if direct.active == nil {
		server, err := dialADBServer(ctx)
		if err != nil {
			return nil, err
		}
		if server != nil {
			m.reportAndroidMode("ADBサーバー")
			return readADBServer(ctx, server, "", "host:devices-l", 0)
		}
	}
	m.reportAndroidMode("USB直接接続")
	serials, err := usbadb.Devices()
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	var firstErr error
	for _, serial := range serials {
		if ctx.Err() != nil {
			return []byte(out.String()), ctx.Err()
		}
		if active := direct.active; active != nil && active.serial == serial {
			out.WriteString(adbUSBDeviceLine(serial, "device", active.banner))
			continue
		}
		check, cancel := context.WithTimeout(ctx, 1250*time.Millisecond)
		u, err := m.openADBUSB(check, serial)
		cancel()
		switch {
		case errors.Is(err, usbadb.ErrUnauthorized):
			out.WriteString(adbUSBDeviceLine(serial, "unauthorized", ""))
		case err != nil:
			out.WriteString(adbUSBDeviceLine(serial, "offline", ""))
			if firstErr == nil {
				firstErr = err
			}
		default:
			out.WriteString(adbUSBDeviceLine(serial, "device", u.banner))
			u.close()
		}
	}
	return []byte(out.String()), firstErr
}

func adbUSBDeviceLine(serial, state, banner string) string {
	model := ""
	_, properties, _ := strings.Cut(banner, "::")
	for _, field := range strings.Split(properties, ";") {
		if value, ok := strings.CutPrefix(field, "ro.product.model="); ok {
			model = strings.Join(strings.Fields(value), "_")
			break
		}
	}
	return serial + " " + state + " usb:direct model:" + model + "\n"
}

// 仕様: docs/spec/android-direct-connection.md#端末の許可
func (m *Manager) openADBUSB(ctx context.Context, serial string) (*adbUSBConnection, error) {
	key, err := usbadb.Key(m.Config)
	if err != nil {
		return nil, err
	}
	link, err := usbadb.Open(ctx, serial)
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		link.Abort()
	})
	banner, err := usbadb.Handshake(ctx, link, key)
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		link.Close()
		return nil, err
	}
	return &adbUSBConnection{serial: serial, banner: banner, link: link, conn: usbadb.NewConn(link)}, nil
}

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func (m *Manager) androidStreamRequest(ctx context.Context, serial string) (func(context.Context, time.Duration, ...string) ([]byte, string, error), func(), error) {
	if m.androidDirect == nil {
		return m.ADB, func() {}, nil
	}
	direct := m.androidDirect
	direct.mu.Lock()
	defer direct.mu.Unlock()
	if direct.active != nil {
		return nil, nil, errors.New("AndroidのUSB直接接続で撮影中です")
	}
	server, err := dialADBServer(ctx)
	if err != nil {
		return nil, nil, err
	}
	if server != nil {
		server.Close()
		m.reportAndroidMode("ADBサーバー")
		return func(ctx context.Context, timeout time.Duration, args ...string) ([]byte, string, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			target, service, limit, err := adbCaptureRequest(args)
			if err != nil {
				return nil, "", err
			}
			conn, err := dialADBServer(ctx)
			if err != nil {
				return nil, "", err
			}
			if conn == nil {
				return nil, "", errors.New("ADBサーバーとの接続が切れました")
			}
			out, err := readADBServer(ctx, conn, target, service, int64(limit))
			return out, "", err
		}, func() {}, nil
	}
	m.reportAndroidMode("USB直接接続")
	handshake, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u, err := m.openADBUSB(handshake, serial)
	if err != nil {
		return nil, nil, err
	}
	direct.active = u
	return func(ctx context.Context, timeout time.Duration, args ...string) ([]byte, string, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			target, service, limit, err := adbCaptureRequest(args)
			if err != nil {
				return nil, "", err
			}
			if target != u.serial {
				return nil, "", errors.New("撮影中のAndroid端末と一致しません")
			}
			out, err := u.conn.Exec(ctx, service, limit)
			return out, "", err
		}, func() {
			direct.mu.Lock()
			defer direct.mu.Unlock()
			u.close()
			direct.active = nil
		}, nil
}

func (m *Manager) AndroidAuthorizationMessage(ctx context.Context) (string, error) {
	if m.androidDirect == nil {
		return "adbサーバーを再起動します。Android Studioなど、他のツールと端末の接続も一時的に切れます。続けますか？", nil
	}
	server, err := dialADBServer(ctx)
	if err != nil {
		return "", err
	}
	if server != nil {
		server.Close()
		return "", errors.New("ADBサーバーが起動中です。端末のロックを解除し、USBケーブルを差し直して許可してください")
	}
	return "端末にUSBデバッグの許可を求めます。端末のロックを解除して続けますか？", nil
}

func (m *Manager) authorizeADBUSB(ctx context.Context, serial string) (string, error) {
	direct := m.androidDirect
	direct.mu.Lock()
	defer direct.mu.Unlock()
	if direct.active != nil {
		return "", errors.New("撮影中はUSBデバッグの許可を変更できません。撮影を停止してください")
	}
	if _, err := m.AndroidAuthorizationMessage(ctx); err != nil {
		return "", err
	}
	key, err := usbadb.Key(m.Config)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	link, err := usbadb.Open(ctx, serial)
	if err != nil {
		return "", err
	}
	defer link.Close()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		link.Abort()
	})
	_, err = usbadb.Authorize(ctx, link, key, "OmniShot", func() {
		if m.Log != nil {
			m.Log("端末の画面でUSBデバッグを許可してください")
		}
	})
	if !stop() {
		<-done
	}
	if err != nil {
		return "", errors.New("USBデバッグを許可できませんでした。端末のロックを解除してUSBケーブルを差し直してください")
	}
	return "端末のUSBデバッグが許可されました", nil
}
