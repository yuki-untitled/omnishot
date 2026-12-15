// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md、docs/spec/bugs/LOCAL-009_一括削除・ZIPダウンロードがキャプチャ保存先の外のファイルを扱える.md
package library

import (
	"archive/zip"
	"bytes"
	"image"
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
}
