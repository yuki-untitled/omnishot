// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md、docs/spec/bugs/LOCAL-009_一括削除・ZIPダウンロードがキャプチャ保存先の外のファイルを扱える.md
package library

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func saveItem(t *testing.T, s *Store, session int) Item {
	t.Helper()
	item, err := s.Save(image.NewNRGBA(image.Rect(0, 0, 4, 8)), "shot", Metadata{OS: "Android"}, session)
	if err != nil {
		t.Fatal(err)
	}
	return item
}
func TestCaptureDoesNotOverwriteAndExportsOnlyImages(t *testing.T) {
	s := makeStore(t)
	id := s.Begin()
	a, b := saveItem(t, s, id), saveItem(t, s, id)
	if a.File == b.File {
		t.Fatal("capture overwritten")
	}
	if err := s.Rename(a.File, "../custom"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(b.File, "../custom"); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := s.Export(&data, []string{a.File, b.File}, false); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data.Bytes()), int64(data.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 {
		t.Fatalf("ZIP contains %d entries", len(archive.File))
	}
	seen := map[string]bool{}
	for _, f := range archive.File {
		if strings.ContainsAny(f.Name, "/\\") || !strings.HasSuffix(f.Name, ".png") || seen[f.Name] {
			t.Fatalf("unsafe or duplicate entry %q", f.Name)
		}
		seen[f.Name] = true
	}
}
func TestExportRejectsInvalidInputBeforeWriting(t *testing.T) {
	s := makeStore(t)
	a := saveItem(t, s, 0)
	var output bytes.Buffer
	if err := s.Export(&output, []string{a.File, "../outside.png"}, false); err == nil {
		t.Fatal("invalid input accepted")
	}
	if output.Len() != 0 {
		t.Fatal("partial ZIP emitted before validating input")
	}
}

type pausedZIPWriter struct {
	started chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (w *pausedZIPWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		close(w.started)
		<-w.resume
	})
	return len(p), nil
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能
func TestZIPOutputDoesNotBlockSave(t *testing.T) {
	s := makeStore(t)
	item := saveItem(t, s, 0)
	w := &pausedZIPWriter{started: make(chan struct{}), resume: make(chan struct{})}
	exported := make(chan error, 1)
	go func() { exported <- s.Export(w, []string{item.File}, false) }()
	var resumed sync.Once
	resume := func() { resumed.Do(func() { close(w.resume) }) }
	defer func() {
		resume()
		if err := <-exported; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("ZIP did not start writing")
	}
	saved := make(chan error, 1)
	go func() {
		_, err := s.Save(image.NewNRGBA(image.Rect(0, 0, 4, 8)), "shot", Metadata{}, 0)
		saved <- err
	}()
	select {
	case err := <-saved:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Error("save is blocked by ZIP output")
		resume()
		<-saved
	}
}

// 仕様: docs/spec/gallery.md#一覧の更新負荷
func TestGroupsSinceSkipsUnchangedGallery(t *testing.T) {
	s := makeStore(t)
	groups, revision := s.GroupsSince("", false, nil)
	if groups == nil || len(groups) != 0 {
		t.Fatal("full empty gallery must contain an empty list")
	}
	checkChange := func(want int) {
		t.Helper()
		groups, next := s.GroupsSince("", false, &revision)
		if next == revision || len(groups) != 1 || len(groups[0].Items) != want {
			t.Fatalf("expected %d items at a new revision, got %v at %d", want, groups, next)
		}
		revision = next
		if groups, next := s.GroupsSince("", false, &revision); groups != nil || next != revision {
			t.Fatal("unchanged revision returned gallery data")
		}
	}
	id := s.Begin()
	a, b := saveItem(t, s, id), saveItem(t, s, id)
	checkChange(2)
	if err := s.Rename(a.File, "renamed"); err != nil {
		t.Fatal(err)
	}
	checkChange(2)
	s.RenameSession(id, "renamed session")
	checkChange(2)
	if err := s.Move(a.File, b.File, false); err != nil {
		t.Fatal(err)
	}
	checkChange(2)
	s.ResetOrder()
	checkChange(2)
	if err := s.Delete([]string{a.File}); err != nil {
		t.Fatal(err)
	}
	checkChange(1)
}

// 仕様: docs/spec/gallery.md#一覧の更新負荷
func TestGallerySinceSingleAddition(t *testing.T) {
	s := makeStore(t)
	id := s.Begin()
	first := saveItem(t, s, id)
	_, _, revision := s.GallerySince("Android", false, nil)
	added := saveItem(t, s, id)

	tied := first
	tied.At = added.At
	s.items[first.File] = tied
	for _, newest := range []bool{false, true} {
		groups, delta, next := s.GallerySince("Android", newest, &revision)
		if groups != nil || delta == nil || delta.Item != added || next != revision+1 {
			t.Fatalf("expected single addition, got groups=%v addition=%v revision=%d", groups, delta, next)
		}
		full, _, _ := s.GallerySince("Android", newest, nil)
		if patched := slices.Insert([]Item{tied}, delta.Index, delta.Item); !slices.Equal(patched, full[0].Items) {
			t.Fatalf("newest=%v: applying addition at %d does not match the full list", newest, delta.Index)
		}
		groups, delta, unchanged := s.GallerySince("Android", newest, &next)
		if groups != nil || delta != nil || unchanged != next {
			t.Fatal("unchanged revision returned gallery data")
		}
	}

	groups, delta, next := s.GallerySince("iOS", true, &revision)
	if groups != nil || delta != nil || next != revision+1 {
		t.Fatal("a filtered-out addition should only advance the revision")
	}
}

// 仕様: docs/spec/gallery.md#一覧の更新負荷
func TestGallerySinceFallsBackToFullList(t *testing.T) {
	s := makeStore(t)
	id := s.Begin()
	_, _, revision := s.GallerySince("Android", false, nil)
	a := saveItem(t, s, id)
	checkFull := func(since uint64, want int) uint64 {
		t.Helper()
		groups, delta, next := s.GallerySince("Android", false, &since)
		if delta != nil || len(groups) != 1 || len(groups[0].Items) != want || next <= since {
			t.Fatalf("expected full list with %d items, got %v, %v at %d", want, groups, delta, next)
		}
		return next
	}
	beforeSecond := checkFull(revision, 1)
	b := saveItem(t, s, id)
	checkFull(revision, 2)
	if err := s.Move(a.File, b.File, false); err != nil {
		t.Fatal(err)
	}
	beforeThird := checkFull(beforeSecond+1, 2)
	c := saveItem(t, s, id)
	beforeRename := checkFull(beforeThird, 3)
	if err := s.Rename(c.File, "renamed"); err != nil {
		t.Fatal(err)
	}
	checkFull(beforeRename, 3)
}

func TestSessionOrderCanMoveToBothEnds(t *testing.T) {
	s := makeStore(t)
	id := s.Begin()
	a, b, c := saveItem(t, s, id), saveItem(t, s, id), saveItem(t, s, id)
	if err := s.Move(a.File, c.File, false); err != nil {
		t.Fatal(err)
	}
	if got := s.SessionFiles(id); strings.Join(got, ",") != strings.Join([]string{b.File, c.File, a.File}, ",") {
		t.Fatalf("move to end: %v", got)
	}
	if err := s.Move(a.File, b.File, false); err != nil {
		t.Fatal(err)
	}
	if got := s.SessionFiles(id); got[0] != a.File {
		t.Fatalf("move to beginning: %v", got)
	}
	unclassified := saveItem(t, s, 0)
	if s.Move(unclassified.File, a.File, false) == nil {
		t.Fatal("cross-session move accepted")
	}
	d := saveItem(t, s, id)
	if got := s.SessionFiles(id); got[len(got)-1] != d.File {
		t.Fatal("new capture not appended to manual order")
	}
}
func TestReadRejectsReplacedImageSymlink(t *testing.T) {
	s := makeStore(t)
	a := saveItem(t, s, 0)
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.Dir, a.File)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.Dir, a.File)); err != nil {
		t.Skip("symlinks unavailable", err)
	}
	if _, err := s.Read(a.File); err == nil {
		t.Fatal("symlink followed outside capture directory")
	}
	if err := s.Check(a.File); err == nil {
		t.Fatal("symlink accepted for cached thumbnail")
	}
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能、docs/spec/gallery.md#縮小画像の再利用
func TestMeasuredSaveRetainsPixelsMetadataAndValidation(t *testing.T) {
	s := makeStore(t)
	img := image.NewNRGBA(image.Rect(0, 0, 6, 8))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 13)
	}
	for i := 0; i < 3; i++ {
		item, detail, err := s.SaveMeasured(img, "test", Metadata{OS: "Android", Manual: true}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if detail.PNGAt.IsZero() || detail.MetadataAt.Before(detail.PNGAt) || detail.PNG < 0 || detail.Metadata < 0 || detail.MetadataFailed {
			t.Fatalf("incorrect timing: %+v", detail)
		}
		if item.Meta.Width != 6 || item.Meta.Height != 8 || !item.Meta.Manual {
			t.Fatal("metadata changed")
		}
		data, err := s.Read(item.File)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < 8; y++ {
			for x := 0; x < 6; x++ {
				r, g, b, a := decoded.At(x, y).RGBA()
				r0, g0, b0, a0 := img.At(x, y).RGBA()
				if r != r0 || g != g0 || b != b0 || a != a0 {
					t.Fatal("PNG pixels changed")
				}
			}
		}
		if err := s.Check(item.File); err != nil {
			t.Fatal(err)
		}
		if err := s.Delete([]string{item.File}); err != nil {
			t.Fatal(err)
		}
		if s.Check(item.File) == nil {
			t.Fatal("deleted image accepted")
		}
	}
	for _, file := range []string{"../outside.png", "not-registered.png", "", `a\b.png`} {
		if s.Check(file) == nil {
			t.Fatalf("unsafe image accepted: %s", file)
		}
	}
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能
func TestMeasuredSaveKeepsPNGOnMetadataFailure(t *testing.T) {
	s := makeStore(t)
	if err := os.Mkdir(filepath.Join(s.Dir, "metadata.json"), 0700); err != nil {
		t.Fatal(err)
	}
	warned := false
	s.Warning = func(error) { warned = true }
	item, detail, err := s.SaveMeasured(image.NewGray(image.Rect(0, 0, 2, 2)), "", Metadata{}, 0)
	if err != nil || !warned || !detail.MetadataFailed {
		t.Fatalf("metadata failure changed PNG success: %v %+v", err, detail)
	}
	if _, err := s.Read(item.File); err != nil {
		t.Fatal("saved PNG lost", err)
	}
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能
func BenchmarkPNGBufferReuse(b *testing.B) {
	img := image.NewNRGBA(image.Rect(0, 0, 720, 1612))
	for y := 0; y < 1612; y++ {
		for x := 0; x < 720; x++ {
			i := y*img.Stride + x*4
			img.Pix[i] = byte(x / 8)
			img.Pix[i+1] = byte(y / 8)
			img.Pix[i+2] = byte((x + y) / 16)
			img.Pix[i+3] = 255
		}
	}
	for _, reuse := range []bool{false, true} {
		name := "default"
		if reuse {
			name = "pooled"
		}
		b.Run(name, func(b *testing.B) {
			var pool pngBufferPool
			encoder := png.Encoder{}
			if reuse {
				encoder.BufferPool = &pool
			}
			if err := encoder.Encode(io.Discard, img); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := encoder.Encode(io.Discard, img); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
