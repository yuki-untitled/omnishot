// 仕様: docs/spec/screenshot-capture.md#受入基準、docs/spec/bugs/LOCAL-004_動的モードのフレーム重複による誤検知.md、docs/spec/bugs/LOCAL-019_動的モードで操作を止めてから撮影までが遅く連続した操作で撮り漏れる.md
package capture

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
)

type frameReader func() (device.Frame, error)

func (f frameReader) Latest() (device.Frame, error) { return f() }

var endFrames = errors.New("end of image sequence")

func captureEngine(t *testing.T, conf Config) (*Engine, *[]string) {
	t.Helper()
	s, err := library.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	e := New(nil, s, func(s string) { logs = append(logs, s) }, func() {})
	e.Configure(conf)
	e.session = s.Begin()
	return e, &logs
}

func runFrames(t *testing.T, e *Engine, frames []device.Frame, before func(int)) {
	t.Helper()
	i := 0
	source := frameReader(func() (device.Frame, error) {
		if i == len(frames) {
			return device.Frame{}, endFrames
		}
		if before != nil {
			before(i)
		}
		f := frames[i]
		i++
		return f, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := e.consume(ctx, source, device.Device{Name: "Test phone", OS: "Android"}); !errors.Is(err, endFrames) {
		t.Fatalf("consume: %v", err)
	}
}

func frame(seq uint64, img image.Image) device.Frame {
	return device.Frame{Image: img, Sequence: seq, ReceivedAt: time.Now()}
}

// 仕様: docs/spec/manual-capture.md#受入基準、docs/spec/screenshot-capture.md#受入基準
func TestFrameFreshnessAndStaticSkip(t *testing.T) {
	now := time.Now()
	a, b := solid(8, 8, 0), solid(8, 8, 255)
	stale := device.Frame{Image: b, Sequence: 2, ReceivedAt: now.Add(-device.FrameFreshnessLimit)}
	if frameFresh(stale, now) || !frameFresh(stale, now.Add(-time.Nanosecond)) {
		t.Fatal("freshness cutoff must reject images exactly five seconds old")
	}
	e, logs := captureEngine(t, Config{Mode: "静的", Interval: time.Nanosecond, Settling: time.Nanosecond})
	runFrames(t, e, []device.Frame{frame(1, a), stale, stale}, nil)
	if files := e.Store.SessionFiles(e.session); len(files) != 0 {
		t.Fatalf("saved stale frame: %v", files)
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "撮影を見送りました") {
		t.Fatalf("skip left no status: %v", *logs)
	}
}

func TestDynamicCaptureImageSequences(t *testing.T) {
	a, b, rotated := solid(8, 8, 0), solid(8, 8, 255), solid(12, 8, 255)
	resized := solid(9, 8, 0)
	for _, tc := range []struct {
		name   string
		frames []device.Frame
		want   int
	}{
		{"baseline only", []device.Frame{frame(1, a)}, 0},
		{"not enough comparisons", []device.Frame{frame(1, a), frame(2, a), frame(3, a)}, 0},
		{"three comparisons", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, a)}, 1},
		{"duplicate sequence", []device.Frame{frame(1, a), frame(2, a), frame(2, a), frame(2, a)}, 0},
		{"moving", []device.Frame{frame(1, a), frame(2, b), frame(3, a), frame(4, b)}, 0},
		{"interrupted stability", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, b), frame(5, b), frame(6, b)}, 0},
		{"capture once until movement", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, a), frame(5, a), frame(6, a)}, 1},
		{"first frame after capture changes", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, a), frame(5, b), frame(6, b), frame(7, b), frame(8, b)}, 2},
		{"rotation resets count", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, rotated), frame(5, rotated), frame(6, rotated)}, 0},
		{"one pixel resize resets count", []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, resized)}, 0},
		{"rotation after capture", []device.Frame{frame(1, b), frame(2, b), frame(3, b), frame(4, b), frame(5, rotated), frame(6, rotated), frame(7, rotated), frame(8, rotated)}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
			runFrames(t, e, tc.frames, nil)
			if got := len(e.Store.SessionFiles(e.session)); got != tc.want {
				t.Fatalf("saved %d images, want %d", got, tc.want)
			}
		})
	}
}

// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
func TestCaptureProgressRetainsCompletion(t *testing.T) {
	e, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
	a, b := solid(8, 8, 0), solid(8, 8, 255)
	frames := []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, a), frame(5, a), frame(6, b), frame(7, b)}
	runFrames(t, e, frames, func(i int) {
		p := e.Progress()
		switch i {
		case 1:
			if p.Phase != "baseline" || p.Stable != 0 || p.LastFile != "" {
				t.Fatalf("baseline counted as confirmation: %+v", p)
			}
		case 3:
			if p.Phase != "confirming" || p.Stable != 2 || p.Required != 3 || p.LastFile != "" {
				t.Fatalf("incorrect intermediate progress: %+v", p)
			}
		case 4, 5:
			if p.Phase != "waiting" || p.LastConfirmed != 3 || p.LastFile == "" || p.LastManual {
				t.Fatalf("completion missing while waiting: %+v", p)
			}
		case 6:
			if p.Phase != "moving" || p.LastConfirmed != 3 || p.LastFile == "" {
				t.Fatalf("movement erased completion: %+v", p)
			}
		}
	})
	p := e.Progress()
	if p.Phase != "confirming" || p.Stable != 1 || p.LastConfirmed != 3 || p.LastFile == "" {
		t.Fatalf("next comparison erased completion: %+v", p)
	}
	// A manual success has its own result without borrowing the automatic count.
	if err := e.save(a, device.Device{OS: "Android"}, "", true, e.session, 0); err != nil {
		t.Fatal(err)
	}
	p = e.Progress()
	if !p.LastManual || p.LastConfirmed != 0 || p.Phase != "confirming" || p.Stable != 1 {
		t.Fatalf("manual capture changed automatic progress: %+v", p)
	}
	// A failed save must leave the last successful result intact.
	e.Store.Dir = filepath.Join(t.TempDir(), "missing")
	if err := e.save(a, device.Device{OS: "Android"}, "", false, e.session, 3); err == nil {
		t.Fatal("expected save failure")
	}
	if got := e.Progress(); got != p {
		t.Fatalf("failed save changed completion: before %+v, after %+v", p, got)
	}
}

// 仕様: docs/spec/screenshot-capture.md#pngの保存に失敗した場合
func TestAutomaticPNGSaveFailureStopsWithoutReconnecting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the simulated adb command uses a shell script")
	}
	e, logs := captureEngine(t, Config{Mode: "動的", Interval: time.Millisecond, Frames: 1})
	bin := t.TempDir()
	e.Manager = &device.Manager{Bin: bin, Config: bin}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	raw := make([]byte, 12+8*8*4)
	raw[0], raw[4], raw[8] = 8, 8, 1
	if _, err := writer.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "frame.gz"), compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
if [ "$3" = exec-out ]; then
    exec cat frame.gz
fi
: > reconnect-attempt
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	e.Store.Dir = filepath.Join(t.TempDir(), "missing")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := e.run(ctx, device.Device{ID: "test-phone", OS: "Android"})
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "撮影画像を保存できませんでした") {
		t.Fatalf("expected the PNG save error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(bin, "reconnect-attempt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("attempted to reconnect after PNG save failure: %v", err)
	}
	if strings.Contains(strings.Join(*logs, "\n"), "再接続") || e.Progress().LastFile != "" || len(e.Store.SessionFiles(e.session)) != 0 {
		t.Fatalf("unexpected reconnect or capture completion: logs=%v, progress=%+v", *logs, e.Progress())
	}
}

// 仕様: docs/spec/screenshot-capture.md#受入基準 — 撮影中の設定は次の判定に反映する。
func TestDynamicSettingsApplyOnNextComparison(t *testing.T) {
	e, logs := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 3})
	a := solid(8, 8, 0)
	runFrames(t, e, []device.Frame{frame(1, a), frame(2, a), frame(3, a)}, func(i int) {
		if i == 2 {
			conf := e.Config()
			conf.Frames = 2
			conf.Prefix = "updated"
			e.Configure(conf)
		}
	})
	files := e.Store.SessionFiles(e.session)
	if len(files) != 1 || !strings.HasPrefix(files[0], "updated_") {
		t.Fatalf("new settings not used: %v", files)
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "静止確認: 2/2") {
		t.Fatalf("incorrect count in logs: %v", *logs)
	}
}

func TestModeSwitchAndNewConnectionEstablishBaseline(t *testing.T) {
	e, _ := captureEngine(t, Config{Mode: "動的", Interval: time.Nanosecond, Frames: 2})
	a := solid(8, 8, 0)
	frames := []device.Frame{frame(1, a), frame(2, a)}
	runFrames(t, e, frames, nil)
	// A new consume call represents a new stream; sequence numbers can restart at one.
	runFrames(t, e, frames, nil)
	if got := len(e.Store.SessionFiles(e.session)); got != 0 {
		t.Fatalf("stability carried across connections: %d images", got)
	}
	runFrames(t, e, []device.Frame{frame(1, a), frame(2, a), frame(3, a), frame(4, a), frame(5, a)}, func(i int) {
		conf := e.Config()
		if i == 2 {
			conf.Mode = "静的"
		} else if i == 3 {
			conf.Mode = "動的"
		}
		e.Configure(conf)
	})
	if got := len(e.Store.SessionFiles(e.session)); got != 0 {
		t.Fatalf("stability carried across modes: %d images", got)
	}
}

// 仕様: docs/spec/screenshot-capture.md#受入基準 — 静止待ち時間後の最新画像を保存し、停止を待機中にも受け付ける。
func TestStaticCaptureSettlingAndCancellation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(map[bool]string{false: "latest image after settling", true: "stop during settling"}[stop], func(t *testing.T) {
			conf := Config{Mode: "静的", Interval: time.Nanosecond, Settling: 20 * time.Millisecond}
			e, _ := captureEngine(t, conf)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var detected time.Time
			e.Log = func(s string) {
				if strings.HasPrefix(s, "変化を検知") {
					detected = time.Now()
					if stop {
						cancel()
					}
				}
			}
			// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
			// End after saving, rather than on an earlier progress notification.
			e.Changed = func() {
				if e.Progress().LastFile != "" {
					cancel()
				}
			}
			images := []image.Image{solid(8, 8, 0), solid(8, 8, 255), solid(8, 8, 128)}
			i := 0
			source := frameReader(func() (device.Frame, error) {
				if i == 2 && time.Since(detected) < conf.Settling {
					t.Fatal("latest frame read before settling elapsed")
				}
				if i == len(images) {
					return device.Frame{}, endFrames
				}
				i++
				return frame(uint64(i), images[i-1]), nil
			})
			if err := e.consume(ctx, source, device.Device{OS: "Android"}); !errors.Is(err, context.Canceled) {
				t.Fatalf("consume: %v", err)
			}
			files := e.Store.SessionFiles(e.session)
			if stop {
				if len(files) != 0 {
					t.Fatal("captured after stop")
				}
				return
			}
			if len(files) != 1 {
				t.Fatalf("saved %d images, want one", len(files))
			}
			f, err := os.Open(filepath.Join(e.Store.Dir, files[0]))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			img, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			if got := color.GrayModel.Convert(img.At(0, 0)).(color.Gray).Y; got != 128 {
				t.Fatalf("saved stale image: shade %d", got)
			}
		})
	}
}
