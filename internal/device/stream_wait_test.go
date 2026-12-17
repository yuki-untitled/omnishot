// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較、docs/spec/capture-performance.md#改善段階2〜4の計測
package device

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"
)

func TestStreamWaitLatestPublicationAndRejection(t *testing.T) {
	var s Stream
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	at := time.Now()
	for i := uint64(1); i <= 20; i++ {
		result := make(chan Frame, 1)
		go func(after uint64) {
			f, err := s.WaitLatest(ctx, after)
			if err == nil {
				result <- f
			}
		}(i - 1)
		// Exercise either order of subscription and publication; both must succeed.
		s.publish(img, at.Add(time.Duration(i)*time.Millisecond))
		select {
		case f := <-result:
			if f.Sequence != i || f.ReceivedAt.IsZero() {
				t.Fatalf("bad frame: %+v", f)
			}
		case <-ctx.Done():
			t.Fatal("publication missed")
		}
	}
	s.publish(img, at) // An old request must not notify or replace the latest image.
	if s.RejectedFrames() != 1 {
		t.Fatal("old request not counted")
	}
	f, _ := s.Latest()
	if f.Sequence != 20 {
		t.Fatal("old request was published")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.WaitLatest(cancelled, 20); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait did not cancel: %v", err)
	}
}

func TestStreamWaitLatestFailureWakesAllWaiters(t *testing.T) {
	var s Stream
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	want := errors.New("disconnected")
	results := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() { _, err := s.WaitLatest(ctx, 0); results <- err }()
	}
	s.fail(want)
	for i := 0; i < 3; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, want) {
				t.Fatalf("lost error: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("waiter stuck")
		}
	}
}
