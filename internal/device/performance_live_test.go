// 仕様: docs/spec/capture-performance.md#androidの並列取得の比較
package device

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
)

// TestLiveAndroidConcurrency measures the production acquisition path, without saving images.
func TestLiveAndroidConcurrency(t *testing.T) {
	runLiveAndroidConcurrency(t, false)
}

// 仕様: docs/spec/capture-performance.md#androidの2並列可逆圧縮比較
func TestLiveAndroidCompressionConcurrency(t *testing.T) {
	runLiveAndroidConcurrency(t, true)
}

// 仕様: docs/spec/capture-performance.md#androidの並列取得の比較、#androidの2並列可逆圧縮比較
func runLiveAndroidConcurrency(t *testing.T, compareCompression bool) {
	t.Helper()
	env := "OMNISHOT_PERF_ANDROID_CONCURRENCY"
	if compareCompression {
		env = "OMNISHOT_PERF_ANDROID_COMPRESSION_CONCURRENCY"
	}
	if os.Getenv(env) != "1" {
		t.Skip("set " + env + "=1 after preparing one still USB Android screen")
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
	var fallbacks atomic.Int64
	m := &Manager{Bin: bin, Config: config, Log: func(message string) {
		if strings.Contains(message, "PNG方式") || strings.Contains(message, "無圧縮方式") {
			fallbacks.Add(1)
		}
	}}
	devices := m.Android(ctx, true)
	if len(devices) != 1 || devices[0].State != "device" {
		t.Fatal("connect exactly one authorized USB Android device")
	}
	d := devices[0]
	// Do not log the USB serial, or stop the shared ADB server used by the app.
	t.Logf("os=Android model=%s condition_order=1,2,2,1,1,2 compare_compression=%t warmup_seconds=2 sample_seconds=10", d.Name, compareCompression)
	type samples struct {
		acquisition, cadence []time.Duration
		missed               uint64
	}
	all := map[int]*samples{1: {}, 2: {}}
	width, height := 0, 0
	logSamples := func(scope string, condition int, values *samples, warnings int64) {
		workers := condition
		if compareCompression {
			workers = 2
		}
		data, marshalErr := json.Marshal(map[string]any{
			"scope": scope, "workers": workers, "observed_frames": len(values.acquisition),
			"gzip":              compareCompression && condition == 2,
			"unobserved_frames": values.missed, "mode_fallbacks": warnings,
			"request_to_available": concurrencyStats(values.acquisition),
			"delivery_interval":    concurrencyStats(values.cadence),
		})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		t.Log("CONCURRENCY " + string(data))
	}
	warnings := map[int]int64{}
	for index, condition := range []int{1, 2, 2, 1, 1, 2} {
		workers := condition
		compressed := compareCompression && condition == 2
		if compareCompression {
			workers = 2
		}
		if !t.Run(fmt.Sprintf("Run%dWorkers%dGzip%t", index+1, workers, compressed), func(t *testing.T) {
			runCtx, stop := context.WithTimeout(ctx, 25*time.Second)
			s := &Stream{cancel: stop, done: make(chan struct{})}
			go func() {
				defer close(s.done)
				if compressed {
					m.runAndroidStream(runCtx, s, d, 2, androidGzip, m.ADB)
				} else {
					m.androidStreamWorkers(runCtx, s, d, workers)
				}
			}()
			defer s.Close()
			before := fallbacks.Load()
			latest := func() Frame {
				f, streamErr := s.Latest()
				if streamErr != nil {
					// The error can contain a device identifier; keep live logs anonymous.
					t.Fatal("screen acquisition failed")
				}
				return f
			}
			var first Frame
			for first.Image == nil {
				if !pause(runCtx, 5*time.Millisecond) {
					t.Fatal("timed out waiting for the first frame")
				}
				first = latest()
			}
			w, h := first.Image.Bounds().Dx(), first.Image.Bounds().Dy()
			if width == 0 {
				width, height = w, h
				t.Logf("resolution=%dx%d", width, height)
			} else if width != w || height != h {
				t.Fatal("screen resolution changed between conditions")
			}
			first.Image = nil
			if !pause(runCtx, 2*time.Second) {
				t.Fatal("warmup interrupted")
			}
			previous := latest()
			previous.Image = nil
			values := &samples{}
			until := time.Now().Add(10 * time.Second)
			for time.Now().Before(until) {
				if !pause(runCtx, 2*time.Millisecond) {
					t.Fatal("measurement interrupted")
				}
				f := latest()
				if f.Image == nil || f.Sequence == previous.Sequence {
					continue
				}
				if f.Image.Bounds().Dx() != width || f.Image.Bounds().Dy() != height {
					t.Fatal("screen resolution changed during measurement")
				}
				values.acquisition = append(values.acquisition, f.ReceivedAt.Sub(f.At))
				if gap := f.Sequence - previous.Sequence; gap == 1 {
					values.cadence = append(values.cadence, f.ReceivedAt.Sub(previous.ReceivedAt))
				} else {
					values.missed += gap - 1
				}
				f.Image = nil
				previous = f
			}
			if len(values.acquisition) < 2 {
				t.Fatal("too few frames for comparison")
			}
			warningCount := fallbacks.Load() - before
			if compareCompression && warningCount != 0 {
				t.Fatal("acquisition fallback invalidates the compression comparison")
			}
			warnings[condition] += warningCount
			logSamples(fmt.Sprintf("run%d", index+1), condition, values, warningCount)
			all[condition].acquisition = append(all[condition].acquisition, values.acquisition...)
			all[condition].cadence = append(all[condition].cadence, values.cadence...)
			all[condition].missed += values.missed
		}) {
			t.Fatal("comparison aborted; no conclusion from incomplete runs")
		}
	}
	for _, workers := range []int{1, 2} {
		logSamples("aggregate", workers, all[workers], warnings[workers])
	}
}

// 仕様: docs/spec/capture-performance.md（順位法のp95。標本そのものは保持・出力しない）
func concurrencyStats(values []time.Duration) map[string]any {
	if len(values) == 0 {
		return map[string]any{"n": 0}
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var sum time.Duration
	for _, value := range sorted {
		sum += value
	}
	median := float64(sorted[len(sorted)/2])
	if len(sorted)%2 == 0 {
		median = (float64(sorted[len(sorted)/2-1]) + median) / 2
	}
	return map[string]any{"n": len(sorted), "mean_ms": float64(sum) / float64(len(sorted)) / 1e6,
		"median_ms": median / 1e6, "p95_ms": float64(sorted[(95*len(sorted)+99)/100-1]) / 1e6}
}
