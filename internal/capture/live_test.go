// 仕様: docs/spec/manual-capture.md#受入基準、docs/spec/screenshot-capture.md、docs/spec/go-native-migration.md#受入基準
package capture_test

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/internal/capture"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/device/iosusb"
	"github.com/yuki-untitled/omnishot/internal/library"
)

// Explicit opt-in: this test reads a real USB device's screen.
func TestLiveUSB(t *testing.T) {
	if os.Getenv("OMNISHOT_LIVE_USB") != "1" {
		t.Skip("set OMNISHOT_LIVE_USB=1 to capture a connected USB device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	manager := &device.Manager{Log: func(message string) { t.Log(message) }}
	var devices []device.Device
	// 仕様: docs/spec/ios-usb-integration.md#受入基準
	iosOnly := os.Getenv("OMNISHOT_LIVE_USB_IOS_ONLY") == "1"
	androidDirect := bundle.AndroidDirect && !iosOnly
	interactive := (iosOnly && os.Getenv("OMNISHOT_LIVE_USB_IOS_INTERACTIVE") == "1") ||
		(androidDirect && os.Getenv("OMNISHOT_LIVE_USB_ANDROID_INTERACTIVE") == "1")
	if iosOnly {
		devices = manager.IOSDevices(ctx)
		setup, err := iosusb.Find(ctx, "", true)
		if err != nil || len(setup) != 1 || setup[0].DeveloperMode == nil || !*setup[0].DeveloperMode {
			t.Fatalf("expected one USB iPhone with developer mode enabled: %v", err)
		}
	} else {
		config, err := device.ConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		manager.Config = config
		// 仕様: docs/spec/android-direct-connection.md#受入基準
		if androidDirect {
			manager.EnableAndroidDirect()
		} else {
			manager.Bin = t.TempDir()
			if err := bundle.ExtractTools(manager.Bin); err != nil {
				t.Fatal(err)
			}
		}
		// 仕様: docs/spec/native-window.md（通信処理を終了後に残さない）
		t.Cleanup(func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			manager.Cleanup(cleanup)
		})
		if androidDirect {
			devices = manager.Android(ctx, false)
		} else {
			devices = manager.List(ctx)
		}
	}
	if len(devices) != 1 {
		t.Fatalf("connect exactly one USB device; found %d", len(devices))
	}
	d := devices[0]
	t.Logf("USB device: %s, OS %s", d.OS, d.Version)
	store, err := library.New(filepath.Join(t.TempDir(), "captures"))
	if err != nil {
		t.Fatal(err)
	}
	engine := capture.New(manager, store, func(message string) { t.Log(message) }, func() {})
	automaticCount := func() int {
		total := 0
		for _, group := range store.Groups("すべて", false) {
			for _, item := range group.Items {
				if !item.Meta.Manual {
					total++
				}
			}
		}
		return total
	}
	t.Run("StoppedManual", func(t *testing.T) {
		if err := engine.Manual(ctx, d); err != nil {
			t.Fatal(err)
		}
		groups := store.Groups("すべて", false)
		if len(groups) != 1 || len(groups[0].Items) != 1 {
			t.Fatal("manual capture must save exactly one image")
		}
		item := groups[0].Items[0]
		if !item.Meta.Manual || item.Session != 0 || item.Meta.OS != d.OS || item.Meta.DeviceName == "" {
			t.Fatal("manual capture metadata incomplete")
		}
		data, err := store.Read(item.File)
		if err != nil {
			t.Fatal(err)
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if format != "png" || img.Bounds().Dx() != item.Meta.Width || img.Bounds().Dy() != item.Meta.Height {
			t.Fatal("saved PNG dimensions and metadata differ")
		}
		t.Logf("PNG verified: %dx%d, %d bytes", item.Meta.Width, item.Meta.Height, len(data))
	})
	t.Run("StreamAndClose", func(t *testing.T) {
		stream, err := manager.OpenStream(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		deadline := time.NewTimer(15 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		var first uint64
		var sampleUntil time.Time
		for {
			frame, err := stream.Latest()
			if err != nil {
				t.Fatal(err)
			}
			if frame.Image != nil {
				if first == 0 {
					first = frame.Sequence
					sampleUntil = time.Now()
					if iosOnly || androidDirect {
						sampleUntil = sampleUntil.Add(10 * time.Second)
					}
				}
				if frame.Sequence > first && !time.Now().Before(sampleUntil) {
					t.Logf("fresh stream frames verified: %d -> %d, %dx%d", first, frame.Sequence, frame.Image.Bounds().Dx(), frame.Image.Bounds().Dy())
					return
				}
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-deadline.C:
				t.Fatal("no fresh stream frames within 15s")
			case <-tick.C:
			}
		}
	})
	// 仕様: docs/spec/screenshot-capture.md#受入基準、docs/spec/manual-capture.md#受入基準
	for _, mode := range []struct{ name, value string }{{"Dynamic", "動的"}, {"Static", "静的"}} {
		t.Run(mode.name+"ManualAndStop", func(t *testing.T) {
			if (iosOnly || androidDirect) && mode.name == "Static" && !interactive {
				t.Skip("static capture requires changing the device screen after the first frame")
			}
			config := capture.DefaultConfig()
			config.Mode = mode.value
			engine.Configure(config)
			count := func() (int, int) {
				automatic, total := 0, 0
				for _, group := range store.Groups("すべて", false) {
					for _, item := range group.Items {
						total++
						if !item.Meta.Manual {
							automatic++
						}
					}
				}
				return automatic, total
			}
			// 前のモードで保存した画像を、このモードの成功に数えない。
			previousAutomatic, _ := count()
			if err := engine.Start(ctx, d); err != nil {
				t.Fatal(err)
			}
			defer engine.Stop()
			wait := 20 * time.Second
			if interactive && mode.name == "Static" {
				liveWait(t, ctx, 15*time.Second, func() bool { return engine.Progress().Phase == "waiting" })
				t.Log("READY_SCREEN_CHANGE")
				wait = 60 * time.Second
			}
			deadline := time.NewTimer(wait)
			defer deadline.Stop()
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for {
				automatic, _ := count()
				if automatic > previousAutomatic {
					break
				}
				if !engine.Running() {
					t.Fatal("automatic capture stopped before saving")
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-deadline.C:
					t.Fatal("no automatic capture within 20s; keep the device screen still and retry")
				case <-tick.C:
				}
			}
			_, before := count()
			if err := engine.Manual(ctx, d); err != nil {
				t.Fatal(err)
			}
			_, after := count()
			if after != before+1 {
				t.Fatal("manual capture during automatic capture did not add one image")
			}
			started := time.Now()
			engine.Stop()
			if engine.Running() {
				t.Fatal("engine remains running after Stop")
			}
			t.Logf("%s PNG, concurrent manual PNG, and stop verified (stop: %s)", mode.name, time.Since(started).Round(time.Millisecond))
		})
	}
	// 仕様: docs/spec/ios-usb-integration.md#受入基準、docs/spec/android-direct-connection.md#受入基準
	reconnectTest := "IOSUSBReconnect"
	if androidDirect {
		reconnectTest = "AndroidUSBReconnect"
	}
	t.Run(reconnectTest, func(t *testing.T) {
		if !interactive {
			t.Skip("USB reconnect requires the operator to unplug and replug the device")
		}
		dynamic := capture.DefaultConfig()
		dynamic.Mode = "動的"
		engine.Configure(dynamic)
		previous := automaticCount()
		if err := engine.Start(ctx, d); err != nil {
			t.Fatal(err)
		}
		defer engine.Stop()
		liveWait(t, ctx, 15*time.Second, func() bool { return automaticCount() > previous })
		var session int
		for _, group := range store.Groups("すべて", false) {
			for _, item := range group.Items {
				if !item.Meta.Manual && item.Session > session {
					session = item.Session
				}
			}
		}
		before := len(store.SessionFiles(session))
		t.Log("READY_USB_REPLUG")
		if androidDirect {
			liveWait(t, ctx, 75*time.Second, func() bool { return !engine.Running() })
			if len(store.SessionFiles(session)) != before {
				t.Fatal("automatic capture saved an unexpected image after USB disconnect")
			}
			liveWait(t, ctx, 30*time.Second, func() bool {
				for _, found := range manager.Android(ctx, false) {
					if found.ID == d.ID {
						return true
					}
				}
				return false
			})
			if err := engine.Manual(ctx, d); err != nil {
				t.Fatalf("first capture after USB reconnect: %v", err)
			}
			t.Log("first capture after USB reconnect saved in the same app process")
			return
		}
		liveWait(t, ctx, 75*time.Second, func() bool { return engine.Progress().Phase == "reconnecting" })
		liveWait(t, ctx, 30*time.Second, func() bool { return len(store.SessionFiles(session)) > before })
		t.Log("automatic capture resumed in the same session")
	})
}

func liveWait(t *testing.T, ctx context.Context, timeout time.Duration, ready func() bool) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	for !ready() {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-timer.C:
			t.Fatal("timed out waiting for capture")
		case <-poll.C:
		}
	}
}
