// 仕様: docs/spec/screenshot-capture.md、docs/spec/manual-capture.md、docs/spec/session-grouping.md
package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
)

type Config struct {
	Mode, Prefix       string
	Interval, Settling time.Duration
	Frames             int
}

// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
type Progress struct {
	Phase         string `json:"phase"`
	Stable        int    `json:"stable"`
	Required      int    `json:"required"`
	LastFile      string `json:"lastFile"`
	LastConfirmed int    `json:"lastConfirmed"`
	LastManual    bool   `json:"lastManual"`
}

func DefaultConfig() Config {
	return Config{Mode: "静的", Interval: 300 * time.Millisecond, Settling: time.Second, Frames: 3}
}

type Engine struct {
	mu        sync.RWMutex
	operation sync.Mutex
	manual    sync.Mutex
	Manager   *device.Manager
	Store     *library.Store
	Log       func(string)
	Changed   func()
	Failed    func(error)
	// 仕様: docs/spec/capture-performance.md（開始前に設定する任意の計測窓口）
	Trace    func(Timing)
	config   Config
	progress Progress // 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	running  bool
	active   device.Device
	session  int
	stream   *device.Stream
	cancel   context.CancelFunc
	done     chan struct{}
}

func New(m *device.Manager, s *library.Store, log func(string), changed func()) *Engine {
	return &Engine{Manager: m, Store: s, Log: log, Changed: changed, config: DefaultConfig()}
}
func (e *Engine) Configure(c Config) { e.mu.Lock(); e.config = c; e.mu.Unlock() }
func (e *Engine) Config() Config     { e.mu.RLock(); defer e.mu.RUnlock(); return e.config }
func (e *Engine) Running() bool      { e.mu.RLock(); defer e.mu.RUnlock(); return e.running }

// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
func (e *Engine) Progress() Progress {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.progress
}

// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
func (e *Engine) setProgress(phase string, stable, required int) {
	e.mu.Lock()
	changed := e.progress.Phase != phase || e.progress.Stable != stable || e.progress.Required != required
	e.progress.Phase, e.progress.Stable, e.progress.Required = phase, stable, required
	e.mu.Unlock()
	if changed {
		e.Changed()
	}
}

// SetupAction serializes the complete action with capture start and stopped manual capture.
func (e *Engine) SetupAction(ctx context.Context, d device.Device) (string, error) {
	e.operation.Lock()
	defer e.operation.Unlock()
	if e.Running() {
		return "", errors.New("撮影中は接続の変更を実行できません")
	}
	return e.Manager.SetupAction(ctx, d)
}

// 仕様: docs/spec/device-selection.md#実現内容what
func (e *Engine) Start(ctx context.Context, target device.Device) error {
	e.operation.Lock()
	defer e.operation.Unlock()
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return errors.New("撮影中です")
	}
	e.session = e.Store.Begin()
	e.mu.Unlock()
	d, err := e.Manager.ResolveSelected(ctx, target)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.active = d
	e.running = true
	// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	e.progress.Phase, e.progress.Stable, e.progress.Required = "receiving", 0, 0
	e.cancel = cancel
	e.done = make(chan struct{})
	done := e.done
	e.mu.Unlock()
	e.Changed()
	go func() {
		var runErr error
		defer close(done)
		defer func() {
			e.mu.Lock()
			e.running = false
			e.stream = nil
			e.session = 0
			e.mu.Unlock()
			e.Changed()
			if runErr != nil && e.Failed != nil {
				e.Failed(runErr)
			}
		}()
		runErr = e.run(ctx, d)
	}()
	return nil
}
func (e *Engine) Stop() {
	e.mu.RLock()
	cancel, done := e.cancel, e.done
	e.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
func (e *Engine) WaitManual() { e.manual.Lock(); e.manual.Unlock() }

// 仕様: docs/spec/manual-capture.md#実現内容what、docs/spec/screenshot-capture.md#受入基準
func frameFresh(frame device.Frame, now time.Time) bool {
	return frame.Image != nil && !frame.ReceivedAt.IsZero() && now.Sub(frame.ReceivedAt) < device.FrameFreshnessLimit
}

// 仕様: docs/spec/manual-capture.md#実現内容what、docs/spec/device-selection.md#実現内容what
func (e *Engine) Manual(ctx context.Context, target device.Device) error {
	if !e.manual.TryLock() {
		return errors.New("手動撮影を処理中です")
	}
	defer e.manual.Unlock()
	e.operation.Lock()
	defer e.operation.Unlock()
	e.mu.RLock()
	running, d, s, session := e.running, e.active, e.stream, e.session
	e.mu.RUnlock()
	var img image.Image
	if running {
		if s == nil {
			return errors.New("画面の受信を待っています")
		}
		frame, err := s.Latest()
		if err != nil {
			return err
		}
		if !frameFresh(frame, time.Now()) {
			return errors.New("新しい画面の受信を待っています")
		}
		img = frame.Image
	} else {
		session = 0
		var err error
		d, err = e.Manager.ResolveSelected(ctx, target)
		if err != nil {
			return err
		}
		img, err = e.Manager.Single(ctx, d)
		if err != nil {
			return err
		}
	}
	if img == nil {
		return errors.New("画面を取得できませんでした。時間を置いて再度お試しください")
	}
	return e.save(img, d, e.Config().Prefix, true, session, 0)
}

// 仕様: docs/spec/screenshot-capture.md#pngの保存に失敗した場合
type pngSaveError struct{ cause error }

func (e *pngSaveError) Error() string {
	return "撮影画像を保存できませんでした: " + e.cause.Error()
}
func (e *pngSaveError) Unwrap() error { return e.cause }

// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了、docs/spec/screenshot-capture.md#pngの保存に失敗した場合
func (e *Engine) save(img image.Image, d device.Device, prefix string, manual bool, session, confirmed int) error {
	started := e.traceStart()
	meta := library.Metadata{DeviceName: d.Name, OS: d.OS, OSVersion: d.Version, Manual: manual}
	var item library.Item
	var detail library.SaveTiming
	var err error
	if e.Trace != nil {
		item, detail, err = e.Store.SaveMeasured(img, prefix, meta, session)
	} else {
		item, err = e.Store.Save(img, prefix, meta, session)
	}
	if err != nil {
		return &pngSaveError{cause: err}
	}
	if e.Trace != nil {
		savedAt := time.Now()
		e.trace(Timing{Stage: "png", At: detail.PNGAt, Duration: detail.PNG})
		e.trace(Timing{Stage: "save_wait", At: detail.LockedAt, Duration: detail.LockWait})
		e.trace(Timing{Stage: "metadata", At: detail.MetadataAt, Duration: detail.Metadata, Failed: detail.MetadataFailed})
		e.trace(Timing{Stage: "save", At: savedAt, Duration: savedAt.Sub(started)})
	}

	notifiedAt := e.traceStart()
	// Preserve the completed count independently of subsequent comparisons and log updates.
	e.mu.Lock()
	e.progress.LastFile, e.progress.LastConfirmed, e.progress.LastManual = item.File, confirmed, manual
	if !manual {
		e.progress.Phase, e.progress.Stable, e.progress.Required = "waiting", 0, 0
	}
	e.mu.Unlock()
	e.Log("撮影完了: " + item.File)
	e.Changed()
	if e.Trace != nil {
		e.trace(Timing{Stage: "notify", At: time.Now(), Duration: time.Since(notifiedAt)})
	}
	return nil
}
func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// 仕様: docs/spec/device-selection.md#実現内容what
// 仕様: docs/spec/screenshot-capture.md#pngの保存に失敗した場合
func (e *Engine) run(ctx context.Context, d device.Device) error {
	retries := 0
	for ctx.Err() == nil {
		stream, err := e.Manager.OpenStream(ctx, d)
		if err == nil {
			e.mu.Lock()
			e.stream = stream
			e.mu.Unlock()
			e.Log("自動撮影を開始しました: " + d.Label())
			err = e.consume(ctx, stream, d)
			stream.Close()
			e.mu.Lock()
			e.stream = nil
			e.mu.Unlock()
		}
		if ctx.Err() != nil {
			e.Log("撮影を停止しました")
			return nil
		}
		var saveErr *pngSaveError
		if errors.As(err, &saveErr) {
			return err
		}
		if retries >= 2 {
			e.Log(fmt.Sprintf("撮影を停止しました: %v", err))
			return err
		}
		retries++
		// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
		e.setProgress("reconnecting", 0, 0)
		e.Log(fmt.Sprintf("接続が切れました。再接続しています (%d/2): %v", retries, err))
		current, resolveErr := e.resolveReconnect(ctx, d)
		if resolveErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			e.Log(resolveErr.Error())
			return resolveErr
		}
		d = current
		e.mu.Lock()
		e.active = d
		e.mu.Unlock()
	}
	return nil
}

// 仕様: docs/spec/ios-usb-integration.md#実現内容what
func (e *Engine) resolveReconnect(ctx context.Context, d device.Device) (device.Device, error) {
	if d.OS == "iOS" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	for {
		if !wait(ctx, 1500*time.Millisecond) {
			return device.Device{}, device.ErrDisconnected
		}
		current, err := e.Manager.ResolveSelected(ctx, d)
		if err == nil || d.OS != "iOS" || ctx.Err() != nil {
			return current, err
		}
	}
}

// 仕様: docs/spec/go-native-migration.md#受入基準 — 同じ画像列で撮影条件を検証する。
type frameSource interface {
	Latest() (device.Frame, error)
}

func (e *Engine) consume(ctx context.Context, s frameSource, d device.Device) error {
	// 仕様: docs/spec/bugs/LOCAL-017_ストリーム接続の一時的な切断で自動撮影全体が停止する.md#iphoneで有効な画像の受信が停止した場合
	var failed <-chan struct{}
	if stream, ok := s.(*device.Stream); ok {
		failed = stream.Failed()
	}
	waitForCapture := func(delay time.Duration) error {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-failed:
			_, err := s.Latest()
			return err
		case <-timer.C:
			return ctx.Err()
		}
	}
	// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
	e.setProgress("receiving", 0, 0)
	compare := comparison{}
	var last uint64
	stable := 0
	captured := false
	lastMode := ""
	first := time.Now()
	var lastCheck time.Time
	for ctx.Err() == nil {
		conf := e.Config()
		delay := conf.Interval
		if !lastCheck.IsZero() {
			delay = max(10*time.Millisecond, conf.Interval-time.Since(lastCheck))
		}
		if err := waitForCapture(delay); err != nil {
			return err
		}
		// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
		// The interval has elapsed. Wait for a fresh frame without another polling interval.
		var frame device.Frame
		var err error
		if source, ok := s.(interface {
			WaitLatest(context.Context, uint64) (device.Frame, error)
		}); ok {
			receiveCtx := ctx
			var cancel context.CancelFunc
			if last == 0 {
				receiveCtx, cancel = context.WithDeadline(ctx, first.Add(15*time.Second))
			}
			frame, err = source.WaitLatest(receiveCtx, last)
			if cancel != nil {
				cancel()
			}
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return errors.New("画面を受信できません")
			}
		} else {
			frame, err = s.Latest()
		}
		lastCheck = time.Now()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if frame.Image == nil {
			if time.Since(first) > 15*time.Second {
				return errors.New("画面を受信できません")
			}
			continue
		}
		if frame.Sequence == last {
			continue
		}
		previous := last
		last = frame.Sequence
		if e.Trace != nil {
			event := Timing{Stage: "observe", At: lastCheck, Sequence: frame.Sequence, ReceivedAt: frame.ReceivedAt}
			if d.OS == "Android" {
				event.RequestedAt = frame.At
			}
			if previous != 0 && frame.Sequence > previous {
				event.Skipped = frame.Sequence - previous - 1
			}
			if source, ok := s.(interface{ RejectedFrames() uint64 }); ok {
				event.Rejected = source.RejectedFrames()
			}
			e.trace(event)
		}
		// 仕様: docs/spec/screenshot-capture.md#受入基準 — 待機中の設定変更も次の判定に反映する。
		conf = e.Config()
		if conf.Mode != lastMode {
			stable = 0
			captured = false
			compare = comparison{}
			lastMode = conf.Mode
		}
		comparedAt := e.traceStart()
		changed, comparable := compare.changed(frame.Image, conf.Mode == "静的")
		if e.Trace != nil {
			e.trace(Timing{Stage: "compare", At: comparedAt, Duration: time.Since(comparedAt), Sequence: frame.Sequence, Changed: changed, Comparable: comparable})
		}
		if !comparable {
			stable = 0
			captured = false
			e.setProgress("baseline", 0, 0)
			continue
		}
		take := false
		if conf.Mode == "静的" {
			if changed {
				e.setProgress("settling", 0, 0)
				e.Log("変化を検知しました。待機しています…")
				if err := waitForCapture(conf.Settling); err != nil {
					return err
				}
				latest, er := s.Latest()
				if er != nil {
					return er
				}
				// 仕様: docs/spec/screenshot-capture.md#受入基準
				if !frameFresh(latest, time.Now()) {
					compare.rebaseCompared()
					e.setProgress("receiving", 0, 0)
					e.Log("新しい画面を受信できなかったため、撮影を見送りました")
					continue
				}
				frame = latest
				last = latest.Sequence
				take = true
			} else {
				e.setProgress("waiting", 0, 0)
			}
		} else {
			if changed {
				stable = 0
				captured = false
				e.setProgress("moving", 0, 0)
				e.Log("画面動作中…")
			} else if !captured {
				stable++
				e.setProgress("confirming", stable, conf.Frames)
				e.Log(fmt.Sprintf("静止確認: %d/%d", stable, conf.Frames))
				if stable >= conf.Frames {
					take = true
					captured = true
				}
			}
		}
		if take {
			if e.Trace != nil {
				e.trace(Timing{Stage: "decision", At: time.Now(), Sequence: frame.Sequence})
			}
			e.mu.RLock()
			session := e.session
			e.mu.RUnlock()
			// 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
			confirmed := 0
			if conf.Mode != "静的" {
				confirmed = stable
			}
			e.setProgress("saving", stable, conf.Frames)
			if err := e.save(frame.Image, d, e.Config().Prefix, false, session, confirmed); err != nil {
				return err
			}
			// 仕様: docs/spec/screenshot-capture.md#取得画像の受け渡しと保存後の比較
			if conf.Mode == "静的" {
				compare.baseline(frame.Image)
			} else {
				compare.rebaseCompared()
			}
			if conf.Mode == "静的" {
				if err := waitForCapture(500 * time.Millisecond); err != nil {
					return err
				}
				current, _ := s.Latest()
				last = current.Sequence
			}
		}
	}
	return ctx.Err()
}
