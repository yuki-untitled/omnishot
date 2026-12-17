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
	"strings"
	"testing"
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
