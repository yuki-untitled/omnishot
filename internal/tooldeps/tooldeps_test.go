// 仕様: docs/spec/bundled-tools.md#受入基準
package tooldeps

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func fixtureZIP(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, contents := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestOfflineCacheRejectsMissingAndTamperedArchives(t *testing.T) {
	t.Chdir(t.TempDir())
	b := fixtureZIP(t, map[string]string{"ios": "tool"})
	a := Archive{ID: "adb-mac", SHA256: digest(b)}
	if _, err := archiveBytes(a, true); err == nil {
		t.Fatal("missing offline cache accepted")
	}
	path := filepath.Join(cacheDir, a.SHA256+".zip")
	if err := atomicWrite(path, b, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveBytes(a, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, 'x'), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveBytes(a, true); err == nil {
		t.Fatal("tampered cache accepted")
	}
}

func TestArchiveRejectsMissingRequiredFile(t *testing.T) {
	b := fixtureZIP(t, map[string]string{"ios": "tool"})
	if _, err := entries(b, map[string]string{"missing.dll": "missing.dll"}); err == nil {
		t.Fatal("missing required entry accepted")
	}
}

func TestSyncChecksAllArchivesBeforeReplacingTools(t *testing.T) {
	// Use the production manifest's file inventory, with small local fixture ZIPs.
	m, err := os.ReadFile("../../" + LockPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(m, &manifest); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for i := range manifest.Archives {
		a := &manifest.Archives[i]
		files := map[string]string{}
		for src := range a.Files {
			files[src] = "fixture-" + src
		}
		b := fixtureZIP(t, files)
		a.SHA256 = digest(b)
		if err := atomicWrite(filepath.Join(cacheDir, a.SHA256+".zip"), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LockPath, b, 0644); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite("bin/mac/adb", []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	last := manifest.Archives[len(manifest.Archives)-1]
	if err := os.Remove(filepath.Join(cacheDir, last.SHA256+".zip")); err != nil {
		t.Fatal(err)
	}
	if err := Sync("all", true); err == nil {
		t.Fatal("incomplete cache accepted")
	}
	old, err := os.ReadFile("bin/mac/adb")
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != "previous" {
		t.Fatal("tools changed before validation completed")
	}
	files := map[string]string{}
	for src := range last.Files {
		files[src] = "fixture-" + src
	}
	archive := fixtureZIP(t, files)
	// ZIP map iteration can change ordering, so restore exactly the locked digest.
	last.SHA256 = digest(archive)
	manifest.Archives[len(manifest.Archives)-1] = last
	b, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LockPath, b, 0644); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(filepath.Join(cacheDir, last.SHA256+".zip"), archive, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Sync("all", true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("bin/win/AdbWinApi.dll")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fixture-platform-tools/AdbWinApi.dll" {
		t.Fatal("wrong tool extracted")
	}
}
