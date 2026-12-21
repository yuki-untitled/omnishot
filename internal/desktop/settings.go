// 仕様: docs/spec/screenshot-capture.md、docs/spec/web-ui-migration.md#保守性と操作の仕上げ
package desktop

import (
	"errors"
	"math"
	"time"

	"github.com/yuki-untitled/omnishot/internal/capture"
)

type Settings struct {
	Mode     string  `json:"mode"`
	Prefix   string  `json:"prefix"`
	Interval float64 `json:"interval"`
	Settling float64 `json:"settling"`
	Frames   int     `json:"frames"`
}

func (s Settings) config() (capture.Config, error) {
	// Hidden controls must not invalidate the active mode.
	if s.Mode == "静的" {
		s.Frames = 3
	} else if s.Mode == "動的" {
		s.Settling = 1
	}
	valid := func(v, lo, hi float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= lo && v <= hi }
	if (s.Mode != "静的" && s.Mode != "動的") || !valid(s.Interval, .1, 30) || !valid(s.Settling, .1, 30) || s.Frames < 1 || s.Frames > 10 {
		return capture.Config{}, errors.New("チェック間隔・静止待ち時間は0.1〜30秒、判定回数は1〜10回で指定してください")
	}
	return capture.Config{Mode: s.Mode, Prefix: s.Prefix, Interval: time.Duration(s.Interval * float64(time.Second)), Settling: time.Duration(s.Settling * float64(time.Second)), Frames: s.Frames}, nil
}
func (a *App) Configure(settings Settings) error {
	c, err := settings.config()
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return errors.New("終了処理中です")
	}
	a.engine.Configure(c)
	return nil
}
