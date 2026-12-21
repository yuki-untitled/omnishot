// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較、docs/spec/capture-performance.md#改善段階2〜4の計測
package capture

import (
	"context"
	"errors"
	"github.com/yuki-untitled/omnishot/internal/device"
	"testing"
	"time"
)

type arrivalSource struct {
	requests chan uint64
	frames   chan device.Frame
}

func (s *arrivalSource) Latest() (device.Frame, error) { panic("arrival source must not be polled") }
func (s *arrivalSource) RejectedFrames() uint64        { return 2 }
func (s *arrivalSource) WaitLatest(ctx context.Context, after uint64) (device.Frame, error) {
	select {
	case s.requests <- after:
	case <-ctx.Done():
		return device.Frame{}, ctx.Err()
	}
	select {
	case f := <-s.frames:
		return f, nil
	case <-ctx.Done():
		return device.Frame{}, ctx.Err()
	}
}

func TestArrivalSourcePreservesIntervalAndThreeFreshFrames(t *testing.T) {
	const interval = 20 * time.Millisecond
	e, _ := captureEngine(t, Config{Mode: "動的", Interval: interval, Frames: 3})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	// Progress notifications also arrive before saving; stop only on success.
	e.Changed = func() {
		if e.Progress().LastFile != "" {
			cancel()
		}
	}
	source := &arrivalSource{requests: make(chan uint64), frames: make(chan device.Frame)}
	var observed []Timing
	e.Trace = func(v Timing) {
		if v.Stage == "observe" {
			observed = append(observed, v)
		}
	}
	done := make(chan error, 1)
	go func() { done <- e.consume(ctx, source, device.Device{OS: "Android"}) }()
	img := solid(8, 8, 0)
	previous := uint64(0)
	for _, seq := range []uint64{10, 13, 14, 15} {
		select {
		case after := <-source.requests:
			if after != previous {
				t.Fatalf("waiting after %d, want %d", after, previous)
			}
		case <-ctx.Done():
			t.Fatal("arrival wait not reached")
		}
		f := frame(seq, img)
		f.At = time.Now()
		f.ReceivedAt = f.At
		select {
		case source.frames <- f:
		case <-ctx.Done():
			t.Fatal("frame not consumed")
		}
		previous = seq
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("capture did not stop")
	}
	if len(observed) != 4 || len(e.Store.SessionFiles(e.session)) != 1 {
		t.Fatal("new-frame capture semantics changed")
	}
	for i, v := range observed {
		if v.Rejected != 2 {
			t.Fatal("rejected request count lost")
		}
		if i > 0 && v.At.Sub(observed[i-1].At) < interval {
			t.Fatal("comparison interval shortened")
		}
	}
	if observed[0].Skipped != 0 || observed[1].Skipped != 2 {
		t.Fatal("skips counted incorrectly")
	}
}

func TestArrivalWaitCancellation(t *testing.T) {
	e, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &arrivalSource{requests: make(chan uint64), frames: make(chan device.Frame)}
	done := make(chan error, 1)
	go func() { done <- e.consume(ctx, source, device.Device{}) }()
	select {
	case <-source.requests:
	case <-time.After(time.Second):
		t.Fatal("wait not reached")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stop blocked waiting for a frame")
	}
	if len(e.Store.SessionFiles(e.session)) != 0 {
		t.Fatal("saved after cancellation")
	}
}
