// 仕様: docs/spec/web-ui-migration.md（縮小画像と原寸プレビュー）、docs/spec/bugs/LOCAL-009_一括削除・ZIPダウンロードがキャプチャ保存先の外のファイルを扱える.md
package desktop

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
)

func (a *App) imageHandler() http.Handler {
	// Limit simultaneous decodes; thumbnail bytes are cached on disk, not in Go memory.
	slots := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/capture" {
			http.NotFound(w, r)
			return
		}
		a.mu.Lock()
		if a.closing {
			a.mu.Unlock()
			http.Error(w, "終了処理中", http.StatusServiceUnavailable)
			return
		}
		a.workers.Add(1)
		a.mu.Unlock()
		defer a.workers.Done()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-a.ctx.Done():
			return
		case <-r.Context().Done():
			return
		}
		file := r.URL.Query().Get("file")
		// 仕様: docs/spec/gallery.md#縮小画像の再利用
		if err := a.store.Check(file); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Query().Get("size") == "original" {
			data, err := a.store.Read(file)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
			return
		}
		cache := filepath.Join(a.temp, fmt.Sprintf("thumb-%x.jpg", sha256.Sum256([]byte(file))))
		thumb, err := os.ReadFile(cache)
		if err != nil {
			data, readErr := a.store.Read(file)
			if readErr != nil {
				http.NotFound(w, r)
				return
			}
			img, _, decodeErr := image.Decode(bytes.NewReader(data))
			if decodeErr != nil {
				http.Error(w, "画像を読み込めません", 500)
				return
			}
			b := img.Bounds()
			width, height := b.Dx(), b.Dy()
			if width > 320 {
				height = max(1, height*320/width)
				width = 320
			}
			if height > 400 {
				width = max(1, width*400/height)
				height = 400
			}
			small := image.NewRGBA(image.Rect(0, 0, width, height))
			draw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Src, nil)
			var out bytes.Buffer
			if jpeg.Encode(&out, small, &jpeg.Options{Quality: 82}) != nil {
				http.Error(w, "画像を縮小できません", 500)
				return
			}
			thumb = out.Bytes()
			_ = os.WriteFile(cache, thumb, 0600)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(thumb)
	})
}
