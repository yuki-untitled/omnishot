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
	"github.com/yuki-untitled/omnishot/internal/library"
)

// Explicit opt-in: this test reads a real USB device's screen and uses the saved iOS connection configuration.
func TestLiveUSB(t *testing.T) {
	if os.Getenv("OMNISHOT_LIVE_USB") != "1" {
		t.Skip("set OMNISHOT_LIVE_USB=1 to capture a connected USB device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	bin := t.TempDir()
	if err := bundle.ExtractTools(bin); err != nil {
		t.Fatal(err)
	}
	config, err := device.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	manager := &device.Manager{Bin: bin, Config: config, Log: func(message string) { t.Log(message) }}
	// 仕様: docs/spec/native-window.md（通信処理を終了後に残さない）
	// 実機テストも成功・失敗の両方で、起動した通信処理を後始末する。
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		manager.Cleanup(cleanup)
	})
	devices := manager.List(ctx)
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
	t.Run("StoppedManual", func(t *testing.T) {
		if err := engine.Manual(ctx, d.ID); err != nil {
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
		for {
			frame, err := stream.Latest()
			if err != nil {
				t.Fatal(err)
			}
			if frame.Image != nil {
				if first == 0 {
					first = frame.Sequence
				}
				if frame.Sequence > first {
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
			if err := engine.Start(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
			defer engine.Stop()
			deadline := time.NewTimer(20 * time.Second)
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
			if err := engine.Manual(ctx, d.ID); err != nil {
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

}
