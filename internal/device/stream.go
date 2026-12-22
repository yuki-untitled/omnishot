// 仕様: docs/spec/screenshot-capture.md、docs/spec/manual-capture.md、docs/spec/bugs/LOCAL-020_Androidの画面取得に1コマ約1秒かかり自動撮影の反応が遅い.md
package device

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.CreateTemp(m.Bin, "shot-*.png")
		if err != nil {
			return nil, err
		}
		path := f.Name()
		f.Close()
		b, se, err := m.IOS(ctx, d, 15*time.Second, true, "screenshot", "--output="+path)
		data, readErr := os.ReadFile(path)
		os.Remove(path)
		if err == nil && readErr == nil {
			if img, e := decode(data); e == nil {
				return img, nil
			}
		}
		if attempt == 0 && m.recoverTunnel(ctx, d, string(b)+se) {
			continue
		}
		return nil, fmt.Errorf("iOSの画面を取得できません: %s %s", string(b), se)
	}
	return nil, fmt.Errorf("画面を取得できません")
}
func (m *Manager) OpenStream(ctx context.Context, d Device) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	s := &Stream{cancel: cancel, done: make(chan struct{})}
	if d.OS == "Android" {
		go func() { defer close(s.done); m.androidStream(ctx, s, d) }()
		return s, nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		err := m.iosStream(ctx, s, d)
		if err == nil {
			return s, nil
		}
		if attempt == 0 && m.recoverTunnel(ctx, d, err.Error()) {
			continue
		}
		cancel()
		return nil, err
	}
	cancel()
	return nil, fmt.Errorf("iOS接続に失敗しました")
}
func (m *Manager) androidStream(ctx context.Context, s *Stream, d Device) {
	// 仕様: docs/spec/android-compressed-capture.md#通常撮影への適用
	m.runAndroidStream(ctx, s, d, 2, androidDefaultCaptureMode, m.ADB)
}

// 仕様: docs/spec/capture-performance.md#androidの並列取得の比較
func (m *Manager) androidStreamWorkers(ctx context.Context, s *Stream, d Device, workers int) {
	m.runAndroidStream(ctx, s, d, workers, androidRaw, m.ADB)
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
	go func() { defer close(s.done); m.runAndroidStream(ctx, s, d, 2, mode, m.ADB) }()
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
func (m *Manager) iosStream(ctx context.Context, s *Stream, d Device) error {
	if conn, err := net.DialTimeout("tcp", "127.0.0.1:3333", 200*time.Millisecond); err == nil {
		conn.Close()
		return fmt.Errorf("ポート3333を他のプロセスが使用しています。停止してから再試行してください")
	}
	childCtx, childCancel := context.WithCancel(ctx)
	cmd := m.command(childCtx, "go-ios", true, "--udid="+d.ID, "screenshot", "--stream", "--port=3333")
	streamLog := &streamErrors{}
	cmd.Stderr = streamLog
	cmd.Stdout = io.Discard
	// Bound waiting when a descendant keeps inherited output handles open.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		childCancel()
		return err
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	stop := func() { childCancel(); <-exited }
	failure := func(fallback error) error {
		if reason := streamLog.message(); reason != "" {
			return fmt.Errorf("iOSストリーム: %s", reason)
		}
		return fallback
	}
	deadline := time.Now().Add(5 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			childCancel()
			return failure(fmt.Errorf("iOSの画面取得プロセスが終了しました"))
		case <-ctx.Done():
			stop()
			return ctx.Err()
		default:
		}
		conn, e := net.DialTimeout("tcp", "127.0.0.1:3333", 100*time.Millisecond)
		if e == nil {
			conn.Close()
			ready = true
			break
		}
		if !pause(ctx, 100*time.Millisecond) {
			break
		}
	}
	if !ready {
		stop()
		return failure(fmt.Errorf("iOSストリームを開始できませんでした"))
	}
	// A fresh connection per request, with a read deadline renewed on every chunk.
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		c, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
		if e != nil {
			return nil, e
		}
		return &deadlineConn{Conn: c}, nil
	}, ResponseHeaderTimeout: 5 * time.Second}
	readCtx, cancelRead := context.WithCancelCause(ctx)
	req, _ := http.NewRequestWithContext(readCtx, "GET", "http://127.0.0.1:3333", nil)
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		cancelRead(nil)
		stop()
		return failure(err)
	}
	if resp.StatusCode != 200 {
		cancelRead(nil)
		resp.Body.Close()
		stop()
		return failure(fmt.Errorf("iOSストリーム: HTTP %d", resp.StatusCode))
	}
	go func() {
		defer close(s.done)
		defer stop()
		defer transport.CloseIdleConnections()
		defer resp.Body.Close()
		defer cancelRead(nil)
		err := readIOSFrames(readCtx, resp.Body, s, FrameFreshnessLimit, func() { cancelRead(errIOSFrameStalled) })
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errIOSFrameStalled) {
			s.fail(err)
			return
		}
		stop()
		s.fail(failure(fmt.Errorf("iOS接続が切れました: %w", err)))
	}()
	return nil
}

var errIOSFrameStalled = errors.New("iPhoneから有効な画面を受信できません")

// 仕様: docs/spec/bugs/LOCAL-017_ストリーム接続の一時的な切断で自動撮影全体が停止する.md#iphoneで有効な画像の受信が停止した場合
func readIOSFrames(ctx context.Context, body io.Reader, s *Stream, frameTimeout time.Duration, expire func()) error {
	const firstTimeout = 15 * time.Second
	deadline := time.Now().Add(firstTimeout)
	timer := time.AfterFunc(time.Until(deadline), expire)
	defer timer.Stop()
	buffer := make([]byte, 0, 1<<20)
	chunk := make([]byte, 4096)
	for {
		n, err := body.Read(chunk)
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if !time.Now().Before(deadline) {
			return errIOSFrameStalled
		}
		buffer = append(buffer, chunk[:n]...)
		for {
			start := bytes.Index(buffer, []byte{0xff, 0xd8})
			if start < 0 {
				if len(buffer) > 1 {
					buffer = buffer[len(buffer)-1:]
				}
				break
			}
			if start > 0 {
				buffer = buffer[start:]
			}
			end := bytes.Index(buffer[2:], []byte{0xff, 0xd9})
			if end < 0 {
				break
			}
			end += 4
			if img, er := decode(buffer[:end]); er == nil {
				at := time.Now()
				if !at.Before(deadline) || !timer.Stop() {
					return errIOSFrameStalled
				}
				if cause := context.Cause(ctx); cause != nil {
					return cause
				}
				s.publish(img, at)
				deadline = at.Add(frameTimeout)
				timer.Reset(time.Until(deadline))
			}
			buffer = buffer[end:]
		}
		if len(buffer) > 32<<20 {
			return fmt.Errorf("iOS画像が大きすぎます")
		}
		if err != nil {
			return err
		}
	}
}

type deadlineConn struct{ net.Conn }

func (c *deadlineConn) Read(b []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	return c.Conn.Read(b)
}

// Preserve config outside the temporary bundle; only the caller-owned temp tree is removed.
func ConfigDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "OmniShot")
	return dir, os.MkdirAll(dir, 0700)
}

// streamErrors keeps error messages without forwarding the tool's verbose logs.
type streamErrors struct {
	mu      sync.Mutex
	pending []byte
	last    string
}

func (s *streamErrors) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(p)
	s.pending = append(s.pending, p...)
	for {
		i := bytes.IndexByte(s.pending, '\n')
		if i < 0 {
			break
		}
		s.parse(s.pending[:i])
		s.pending = s.pending[i+1:]
	}
	if len(s.pending) > 4<<20 {
		s.pending = nil
	}
	return n, nil
}
func (s *streamErrors) parse(line []byte) {
	var entry struct {
		Level   string `json:"level"`
		Message string `json:"msg"`
	}
	if json.Unmarshal(line, &entry) == nil && (strings.EqualFold(entry.Level, "fatal") || strings.EqualFold(entry.Level, "error")) && entry.Message != "" {
		s.last = entry.Message
	}
}
func (s *streamErrors) message() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parse(s.pending)
	return s.last
}
