// 仕様: docs/spec/capture-performance.md#受入基準
package capture

import (
	"github.com/yuki-untitled/omnishot/internal/device"
	"testing"
	"time"
)

func TestTimingPreservesThreeFreshComparisons(t *testing.T) {
	engine, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
	var events []Timing
	engine.Trace = func(event Timing) { events = append(events, event) }
	a := solid(8, 8, 0)
	runFrames(t, engine, []device.Frame{frame(1, a), frame(2, a), frame(2, a), frame(3, a), frame(4, a)}, nil)
	want := []string{"observe", "compare", "observe", "compare", "observe", "compare", "observe", "compare", "decision", "png", "save_wait", "metadata", "save", "notify"}
	if len(events) != len(want) {
		t.Fatalf("events: %v", events)
	}
	for i, event := range events {
		if event.Stage != want[i] || event.At.IsZero() || event.Duration < 0 {
			t.Fatalf("event %d: %+v", i, event)
		}
	}
	if events[1].Comparable || events[7].Sequence != 4 || events[8].At.Before(events[7].At) || events[12].At.Before(events[8].At) || events[13].At.Before(events[12].At) {
		t.Fatal("measurement boundaries changed")
	}
	if len(engine.Store.SessionFiles(engine.session)) != 1 {
		t.Fatal("measurement changed capture count")
	}
}

func TestTimingStatistics(t *testing.T) {
	for _, tc := range []struct {
		values            []time.Duration
		mean, median, p95 float64
	}{
		{[]time.Duration{5 * time.Millisecond, time.Millisecond, 3 * time.Millisecond}, 3, 3, 5},
		{[]time.Duration{4 * time.Millisecond, time.Millisecond, 3 * time.Millisecond, 2 * time.Millisecond}, 2.5, 2.5, 4},
	} {
		got := timingStats(tc.values)
		if got["mean_ms"] != tc.mean || got["median_ms"] != tc.median || got["p95_ms"] != tc.p95 {
			t.Fatalf("statistics: %v", got)
		}
	}
	if timingStats(nil)["n"] != 0 {
		t.Fatal("empty samples must remain empty")
	}
}

// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
func TestObservationCountsOnlySkippedPublishedFrames(t *testing.T) {
	e, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
	var observations []Timing
	e.Trace = func(v Timing) {
		if v.Stage == "observe" {
			observations = append(observations, v)
		}
	}
	now := time.Now()
	img := solid(8, 8, 0)
	frames := []device.Frame{{Image: img, Sequence: 10, At: now.Add(-time.Second), ReceivedAt: now}, {Image: img, Sequence: 13, At: now, ReceivedAt: now}, {Image: img, Sequence: 13}, {Image: img, Sequence: 14}}
	runFrames(t, e, frames, nil)
	if len(observations) != 3 || observations[0].Skipped != 0 || observations[1].Skipped != 2 || observations[2].Skipped != 0 {
		t.Fatalf("incorrect skips: %+v", observations)
	}
	if !observations[0].RequestedAt.Equal(frames[0].At) || !observations[0].ReceivedAt.Equal(now) {
		t.Fatal("acquisition boundaries lost")
	}
}
