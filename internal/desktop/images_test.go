// 仕様: docs/spec/gallery.md#縮小画像の再利用、docs/spec/bugs/LOCAL-009_一括削除・ZIPダウンロードがキャプチャ保存先の外のファイルを扱える.md
package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/yuki-untitled/omnishot/internal/library"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestThumbnailCacheStillValidatesOriginal(t *testing.T) {
	store, err := library.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.Save(image.NewNRGBA(image.Rect(0, 0, 640, 1000)), "", library.Metadata{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{ctx: context.Background(), store: store, temp: t.TempDir()}
	handler := app.imageHandler()
	request := func(file, size string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/capture?file="+url.QueryEscape(file)+"&size="+size, nil))
		return w
	}
	first := request(item.File, "")
	if first.Code != http.StatusOK {
		t.Fatalf("initial thumbnail: %d", first.Code)
	}
	thumb, err := jpeg.Decode(bytes.NewReader(first.Body.Bytes()))
	if err != nil || thumb.Bounds().Dx() > 320 || thumb.Bounds().Dy() > 400 {
		t.Fatal("thumbnail dimensions or format changed", err)
	}
	cache := filepath.Join(app.temp, fmt.Sprintf("thumb-%x.jpg", sha256.Sum256([]byte(item.File))))
	if _, err := os.Stat(cache); err != nil {
		t.Fatal("thumbnail not cached", err)
	}
	// The cache can be used without decoding the original again.
	original := filepath.Join(store.Dir, item.File)
	if err := os.WriteFile(original, []byte("not a PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	cached := request(item.File, "")
	if cached.Code != 200 || !bytes.Equal(cached.Body.Bytes(), first.Body.Bytes()) {
		t.Fatal("cached thumbnail not reused")
	}
	// Original requests must keep using the original, never the thumbnail cache.
	full := request(item.File, "original")
	if full.Code != 200 || full.Body.String() != "not a PNG" || full.Header().Get("Content-Type") != "image/png" {
		t.Fatal("original endpoint changed")
	}
	if err := store.Delete([]string{item.File}); err != nil {
		t.Fatal(err)
	}
	if request(item.File, "").Code != 404 {
		t.Fatal("deleted image served from cache")
	}
	for _, file := range []string{"../outside.png", "unregistered.png"} {
		cache := filepath.Join(app.temp, fmt.Sprintf("thumb-%x.jpg", sha256.Sum256([]byte(file))))
		if err := os.WriteFile(cache, first.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if request(file, "").Code != 404 {
			t.Fatal("unregistered cached image accepted")
		}
	}
}
