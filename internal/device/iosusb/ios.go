// 仕様: docs/spec/ios-usb-integration.md
package iosusb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver"
	"github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/amfi"
	dtx "github.com/danielpaulus/go-ios/ios/dtx_codec"
	"github.com/danielpaulus/go-ios/ios/golog"
	"github.com/danielpaulus/go-ios/ios/imagemounter"
	"github.com/danielpaulus/go-ios/ios/tunnel"
)

var (
	ErrDisconnected       = errors.New("選択した端末が接続されていません。ケーブルを確認してください")
	ErrInvalidFrame       = errors.New("iPhoneから有効な画像を受信できません")
	firstUserspaceVersion = semver.MustParse("17.4.1")
)

// Device and Capture keep the underlying library out of the caller's API.
type Device struct {
	ID, Name, Version string
	DeveloperMode     *bool
}

type Capture struct {
	channel *dtx.Channel
	close   func()
	once    sync.Once
}

func init() {
	// The upstream logger includes device identifiers in errors and diagnostics.
	golog.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func usbRequest[T any](ctx context.Context, request func(*ios.UsbMuxConnection) (T, error)) (T, error) {
	var zero T
	network, address, _ := strings.Cut(ios.GetUsbmuxdSocket(), "://")
	conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
	if err != nil {
		return zero, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	result, err := request(ios.NewUsbMuxConnection(ios.NewDeviceConnectionWithConn(conn)))
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return result, err
}

func usbDevices(ctx context.Context) ([]ios.DeviceEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return usbRequest(ctx, func(mux *ios.UsbMuxConnection) ([]ios.DeviceEntry, error) {
		list, err := mux.ListDevices()
		return list.DeviceList, err
	})
}

func readDevice(ctx context.Context, entry ios.DeviceEntry) (Device, error) {
	return usbRequest(ctx, func(mux *ios.UsbMuxConnection) (Device, error) {
		pair, err := mux.ReadPair(entry.Properties.SerialNumber)
		if err != nil {
			return Device{}, err
		}
		conn, err := mux.ConnectLockdown(entry.DeviceID)
		if err != nil {
			return Device{}, err
		}
		if _, err := conn.StartSession(pair); err != nil {
			return Device{}, err
		}
		defer conn.Close()
		values, err := conn.GetValues()
		return Device{Name: values.Value.DeviceName, Version: values.Value.ProductVersion}, err
	})
}

func Find(ctx context.Context, selected string, withSetup bool) ([]Device, error) {
	entries, err := usbDevices(ctx)
	if err != nil {
		return nil, err
	}
	devices := make([]Device, 0, len(entries))
	seen := make(map[string]bool)
	for _, entry := range entries {
		id := entry.Properties.SerialNumber
		if entry.Properties.ConnectionType != "USB" || id == "" || seen[id] || (selected != "" && id != selected) {
			continue
		}
		if ctx.Err() != nil {
			return devices, ctx.Err()
		}
		seen[id] = true
		check, cancel := context.WithTimeout(ctx, 3*time.Second)
		info, _ := readDevice(check, entry)
		info.ID = id
		if withSetup {
			version, err := semver.NewVersion(info.Version)
			if err == nil && version.LessThan(ios.IOS16()) {
				ready := true
				info.DeveloperMode = &ready
			} else if err == nil {
				enabled, err := call(check, func() (bool, error) {
					return imagemounter.IsDevModeEnabled(entry)
				}, nil)
				if err == nil {
					info.DeveloperMode = &enabled
				}
			}
		}
		cancel()
		devices = append(devices, info)
	}
	return devices, nil
}

func selectedDevice(ctx context.Context, id string) (ios.DeviceEntry, error) {
	entries, err := usbDevices(ctx)
	if err != nil {
		return ios.DeviceEntry{}, errors.New("iPhoneのUSB接続サービスを利用できません")
	}
	for _, entry := range entries {
		if entry.Properties.ConnectionType == "USB" && id != "" && entry.Properties.SerialNumber == id {
			return entry, nil
		}
	}
	return ios.DeviceEntry{}, ErrDisconnected
}

func EnableDeveloperMode(ctx context.Context, id string) (string, error) {
	entry, err := selectedDevice(ctx, id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	device, err := readDevice(ctx, entry)
	if err != nil {
		return "", errors.New("iPhoneのロックを解除し、コンピュータを信頼してください")
	}
	version, err := semver.NewVersion(device.Version)
	if err != nil {
		return "", errors.New("iOSのバージョンを確認できません")
	}
	if version.LessThan(ios.IOS16()) {
		return "", errors.New("デベロッパモードはiOS 16以降で利用できます")
	}
	return call(ctx, func() (string, error) {
		if enabled, err := imagemounter.IsDevModeEnabled(entry); err == nil && enabled {
			return "デベロッパモードはすでにオンです", nil
		}
		conn, err := amfi.New(entry)
		if err != nil {
			return "", errors.New("デベロッパモードに接続できません。ロックと信頼の設定を確認してください")
		}
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return "", err
		}
		enableErr := conn.EnableDevMode()
		_ = conn.Close()
		if enableErr == nil {
			return "iPhoneが再起動します。再起動後、表示される「オンにする」を押してください", nil
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		reveal, err := amfi.New(entry)
		if err != nil {
			return "", errors.New("デベロッパモードに接続できません。ロックと信頼の設定を確認してください")
		}
		defer reveal.Close()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := reveal.RevealDevMode(); err != nil {
			return "", errors.New("デベロッパモードの項目を表示できません。iPhoneをロック解除した状態で再接続してください")
		}
		return "iPhoneの「設定」＞「プライバシーとセキュリティ」の「デベロッパモード」をオンにして、再起動してください", nil
	}, nil)
}

// The library exposes a context for requests, but some connection setup and
// device queries are synchronous. Close a connection that completes after cancellation.
func call[T any](ctx context.Context, operation func() (T, error), discard func(T)) (T, error) {
	type response struct {
		value T
		err   error
	}
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	result := make(chan response)
	go func() {
		value, err := operation()
		select {
		case result <- response{value, err}:
		case <-ctx.Done():
			if discard != nil {
				discard(value)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case reply := <-result:
		if err := ctx.Err(); err != nil {
			if discard != nil {
				discard(reply.value)
			}
			return zero, err
		}
		return reply.value, reply.err
	}
}

func Open(ctx context.Context, id, version string) (*Capture, error) {
	entry, err := selectedDevice(ctx, id)
	if err != nil {
		return nil, err
	}
	if version == "" {
		device, err := readDevice(ctx, entry)
		if err != nil {
			return nil, errors.New("iPhoneのロックを解除し、コンピュータを信頼してください")
		}
		version = device.Version
	}
	return call(ctx, func() (*Capture, error) {
		return openCapture(ctx, entry, version)
	}, func(c *Capture) {
		if c != nil {
			c.Close()
		}
	})
}

func openCapture(ctx context.Context, entry ios.DeviceEntry, version string) (_ *Capture, resultErr error) {
	osVersion, err := semver.NewVersion(version)
	if err != nil {
		return nil, errors.New("iOSのバージョンを確認できません")
	}
	var conn *dtx.Connection
	var closeTunnel func() error
	if osVersion.LessThan(ios.IOS17()) {
		conn, err = dtx.NewUsbmuxdConnection(entry, "com.apple.instruments.remoteserver")
		if err != nil && ctx.Err() == nil {
			conn, err = dtx.NewUsbmuxdConnection(entry, "com.apple.instruments.remoteserver.DVTSecureSocketProxy")
		}
		if err != nil {
			return nil, errors.New("iPhoneの撮影サービスを開けません。ロック・信頼と開発者用イメージの準備を確認してください")
		}
	} else {
		if osVersion.LessThan(firstUserspaceVersion) {
			return nil, errors.New("このiPhoneで撮影するにはiOS 17.4.1以降に更新してください")
		}
		entry, closeTunnel, err = openTunnel(ctx, entry)
		if err != nil {
			return nil, err
		}
		defer func() {
			if resultErr != nil {
				_ = closeTunnel()
			}
		}()
		conn, err = dtx.NewTunnelConnection(entry, "com.apple.instruments.dtservicehub")
		if err != nil {
			return nil, errors.New("iPhoneの撮影サービスを開けません。ロック・信頼とデベロッパモードを確認してください")
		}
	}
	closeCapture := func() {
		conn.Close()
		if closeTunnel != nil {
			_ = closeTunnel()
		}
	}
	if err := ctx.Err(); err != nil {
		conn.Close()
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	channel := conn.RequestChannelIdentifier("com.apple.instruments.server.services.screenshot", dispatcher{conn})
	stop()
	if err := ctx.Err(); err != nil {
		conn.Close()
		return nil, err
	}
	return &Capture{channel: channel, close: closeCapture}, nil
}

func openTunnel(ctx context.Context, entry ios.DeviceEntry) (ios.DeviceEntry, func() error, error) {
	if err := ctx.Err(); err != nil {
		return entry, nil, err
	}
	// The pinned go-ios API opens its own listener and requires a port up front.
	slot, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return entry, nil, errors.New("撮影用のローカルポートを確保できません")
	}
	port := slot.Addr().(*net.TCPAddr).Port
	_ = slot.Close()
	live, err := tunnel.ConnectUserSpaceTunnelLockdown(entry, port)
	if err != nil {
		return entry, nil, errors.New("撮影用の接続を確立できません。iPhoneのロック・信頼とデベロッパモードを確認してください")
	}
	entry.Address = live.Address
	entry.UserspaceTUN, entry.UserspaceTUNHost, entry.UserspaceTUNPort = true, "127.0.0.1", port
	if err := ctx.Err(); err != nil {
		_ = live.Close()
		return entry, nil, err
	}
	rsd, err := ios.NewWithAddrPortDevice(entry.Address, live.RsdPort, entry)
	if err == nil {
		stop := context.AfterFunc(ctx, func() { _ = rsd.Close() })
		entry.Rsd, err = rsd.Handshake()
		stop()
		_ = rsd.Close()
	}
	if err != nil || ctx.Err() != nil {
		_ = live.Close()
		return entry, nil, errors.New("撮影サービスを検出できません。iPhoneを再接続してください")
	}
	return entry, live.Close, nil
}

type dispatcher struct{ conn *dtx.Connection }

func (d dispatcher) Dispatch(message dtx.Message) { dtx.SendAckIfNeeded(d.conn, message) }

func (c *Capture) Close() { c.once.Do(c.close) }

func (c *Capture) Screenshot(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, c.Close)
	defer stop()
	message, err := c.channel.MethodCallWithContext(ctx, "takeScreenshot")
	if err != nil {
		return nil, fmt.Errorf("iPhoneの画面を受信できません: %w", err)
	}
	if len(message.Payload) == 0 {
		return nil, ErrInvalidFrame
	}
	payload, ok := message.Payload[0].([]byte)
	if !ok || len(payload) == 0 {
		return nil, ErrInvalidFrame
	}
	return payload, ctx.Err()
}
