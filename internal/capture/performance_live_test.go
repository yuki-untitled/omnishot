// 仕様: docs/spec/capture-performance.md
package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
)

// TestLivePerformance uses a real, still USB screen. It never changes the screen.
func TestLivePerformance(t *testing.T) {
	target := os.Getenv("OMNISHOT_PERF_OS")
	if target == "" {
		t.Skip("set OMNISHOT_PERF_OS=Android or iOS to measure a real USB screen")
	}
	if target != "Android" && target != "iOS" {
		t.Fatal("unsupported OS")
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
	var messagesMu sync.Mutex
	var messages []string
	manager := &device.Manager{Bin: bin, Config: config, Log: func(message string) {
		if strings.Contains(message, "PNG方式") {
			messagesMu.Lock()
			messages = append(messages, message)
			messagesMu.Unlock()
		}
	}}
	// 仕様: docs/spec/capture-performance.md（共有通信サービスは停止しない）
	// Close our stream below; leave the app's ADB server and iOS tunnel available.
	var matches []device.Device
	for _, d := range manager.List(ctx) {
		if d.OS == target {
			matches = append(matches, d)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("connect exactly one %s device; found %d", target, len(matches))
	}
	d, err := manager.Resolve(ctx, matches[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := manager.OpenStream(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var mu sync.Mutex
	var frames []device.Frame
	// Keep timestamps only: the sampler must not retain full-size images.
	sampleCtx, stopSample := context.WithCancel(ctx)
	sampleDone := make(chan struct{})
	go func() {
		defer close(sampleDone)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		var sequence uint64
		for {
			select {
			case <-sampleCtx.Done():
				return
			case <-ticker.C:
				f, _ := stream.Latest()
				if f.Image != nil && f.Sequence != sequence {
					sequence = f.Sequence
					f.Image = nil
					mu.Lock()
					frames = append(frames, f)
					mu.Unlock()
				}
			}
		}
	}()
	defer func() { stopSample(); <-sampleDone }()
	// Resolve startup separately; the controlled trials use an already warm stream.
	warmUntil := time.Now().Add(20 * time.Second)
	var first device.Frame
	for time.Now().Before(warmUntil) {
		first, err = stream.Latest()
		if err != nil {
			t.Fatal(err)
		}
		if first.Image != nil {
			break
		}
		if !wait(ctx, 10*time.Millisecond) {
			t.Fatal(ctx.Err())
		}
	}
	if first.Image == nil {
		t.Fatal("no initial frame")
	}
	t.Logf("device=%s os=%s version=%s resolution=%dx%d settings=dynamic/3 trials=5 warm_stream=true", d.Name, d.OS, d.Version, first.Image.Bounds().Dx(), first.Image.Bounds().Dy())
	for _, interval := range []time.Duration{300 * time.Millisecond, 100 * time.Millisecond} {
		t.Run(fmt.Sprintf("Interval%dms", interval.Milliseconds()), func(t *testing.T) {
			mu.Lock()
			startIndex := len(frames)
			mu.Unlock()
			comparisons, saves, decisions, totals := []time.Duration{}, []time.Duration{}, []time.Duration{}, []time.Duration{}
			// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
			phases := map[string][]time.Duration{}
			var skipped, rejected uint64
			for trial := 0; trial < 5; trial++ {
				store, err := library.New(filepath.Join(t.TempDir(), "captures"))
				if err != nil {
					t.Fatal(err)
				}
				engine := New(nil, store, func(string) {}, func() {})
				engine.Configure(Config{Mode: "動的", Interval: interval, Frames: 3})
				engine.session = store.Begin()
				trialCtx, endTrial := context.WithTimeout(ctx, 20*time.Second)
				var baseline time.Time
				saved := false
				engine.Trace = func(event Timing) {
					switch event.Stage {
					case "save_wait", "png", "metadata", "notify":
						phases[event.Stage] = append(phases[event.Stage], event.Duration)
					case "observe":
						skipped += event.Skipped
						rejected = event.Rejected
						phases["publication_age"] = append(phases["publication_age"], event.At.Sub(event.ReceivedAt))
					}
					switch event.Stage {
					case "compare":
						comparisons = append(comparisons, event.Duration)
						if !event.Comparable || event.Changed {
							baseline = event.At
						}
					case "decision":
						if !baseline.IsZero() {
							decisions = append(decisions, event.At.Sub(baseline))
						}
					case "save":
						saves = append(saves, event.Duration)
						if !baseline.IsZero() {
							totals = append(totals, event.At.Sub(baseline))
						}
						saved = true
						endTrial()
					}
				}
				consumeErr := engine.consume(trialCtx, stream, d)
				endTrial()
				if !saved {
					t.Fatalf("trial %d did not capture (keep screen still): %v", trial+1, consumeErr)
				}
			}
			mu.Lock()
			observed := append([]device.Frame(nil), frames[startIndex:]...)
			mu.Unlock()
			cadence, acquisition := []time.Duration{}, []time.Duration{}
			var missed uint64
			for i, f := range observed {
				if target == "Android" {
					acquisition = append(acquisition, f.ReceivedAt.Sub(f.At))
				}
				if i > 0 {
					gap := f.Sequence - observed[i-1].Sequence
					if gap == 1 {
						cadence = append(cadence, f.ReceivedAt.Sub(observed[i-1].ReceivedAt))
					} else {
						missed += gap - 1
					}
				}
			}
			result := map[string]any{"os": target, "interval_ms": interval.Milliseconds(), "trials": len(saves), "observed_frames": len(observed), "unobserved_frames": missed, "delivery_interval": timingStats(cadence), "compare": timingStats(comparisons), "save": timingStats(saves), "baseline_to_decision": timingStats(decisions), "baseline_to_saved": timingStats(totals)}
			for stage, durations := range phases {
				result[stage] = timingStats(durations)
			}
			result["engine_skipped_frames"] = skipped
			result["rejected_frames_total"] = rejected
			if target == "Android" {
				result["request_to_available"] = timingStats(acquisition)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			t.Log("PERF " + string(data))
		})
	}
	messagesMu.Lock()
	defer messagesMu.Unlock()
	for _, message := range messages {
		t.Log(message)
	}
}

// 仕様: docs/spec/capture-performance.md（少数標本のp95は順位法で示す）
func timingStats(values []time.Duration) map[string]any {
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
	return map[string]any{"n": len(sorted), "mean_ms": float64(sum) / float64(len(sorted)) / 1e6, "median_ms": median / 1e6, "p95_ms": float64(sorted[(95*len(sorted)+99)/100-1]) / 1e6}
}
