// 仕様: docs/spec/android-compressed-capture.md#採用前の受入確認
package device

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func compressedFixture(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestCompressedPixelsAndInvalidData(t *testing.T) {
	raw := make([]byte, 24)
	binary.LittleEndian.PutUint32(raw, 2)
	binary.LittleEndian.PutUint32(raw[4:], 1)
	binary.LittleEndian.PutUint32(raw[8:], 5)
	copy(raw[16:], []byte{10, 20, 30, 0, 40, 50, 60, 128})
	data := compressedFixture(t, raw)
	want, err := rawImage(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := compressedRawImage(data)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("pixels changed: %v", err)
	}
	if _, err := compressedRawImageLimit(data, int64(len(raw))); err != nil {
		t.Fatal(err)
	}
	if _, err := compressedRawImageLimit(data, int64(len(raw)-1)); err == nil {
		t.Fatal("expansion limit ignored")
	}
	corrupt := append([]byte(nil), data...)
	corrupt[len(corrupt)-8] ^= 1
	for _, invalid := range [][]byte{nil, []byte("not gzip"), data[:len(data)-4], corrupt, compressedFixture(t, []byte("invalid raw"))} {
		if _, err := compressedRawImage(invalid); err == nil {
			t.Fatal("invalid image accepted")
		}
	}
}

func testAndroidStream(t *testing.T, workers int, request func(context.Context, time.Duration, ...string) ([]byte, string, error)) *Stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Stream{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		(&Manager{}).runAndroidStream(ctx, s, Device{OS: "Android"}, workers, androidGzip, request)
	}()
	t.Cleanup(s.Close)
	return s
}

func awaitFrame(t *testing.T, s *Stream) Frame {
	t.Helper()
	deadline := time.After(3 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline:
			t.Fatal("no frame")
			return Frame{}
		case <-ticker.C:
			f, err := s.Latest()
			if err != nil {
				t.Fatal(err)
			}
			if f.Image != nil {
				return f
			}
		}
	}
}

func TestCompressedFallbackAndStop(t *testing.T) {
	for _, commandFailure := range []bool{false, true} {
		t.Run(fmt.Sprint(commandFailure), func(t *testing.T) {
			var pngData bytes.Buffer
			if err := png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 2, 1))); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			s := testAndroidStream(t, 1, func(ctx context.Context, _ time.Duration, args ...string) ([]byte, string, error) {
				switch calls.Add(1) {
				case 1:
					if !strings.Contains(strings.Join(args, " "), "gzip -1") {
						return nil, "", fmt.Errorf("wrong initial mode")
					}
					if commandFailure {
						return nil, "gzip unavailable", fmt.Errorf("exit 127")
					}
					return []byte("corrupt gzip"), "", nil
				case 2:
					if args[len(args)-1] != "screencap" {
						return nil, "", fmt.Errorf("expected raw")
					}
					return []byte("unsupported raw"), "", nil
				case 3:
					if args[len(args)-1] != "-p" {
						return nil, "", fmt.Errorf("expected PNG")
					}
					return pngData.Bytes(), "", nil
				default:
					<-ctx.Done()
					return nil, "", ctx.Err()
				}
			})
			f := awaitFrame(t, s)
			if f.Image.Bounds().Dx() != 2 {
				t.Fatal("wrong fallback image")
			}
			s.Close()
			if _, err := s.Latest(); err != nil {
				t.Fatalf("stop reported as disconnect: %v", err)
			}
			if calls.Load() > 4 {
				t.Fatal("failed modes retried")
			}
		})
	}
}

func TestCompressedLateFailureDoesNotRegress(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	var gzipCalls, rawCalls, pngCalls atomic.Int32
	release := make(chan struct{})
	s := testAndroidStream(t, 2, func(ctx context.Context, _ time.Duration, args ...string) ([]byte, string, error) {
		if strings.Contains(strings.Join(args, " "), "gzip -1") {
			if gzipCalls.Add(1) == 1 {
				select {
				case <-release:
				case <-ctx.Done():
					return nil, "", ctx.Err()
				}
			}
			return nil, "", nil
		}
		if args[len(args)-1] != "-p" {
			rawCalls.Add(1)
			return nil, "", nil
		}
		n := pngCalls.Add(1)
		if n == 1 {
			return pngData.Bytes(), "", nil
		}
		<-ctx.Done()
		return nil, "", ctx.Err()
	})
	awaitFrame(t, s)
	close(release)
	deadline := time.After(2 * time.Second)
	for pngCalls.Load() < 3 {
		select {
		case <-deadline:
			t.Fatal("late worker did not continue in PNG mode")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	s.Close()
	if gzipCalls.Load() != 2 || rawCalls.Load() != 1 {
		t.Fatalf("mode regressed: gzip=%d raw=%d", gzipCalls.Load(), rawCalls.Load())
	}
}

func TestStreamRejectsOlderResult(t *testing.T) {
	s := &Stream{}
	now := time.Now()
	newer := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	s.publish(newer, now)
	s.publish(image.NewNRGBA(image.Rect(0, 0, 1, 1)), now.Add(-time.Second))
	f, _ := s.Latest()
	if f.Sequence != 1 || f.Image != newer {
		t.Fatal("older request replaced newer result")
	}
}

// 仕様: docs/spec/android-compressed-capture.md（無圧縮へ切替後は圧縮を再試行しない）
func TestCompressedFallbackContinuesRaw(t *testing.T) {
	raw := make([]byte, 16)
	binary.LittleEndian.PutUint32(raw, 1)
	binary.LittleEndian.PutUint32(raw[4:], 1)
	binary.LittleEndian.PutUint32(raw[8:], 1)
	var gzipCalls, rawCalls atomic.Int32
	s := testAndroidStream(t, 1, func(ctx context.Context, _ time.Duration, args ...string) ([]byte, string, error) {
		if strings.Contains(strings.Join(args, " "), "gzip -1") {
			gzipCalls.Add(1)
			return nil, "", fmt.Errorf("unsupported")
		}
		if args[len(args)-1] != "screencap" {
			return nil, "", fmt.Errorf("unexpected PNG")
		}
		if rawCalls.Add(1) == 1 {
			return raw, "", nil
		}
		<-ctx.Done()
		return nil, "", ctx.Err()
	})
	awaitFrame(t, s)
	s.Close()
	if gzipCalls.Load() != 1 {
		t.Fatal("compressed mode retried")
	}
}

// 仕様: docs/spec/android-compressed-capture.md（停止時に並列取得をすべて終了する）
func TestCompressedStopCancelsBothWorkers(t *testing.T) {
	entered := make(chan struct{}, 2)
	var active atomic.Int32
	s := testAndroidStream(t, 2, func(ctx context.Context, _ time.Duration, _ ...string) ([]byte, string, error) {
		active.Add(1)
		defer active.Add(-1)
		entered <- struct{}{}
		<-ctx.Done()
		return nil, "", ctx.Err()
	})
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("worker did not start")
		}
	}
	s.Close()
	if active.Load() != 0 {
		t.Fatal("request left running after stop")
	}
}
