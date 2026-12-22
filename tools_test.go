// 仕様: docs/spec/bugs/LOCAL-053_Windowsで毎回adbのネットワークアクセス許可が表示される.md#受入基準
package omnishot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func TestToolsDirectoryAcrossSessions(t *testing.T) {
	root := t.TempDir()
	cacheDir := func() (string, error) { return root, nil }
	first, err := toolsDirectory("session-one", "windows", cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := toolsDirectory("session-two", "windows", cacheDir)
	if err != nil || first != second || first != filepath.Join(root, "OmniShot", "tools") {
		t.Fatalf("Windows paths changed: %q / %q: %v", first, second, err)
	}
	missing := errors.New("no user storage")
	fail := func() (string, error) { return "", missing }
	if dir, err := toolsDirectory("temporary-fallback", "windows", fail); dir != "" || !errors.Is(err, missing) {
		t.Fatalf("must not fall back to temp: %q, %v", dir, err)
	}
	if dir, err := toolsDirectory("mac-session", "darwin", fail); dir != "mac-session" || err != nil {
		t.Fatalf("Mac storage changed: %q, %v", dir, err)
	}
}

func TestToolsReuseAndRepair(t *testing.T) {
	source := fstest.MapFS{
		"bin/adb.exe":          {Data: []byte("bundled adb")},
		"bin/AdbWinUsbApi.dll": {Data: []byte("bundled USB dll")},
		"bin/adb-NOTICE.txt":   {Data: []byte("bundled adb notice")},
		"bin/AdbWinApi.dll":    {Data: []byte("bundled adb dll")},
	}
	dir := filepath.Join(t.TempDir(), "OmniShot", "tools")
	if err := extractTools(dir, source, "bin"); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1600000000, 0)
	for name := range source {
		path := filepath.Join(dir, filepath.Base(name))
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := extractTools(dir, source, "bin"); err != nil {
		t.Fatal(err)
	}
	for name := range source {
		info, err := os.Stat(filepath.Join(dir, filepath.Base(name)))
		if err != nil || !info.ModTime().Equal(old) {
			t.Fatalf("matching file was rewritten: %s, %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "adb.exe"), []byte("corrupt"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "AdbWinUsbApi.dll")); err != nil {
		t.Fatal(err)
	}
	source["bin/adb-NOTICE.txt"].Data = []byte("updated adb notice")
	if err := extractTools(dir, source, "bin"); err != nil {
		t.Fatal(err)
	}
	for name, file := range source {
		data, err := os.ReadFile(filepath.Join(dir, filepath.Base(name)))
		if err != nil || string(data) != string(file.Data) {
			t.Fatalf("tool not restored: %s, %v", name, err)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != len(source) {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}

func TestToolsUpdateFailure(t *testing.T) {
	dir := t.TempDir()
	// A directory at the executable path must produce an error, not success using stale content.
	if err := os.Mkdir(filepath.Join(dir, "adb.exe"), 0700); err != nil {
		t.Fatal(err)
	}
	source := fstest.MapFS{"bin/adb.exe": {Data: []byte("new adb")}}
	if err := extractTools(dir, source, "bin"); err == nil {
		t.Fatal("update failure was ignored")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "adb.exe" {
		t.Fatalf("failed update left temporary files: %v, %v", files, err)
	}
}
