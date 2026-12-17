// 仕様: docs/spec/capture-performance.md#android取得時間の内訳と継続時の変化
package device

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
)

// A single exec.Cmd stdout copier calls Write serially; inspect only after Wait.
type timedScreenOutput struct {
	data        bytes.Buffer
	first, last time.Time
}

// 仕様: docs/spec/capture-performance.md#android取得時間の内訳と継続時の変化（可逆圧縮）
func TestLiveAndroidCompression(t *testing.T) {
	if os.Getenv("OMNISHOT_PERF_ANDROID_COMPRESSION") != "1" {
		t.Skip("set OMNISHOT_PERF_ANDROID_COMPRESSION=1 with a prepared USB Android device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	bin := t.TempDir()
	if err := bundle.ExtractTools(bin); err != nil {
		t.Fatal(err)
	}
	config, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Bin: bin, Config: config, Log: func(string) {}}
	ds := m.Android(ctx, true)
	if len(ds) != 1 || ds[0].State != "device" {
		t.Fatal("connect exactly one authorized USB Android device")
	}
	width, height, rawSize := 0, 0, 0
	for index, compressed := range []bool{false, true, true, false, false, true} {
		args := []string{"-s", ds[0].ID, "exec-out", "screencap"}
		if compressed {
			args = []string{"-s", ds[0].ID, "exec-out", "sh", "-c", "screencap | gzip -1"}
		}
		start := time.Now()
		out, stderr, err := m.ADB(ctx, 10*time.Second, args...)
		received := time.Now()
		if err != nil || stderr != "" {
			t.Fatal("compression control failed (details suppressed)")
		}
		wireBytes := len(out)
		if compressed {
			reader, err := gzip.NewReader(bytes.NewReader(out))
			if err != nil {
				t.Fatal("compressed output is not gzip")
			}
			out, err = io.ReadAll(io.LimitReader(reader, 160_000_017))
			closeErr := reader.Close()
			if err != nil || closeErr != nil || len(out) > 160_000_016 {
				t.Fatal("could not expand compressed screen")
			}
		}
		img, err := rawImage(out)
		ended := time.Now()
		if err != nil {
			t.Fatal("could not decode control screen")
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if index == 0 {
			width, height, rawSize = w, h, len(out)
		} else if w != width || h != height || len(out) != rawSize {
			t.Fatal("screen dimensions or raw size changed")
		}
		data, err := json.Marshal(map[string]any{"trial": index + 1, "gzip": compressed,
			"wire_bytes": wireBytes, "raw_bytes": len(out), "width": w, "height": h,
			"command_ms":       float64(received.Sub(start)) / 1e6,
			"expand_decode_ms": float64(ended.Sub(received)) / 1e6,
			"total_ms":         float64(ended.Sub(start)) / 1e6})
		if err != nil {
			t.Fatal(err)
		}
		t.Log("COMPRESSION " + string(data))
	}
}

func (w *timedScreenOutput) Write(p []byte) (int, error) {
	if w.first.IsZero() && len(p) > 0 {
		w.first = time.Now()
	}
	n, err := w.data.Write(p)
	if n > 0 {
		w.last = time.Now()
	}
	return n, err
}

// TestLiveAndroidBreakdown performs read-only diagnostics on an explicitly prepared device.
func TestLiveAndroidBreakdown(t *testing.T) {
	if os.Getenv("OMNISHOT_PERF_ANDROID_BREAKDOWN") != "1" {
		t.Skip("set OMNISHOT_PERF_ANDROID_BREAKDOWN=1 with a prepared USB Android device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	bin := t.TempDir()
	if err := bundle.ExtractTools(bin); err != nil {
		t.Fatal(err)
	}
	config, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Bin: bin, Config: config, Log: func(message string) {
		if strings.Contains(message, "PNG方式") {
			t.Error("unexpected PNG fallback; do not compare raw and PNG timings")
		}
	}}
	ds := m.Android(ctx, true)
	if len(ds) != 1 || ds[0].State != "device" {
		t.Fatal("connect exactly one authorized USB Android device")
	}
	d := ds[0]
	t.Logf("model=%s workers=2 continuous_seconds=40", d.Name)
	logJSON := func(kind string, value any) {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(kind + " " + string(b))
	}
	snapshot := func(stage string) {
		info := map[string]string{"stage": stage}
		b, _, e := m.ADB(ctx, 5*time.Second, "-s", d.ID, "shell", "dumpsys battery")
		if e == nil {
			for _, line := range strings.Split(string(b), "\n") {
				key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
				if ok && (key == "temperature" || key == "level" || key == "status" || key == "USB powered" || key == "AC powered") {
					info[key] = strings.TrimSpace(value)
				}
			}
		} else {
			info["battery"] = "unavailable"
		}
		b, _, e = m.ADB(ctx, 5*time.Second, "-s", d.ID, "shell", "cat /proc/loadavg")
		fields := strings.Fields(string(b))
		if e == nil && len(fields) >= 3 {
			info["loadavg_1_5_15min"] = strings.Join(fields[:3], " ")
		} else {
			info["loadavg"] = "unavailable"
		}
		logJSON("STATE", info)
	}
	controls := func(stage string) {
		for round := 0; round < 3; round++ {
			for offset := 0; offset < 3; offset++ {
				kind := (round + offset) % 3
				name := []string{"noop", "capture_discard", "capture_transfer"}[kind]
				args := []string{"-s", d.ID, "exec-out", "true"}
				if kind == 1 {
					args = []string{"-s", d.ID, "exec-out", "sh", "-c", "screencap >/dev/null && printf OMNISHOT_CAPTURE_OK"}
				} else if kind == 2 {
					args = []string{"-s", d.ID, "exec-out", "screencap"}
				}
				callCtx, done := context.WithTimeout(ctx, 10*time.Second)
				out := &timedScreenOutput{}
				start := time.Now()
				cmd := m.command(callCtx, "adb", false, args...)
				cmd.Stdout = out
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				startErr := cmd.Start()
				started := time.Now()
				if startErr != nil {
					done()
					t.Fatal("could not start diagnostic ADB command")
				}
				waitErr := cmd.Wait()
				ended := time.Now()
				done()
				if waitErr != nil {
					t.Fatalf("diagnostic command failed: %s (details suppressed)", name)
				}
				if kind == 1 && (out.data.String() != "OMNISHOT_CAPTURE_OK" || stderr.Len() != 0) {
					t.Fatal("capture-only control did not confirm successful screen acquisition")
				}
				values := map[string]any{"stage": stage, "kind": name, "round": round + 1,
					"start_ms":   float64(started.Sub(start)) / 1e6,
					"command_ms": float64(ended.Sub(start)) / 1e6, "bytes": out.data.Len()}
				if !out.first.IsZero() {
					values["first_byte_ms"] = float64(out.first.Sub(start)) / 1e6
					values["receive_span_ms"] = float64(out.last.Sub(out.first)) / 1e6
					values["tail_ms"] = float64(ended.Sub(out.last)) / 1e6
				}
				if kind == 2 {
					decodeStart := time.Now()
					img, err := rawImage(out.data.Bytes())
					values["decode_ms"] = float64(time.Since(decodeStart)) / 1e6
					if err != nil {
						t.Fatal("could not decode raw control frame")
					}
					values["resolution"] = fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy())
				}
				logJSON("CONTROL", values)
			}
		}
	}
	snapshot("before")
	controls("before")
	func() {
		runCtx, stop := context.WithCancel(ctx)
		s := &Stream{cancel: stop, done: make(chan struct{})}
		go func() { defer close(s.done); m.androidStreamWorkers(runCtx, s, d, 2) }()
		defer s.Close()
		latest := func() Frame {
			f, err := s.Latest()
			if err != nil {
				t.Fatal("continuous screen acquisition failed (details suppressed)")
			}
			return f
		}
		for latest().Image == nil {
			if !pause(runCtx, 5*time.Millisecond) {
				t.Fatal("no initial frame")
			}
		}
		if !pause(runCtx, 2*time.Second) {
			t.Fatal("warmup interrupted")
		}
		previous := latest()
		previous.Image = nil
		for segment := 1; segment <= 4; segment++ {
			var acquisition, cadence []time.Duration
			var missed uint64
			until := time.Now().Add(10 * time.Second)
			for time.Now().Before(until) {
				if !pause(runCtx, 2*time.Millisecond) {
					t.Fatal("measurement interrupted")
				}
				f := latest()
				if f.Image == nil || f.Sequence == previous.Sequence {
					continue
				}
				acquisition = append(acquisition, f.ReceivedAt.Sub(f.At))
				if gap := f.Sequence - previous.Sequence; gap == 1 {
					cadence = append(cadence, f.ReceivedAt.Sub(previous.ReceivedAt))
				} else {
					missed += gap - 1
				}
				f.Image = nil
				previous = f
			}
			if len(acquisition) < 2 {
				t.Fatal("too few continuous frames")
			}
			logJSON("CONTINUOUS", map[string]any{"segment": segment, "frames": len(acquisition), "missed": missed,
				"request_to_available": concurrencyStats(acquisition), "delivery_interval": concurrencyStats(cadence)})
		}
	}()
	snapshot("after_continuous")
	controls("after")
	if !pause(ctx, 10*time.Second) {
		t.Fatal("rest interrupted")
	}
	snapshot("after_rest")
}
