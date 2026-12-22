// 仕様: docs/spec/screenshot-capture.md、docs/spec/manual-capture.md、docs/spec/bugs/LOCAL-020_Androidの画面取得に1コマ約1秒かかり自動撮影の反応が遅い.md
package device

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yuki-untitled/omnishot/internal/device/iosusb"
)

type Frame struct {
	Image    image.Image
	Sequence uint64
	At       time.Time
	// 仕様: docs/spec/capture-performance.md（利用可能時刻。AtはAndroidでは要求開始時刻）
	ReceivedAt time.Time
}

// 仕様: docs/spec/bugs/LOCAL-017_ストリーム接続の一時的な切断で自動撮影全体が停止する.md#iphoneで有効な画像の受信が停止した場合、docs/spec/manual-capture.md#実現内容what
const FrameFreshnessLimit = 5 * time.Second

type Stream struct {
	mu       sync.RWMutex
	frame    Frame
	err      error
	cancel   context.CancelFunc
	done     chan struct{}
	updated  chan struct{}
	failed   chan struct{}
	rejected uint64
}

func (s *Stream) Latest() (Frame, error) { s.mu.RLock(); defer s.mu.RUnlock(); return s.frame, s.err }
func (s *Stream) publish(img image.Image, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at.After(s.frame.At) {
		s.frame = Frame{Image: img, Sequence: s.frame.Sequence + 1, At: at, ReceivedAt: time.Now()}
		s.notifyLocked()
	} else {
		s.rejected++
	}
}

// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
func (s *Stream) notifyLocked() {
	if s.updated != nil {
		close(s.updated)
		s.updated = nil
	}
}
func (s *Stream) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil && s.failed != nil {
		close(s.failed)
	}
	s.err = err
	s.notifyLocked()
}

// 仕様: docs/spec/bugs/LOCAL-017_ストリーム接続の一時的な切断で自動撮影全体が停止する.md#iphoneで有効な画像の受信が停止した場合
func (s *Stream) Failed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil {
		s.failed = make(chan struct{})
		if s.err != nil {
			close(s.failed)
		}
	}
	return s.failed
}

// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
// Subscribe and check under one lock so a publication cannot be missed.
// No image queue or additional receiver goroutine is retained.
func (s *Stream) WaitLatest(ctx context.Context, after uint64) (Frame, error) {
	for {
		if err := ctx.Err(); err != nil {
			return Frame{}, err
		}
		s.mu.Lock()
		if s.err != nil || s.frame.Sequence != after {
			frame, err := s.frame, s.err
			s.mu.Unlock()
			return frame, err
		}
		if s.updated == nil {
			s.updated = make(chan struct{})
		}
		updated := s.updated
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-updated:
		}
	}
}

// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
func (s *Stream) RejectedFrames() uint64 { s.mu.RLock(); defer s.mu.RUnlock(); return s.rejected }

func (s *Stream) Close() { s.cancel(); <-s.done }
func decode(b []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}
func (m *Manager) Single(ctx context.Context, d Device) (image.Image, error) {
	if d.OS == "Android" {
		out, _, err := m.ADB(ctx, 10*time.Second, "-s", d.ID, "exec-out", "screencap", "-p")
		if err != nil {
			return nil, err
		}
		return decode(out)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	capture, err := iosusb.Open(ctx, d.ID, d.Version)
	if err != nil {
		return nil, err
	}
	defer capture.Close()
	return receiveIOSFrame(ctx, capture.Screenshot)
}
func (m *Manager) OpenStream(ctx context.Context, d Device) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	s := &Stream{cancel: cancel, done: make(chan struct{})}
	if d.OS == "Android" {
		go func() { defer close(s.done); m.androidStream(ctx, s, d) }()
		return s, nil
	}
	go func() {
		defer close(s.done)
		if err := m.iosStream(ctx, s, d); err != nil && ctx.Err() == nil {
			s.fail(err)
		}
	}()
	return s, nil
}
func (m *Manager) androidStream(ctx context.Context, s *Stream, d Device) {
	// 仕様: docs/spec/android-compressed-capture.md#通常撮影への適用
	m.captureAndroidStream(ctx, s, d, 2, androidDefaultCaptureMode)
}

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func (m *Manager) captureAndroidStream(ctx context.Context, s *Stream, d Device, workers int, mode androidCaptureMode) {
	request, release, err := m.androidStreamRequest(ctx, d.ID)
	if err != nil {
		if ctx.Err() == nil {
			s.fail(err)
		}
		return
	}
	defer release()
	m.runAndroidStream(ctx, s, d, workers, mode, request)
}

// 仕様: docs/spec/capture-performance.md#androidの並列取得の比較
func (m *Manager) androidStreamWorkers(ctx context.Context, s *Stream, d Device, workers int) {
	m.captureAndroidStream(ctx, s, d, workers, androidRaw)
}

// 仕様: docs/spec/android-compressed-capture.md#採用前の受入確認（同じ取得処理で対照計測）
func (m *Manager) OpenAndroidStreamForMeasurement(ctx context.Context, d Device, compressed bool) (*Stream, error) {
	if d.OS != "Android" {
		return nil, fmt.Errorf("Androidの計測専用です")
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &Stream{cancel: cancel, done: make(chan struct{})}
	mode := androidRaw
	if compressed {
		mode = androidGzip
	}
	go func() { defer close(s.done); m.captureAndroidStream(ctx, s, d, 2, mode) }()
	return s, nil
}

type androidCaptureMode int32

const (
	androidGzip androidCaptureMode = iota
	androidRaw
	androidPNG
	// 仕様: docs/spec/android-compressed-capture.md#通常撮影への適用
	androidDefaultCaptureMode = androidGzip
)

// 仕様: docs/spec/android-compressed-capture.md（最大40,000,000画素と16バイトのヘッダー）
func compressedRawImage(data []byte) (image.Image, error) {
	return compressedRawImageLimit(data, 160_000_016)
}

// 仕様: docs/spec/android-compressed-capture.md（展開量の上限）
func compressedRawImageLimit(data []byte, limit int64) (image.Image, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err = io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("展開した画面データが大きすぎます")
	}
	return rawImage(data)
}

// 仕様: docs/spec/android-compressed-capture.md（切替は前進だけ。古い失敗で方式を戻さない）
func (m *Manager) runAndroidStream(ctx context.Context, s *Stream, d Device, workers int, initial androidCaptureMode,
	request func(context.Context, time.Duration, ...string) ([]byte, string, error)) {
	var wg sync.WaitGroup
	var mode atomic.Int32
	mode.Store(int32(initial))
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			if worker == 1 && !pause(ctx, 300*time.Millisecond) {
				return
			}
			for ctx.Err() == nil {
				at := time.Now()
				args := []string{"-s", d.ID, "exec-out", "screencap"}
				current := androidCaptureMode(mode.Load())
				if current == androidPNG {
					args = append(args, "-p")
				} else if current == androidGzip {
					args = []string{"-s", d.ID, "exec-out", "sh", "-c", "screencap | gzip -1"}
				}
				b, se, err := request(ctx, 10*time.Second, args...)
				if ctx.Err() != nil {
					return
				}
				if err != nil && current != androidGzip {
					s.fail(fmt.Errorf("Android接続が切れました: %s %w", se, err))
					return
				}
				var img image.Image
				if err == nil {
					switch current {
					case androidGzip:
						img, err = compressedRawImage(b)
					case androidRaw:
						img, err = rawImage(b)
					case androidPNG:
						img, err = decode(b)
					}
				}
				if err != nil && current != androidPNG {
					if mode.CompareAndSwap(int32(current), int32(current+1)) && m.Log != nil {
						if current == androidGzip {
							m.Log("この端末では無圧縮方式で画面を取得します")
						} else {
							m.Log("この端末ではPNG方式で画面を取得します")
						}
					}
					continue
				}
				if err != nil {
					s.fail(err)
					return
				}
				s.publish(img, at)
			}
		}(worker)
	}
	wg.Wait()
}
func rawImage(b []byte) (image.Image, error) {
	if len(b) < 12 {
		return nil, fmt.Errorf("画面データが短すぎます")
	}
	w, h, format := int(binary.LittleEndian.Uint32(b)), int(binary.LittleEndian.Uint32(b[4:])), binary.LittleEndian.Uint32(b[8:])
	if w < 1 || h < 1 || w > 16384 || h > 16384 || int64(w)*int64(h) > 40_000_000 {
		return nil, fmt.Errorf("不正な画像サイズ")
	}
	n := w * h * 4
	offset := len(b) - n
	if offset != 12 && offset != 16 {
		return nil, fmt.Errorf("未対応の画面データ形式")
	}
	if format != 1 && format != 2 && format != 5 {
		return nil, fmt.Errorf("未対応のピクセル形式")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, b[offset:])
	for i := 0; i < n; i += 4 {
		if format == 5 {
			img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		}
		img.Pix[i+3] = 255
	}
	return img, nil
}

// 仕様: docs/spec/ios-usb-integration.md#実現内容what
func (m *Manager) iosStream(ctx context.Context, s *Stream, d Device) error {
	setup, cancel := context.WithTimeout(ctx, 10*time.Second)
	capture, err := iosusb.Open(setup, d.ID, d.Version)
	cancel()
	if err != nil {
		return err
	}
	defer capture.Close()
	for ctx.Err() == nil {
		started := time.Now()
		request, cancel := context.WithTimeout(ctx, FrameFreshnessLimit)
		img, err := receiveIOSFrame(request, capture.Screenshot)
		cancel()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return errors.New("iPhoneから5秒間、有効な画像を受信できませんでした")
			}
			return err
		}
		if ctx.Err() == nil {
			s.publish(img, started)
		}
	}
	return ctx.Err()
}

func receiveIOSFrame(ctx context.Context, screenshot func(context.Context) ([]byte, error)) (image.Image, error) {
	for ctx.Err() == nil {
		data, err := screenshot(ctx)
		if err != nil && !errors.Is(err, iosusb.ErrInvalidFrame) {
			return nil, err
		}
		if err == nil {
			img, decodeErr := decode(data)
			if decodeErr == nil {
				return img, ctx.Err()
			}
		}
		// Repeated invalid responses must not reset the valid-frame deadline.
		pause(ctx, 25*time.Millisecond)
	}
	return nil, ctx.Err()
}

func ConfigDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "OmniShot")
	return dir, os.MkdirAll(dir, 0700)
}
