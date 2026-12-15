// 仕様: docs/spec/screenshot-capture.md、docs/spec/manual-capture.md、docs/spec/bugs/LOCAL-020_Androidの画面取得に1コマ約1秒かかり自動撮影の反応が遅い.md
package device

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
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
}
type Stream struct {
	mu     sync.RWMutex
	frame  Frame
	err    error
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *Stream) Latest() (Frame, error) { s.mu.RLock(); defer s.mu.RUnlock(); return s.frame, s.err }
func (s *Stream) publish(img image.Image, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at.After(s.frame.At) {
		s.frame = Frame{img, s.frame.Sequence + 1, at}
	}
}
func (s *Stream) fail(err error) { s.mu.Lock(); defer s.mu.Unlock(); s.err = err }
func (s *Stream) Close()         { s.cancel(); <-s.done }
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
	var wg sync.WaitGroup
	var warned atomic.Bool
	var fallback atomic.Bool
	for worker := 0; worker < 2; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			if worker == 1 && !pause(ctx, 300*time.Millisecond) {
				return
			}
			for ctx.Err() == nil {
				at := time.Now()
				args := []string{"-s", d.ID, "exec-out", "screencap"}
				usePNG := fallback.Load()
				if usePNG {
					args = append(args, "-p")
				}
				b, se, err := m.ADB(ctx, 10*time.Second, args...)
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					s.fail(fmt.Errorf("Android接続が切れました: %s %w", se, err))
					return
				}
				var img image.Image
				if usePNG {
					img, err = decode(b)
				} else {
					img, err = rawImage(b)
				}
				if err != nil && !usePNG {
					fallback.Store(true)
					if !warned.Swap(true) {
						m.Log("この端末ではPNG方式で画面を取得します")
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
	errors := &streamErrors{}
	cmd.Stderr = errors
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
		if reason := errors.message(); reason != "" {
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
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:3333", nil)
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		stop()
		return failure(err)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		stop()
		return failure(fmt.Errorf("iOSストリーム: HTTP %d", resp.StatusCode))
	}
	go func() {
		defer close(s.done)
		defer stop()
		defer transport.CloseIdleConnections()
		defer resp.Body.Close()
		buffer := make([]byte, 0, 1<<20)
		chunk := make([]byte, 4096)
		for {
			n, e := resp.Body.Read(chunk)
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
					s.publish(img, time.Now())
				}
				buffer = buffer[end:]
			}
			if len(buffer) > 32<<20 {
				s.fail(fmt.Errorf("iOS画像が大きすぎます"))
				return
			}
			if e != nil {
				if ctx.Err() == nil {
					stop()
					s.fail(failure(fmt.Errorf("iOS接続が切れました: %w", e)))
				}
				return
			}
		}
	}()
	return nil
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
