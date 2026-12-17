// 仕様: docs/spec/android-compressed-capture.md#採用前の受入確認
package capture

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
)

// Explicit USB measurement. Close only our streams; leave the app and shared ADB server running.
func TestLiveAndroidCompressedCapture(t *testing.T) {
	if os.Getenv("OMNISHOT_PERF_ANDROID_COMPRESSED_CAPTURE") != "1" {
		t.Skip("requires one authorized, still USB Android screen")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	bin := t.TempDir()
	if err := bundle.ExtractTools(bin); err != nil {
		t.Fatal(err)
	}
	config, err := device.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	var fallbacks atomic.Int32
	m := &device.Manager{Bin: bin, Config: config, Log: func(string) { fallbacks.Add(1) }}
	devices := m.Android(ctx, true)
	if len(devices) != 1 || devices[0].State != "device" {
		t.Fatal("connect exactly one authorized USB Android device")
	}
	d := devices[0]
	t.Logf("os=Android model=%s interval_ms=100 stable_comparisons=3 warmup_seconds=2", d.Name)
	totals := map[bool][]time.Duration{}
	saves := map[bool][]time.Duration{}
	width, height := 0, 0
	for index, compressed := range []bool{false, true, true, false, false, true, true, false, false, true} {
		func() {
			stream, err := m.OpenAndroidStreamForMeasurement(ctx, d, compressed)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			deadline := time.Now().Add(15 * time.Second)
			for {
				f, err := stream.Latest()
				if err != nil {
					t.Fatal("screen acquisition failed")
				}
				if f.Image != nil {
					w, h := f.Image.Bounds().Dx(), f.Image.Bounds().Dy()
					if width == 0 {
						width, height = w, h
					}
					if w != width || h != height {
						t.Fatal("resolution changed")
					}
					break
				}
				if time.Now().After(deadline) || !wait(ctx, 10*time.Millisecond) {
					t.Fatal("no initial frame")
				}
			}
			if !wait(ctx, 2*time.Second) {
				t.Fatal(ctx.Err())
			}
			store, err := library.New(filepath.Join(t.TempDir(), "captures"))
			if err != nil {
				t.Fatal(err)
			}
			engine := New(nil, store, func(string) {}, func() {})
			engine.Configure(Config{Mode: "動的", Interval: 100 * time.Millisecond, Frames: 3})
			engine.session = store.Begin()
			trialCtx, end := context.WithTimeout(ctx, 15*time.Second)
			defer end()
			var baseline time.Time
			saved := false
			engine.Trace = func(event Timing) {
				// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
				if event.Stage == "observe" {
					acquisition, age := time.Duration(0), time.Duration(0)
					if !event.RequestedAt.IsZero() && !event.ReceivedAt.IsZero() {
						acquisition = event.ReceivedAt.Sub(event.RequestedAt)
					}
					if !event.ReceivedAt.IsZero() {
						age = event.At.Sub(event.ReceivedAt)
					}
					t.Logf("trial=%d stage=observe sequence=%d acquisition_ms=%.3f publication_age_ms=%.3f skipped=%d rejected_total=%d", index+1, event.Sequence, float64(acquisition)/1e6, float64(age)/1e6, event.Skipped, event.Rejected)
				}
				switch event.Stage {
				case "compare", "save_wait", "png", "metadata", "notify":
					t.Logf("trial=%d stage=%s duration_ms=%.3f failed=%t", index+1, event.Stage, float64(event.Duration)/1e6, event.Failed)
				}
				if event.Stage == "compare" && (!event.Comparable || event.Changed) {
					baseline = event.At
				}
				if event.Stage == "save" && !baseline.IsZero() {
					total := event.At.Sub(baseline)
					totals[compressed] = append(totals[compressed], total)
					saves[compressed] = append(saves[compressed], event.Duration)
					t.Logf("trial=%d compressed=%t baseline_to_saved_ms=%.3f save_ms=%.3f", index+1, compressed, float64(total)/1e6, float64(event.Duration)/1e6)
					saved = true
					end()
				}
			}
			_ = engine.consume(trialCtx, stream, d)
			if !saved {
				t.Fatal("no stable capture; keep the device connected and screen still")
			}
		}()
	}
	if fallbacks.Load() != 0 {
		t.Fatalf("comparison invalid: %d fallbacks", fallbacks.Load())
	}
	// Stopped manual capture still uses PNG and must retain the same resolution.
	manual, err := m.Single(ctx, d)
	if err != nil {
		t.Fatal("stopped manual capture failed")
	}
	if manual.Bounds().Dx() != width || manual.Bounds().Dy() != height {
		t.Fatal("manual capture resolution changed")
	}
	raw, gzip := timingStats(totals[false]), timingStats(totals[true])
	improvement := 100 * (1 - gzip["mean_ms"].(float64)/raw["mean_ms"].(float64))
	accepted := improvement >= 5 && gzip["p95_ms"].(float64) <= raw["p95_ms"].(float64)
	data, err := json.Marshal(map[string]any{"raw": raw, "compressed": gzip, "raw_save": timingStats(saves[false]), "compressed_save": timingStats(saves[true]), "improvement_percent": improvement, "accepted": accepted, "fallbacks": fallbacks.Load(), "width": width, "height": height, "manual_capture": "passed"})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("COMPRESSED_CAPTURE " + string(data))
	if !accepted {
		t.Error("adoption gate failed: keep raw as the default")
	}
}
