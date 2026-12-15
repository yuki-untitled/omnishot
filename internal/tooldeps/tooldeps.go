// 仕様: docs/spec/bundled-tools.md
package tooldeps

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const LockPath = "tool-dependencies.json"
const cacheDir = ".cache/tooldeps"
const maxArchive = 256 << 20

var client = &http.Client{Timeout: 2 * time.Minute}

type Archive struct {
	ID       string            `json:"id"`
	Platform string            `json:"platform"`
	Version  string            `json:"version"`
	URL      string            `json:"url"`
	SHA256   string            `json:"sha256"`
	Files    map[string]string `json:"files"`
}
type Manifest struct {
	Schema   int       `json:"schema"`
	Archives []Archive `json:"archives"`
}

func fetch(address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return nil, fmt.Errorf("HTTPS URL required: %s", address)
	}
	resp, err := client.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", address, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxArchive {
		return nil, fmt.Errorf("download exceeds size limit: %s", address)
	}
	return b, nil
}

func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func atomicWrite(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tooldeps-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func validate(m Manifest) error {
	if m.Schema != 1 || len(m.Archives) != 5 {
		return fmt.Errorf("invalid tool manifest schema or archive count")
	}
	required := map[string]bool{"adb-mac": false, "adb-win": false, "go-ios-mac": false, "go-ios-win": false, "wintun-win": false}
	targets := map[string]bool{}
	for _, a := range m.Archives {
		seen, exists := required[a.ID]
		if !exists || seen {
			return fmt.Errorf("unknown or duplicate archive: %s", a.ID)
		}
		required[a.ID] = true
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("invalid URL: %s", a.ID)
		}
		h, err := hex.DecodeString(a.SHA256)
		if err != nil || len(h) != 32 || a.SHA256 != strings.ToLower(a.SHA256) || a.Version == "" || len(a.Files) == 0 {
			return fmt.Errorf("invalid version, hash or files: %s", a.ID)
		}
		if a.Platform != "mac" && a.Platform != "win" {
			return fmt.Errorf("invalid platform: %s", a.ID)
		}
		for _, dest := range a.Files {
			if dest == "." || dest == "" || strings.ContainsAny(dest, "/\\:") {
				return fmt.Errorf("invalid destination: %s", dest)
			}
			key := a.Platform + "/" + dest
			if targets[key] {
				return fmt.Errorf("duplicate destination: %s", key)
			}
			targets[key] = true
		}
	}
	for _, name := range []string{"mac/adb", "mac/go-ios", "win/adb.exe", "win/AdbWinApi.dll", "win/AdbWinUsbApi.dll", "win/go-ios.exe", "win/wintun.dll"} {
		if !targets[name] {
			return fmt.Errorf("missing required tool: %s", name)
		}
	}
	return nil
}

func readManifest() (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(LockPath)
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	return m, validate(m)
}

func archiveBytes(a Archive, offline bool) ([]byte, error) {
	path := filepath.Join(cacheDir, a.SHA256+".zip")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) && !offline {
		b, err = fetch(a.URL)
		if err != nil {
			return nil, err
		}
		if digest(b) != a.SHA256 {
			return nil, fmt.Errorf("SHA-256 mismatch: %s (expected %s)", a.ID, a.SHA256)
		}
		if err = atomicWrite(path, b, 0644); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("cache unavailable for %s: %w", a.ID, err)
	}
	if digest(b) != a.SHA256 {
		return nil, fmt.Errorf("SHA-256 mismatch in cache: %s", a.ID)
	}
	return b, nil
}

func entries(b []byte, files map[string]string) (map[string][]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for source, dest := range files {
		f, err := r.Open(source)
		if err != nil {
			return nil, fmt.Errorf("missing archive entry %s: %w", source, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxArchive+1))
		closeErr := f.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(data) == 0 || len(data) > maxArchive {
			return nil, fmt.Errorf("invalid entry size: %s", source)
		}
		out[dest] = data
	}
	return out, nil
}

// Sync prepares only locked, verified files. No latest-version lookup occurs here.
func Sync(platform string, offline bool) error {
	if platform != "mac" && platform != "win" && platform != "all" {
		return fmt.Errorf("platform must be mac, win or all")
	}
	m, err := readManifest()
	if err != nil {
		return err
	}
	pending := map[string][]byte{}
	for _, a := range m.Archives {
		if platform != "all" && a.Platform != platform {
			continue
		}
		b, err := archiveBytes(a, offline)
		if err != nil {
			return err
		}
		extracted, err := entries(b, a.Files)
		if err != nil {
			return fmt.Errorf("%s: %w", a.ID, err)
		}
		for dest, data := range extracted {
			pending[filepath.Join("bin", a.Platform, dest)] = data
		}
	}
	// Validate every archive before changing the embedded files.
	for path, data := range pending {
		mode := os.FileMode(0644)
		if filepath.Ext(path) == "" || strings.HasSuffix(path, ".exe") {
			mode = 0755
		}
		old, err := os.ReadFile(path)
		if err == nil && bytes.Equal(old, data) {
			if err := os.Chmod(path, mode); err != nil {
				return err
			}
			continue
		}
		if err := atomicWrite(path, data, mode); err != nil {
			return err
		}
	}
	return nil
}

// Update resolves official stable releases and records candidates; it does not certify devices.
func Update() error {
	b, err := fetch("https://api.github.com/repos/danielpaulus/go-ios/releases/latest")
	if err != nil {
		return err
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err = json.Unmarshal(b, &release); err != nil {
		return err
	}
	if release.Draft || release.Prerelease || release.Tag == "" {
		return fmt.Errorf("go-ios release is not stable")
	}
	m := Manifest{Schema: 1}
	expected := map[string]string{}
	for _, p := range []string{"mac", "win"} {
		assetName := "go-ios-" + p + ".zip"
		for _, asset := range release.Assets {
			if asset.Name != assetName {
				continue
			}
			src, dst := "ios", "go-ios"
			if p == "win" {
				src += ".exe"
				dst += ".exe"
			}
			a := Archive{ID: "go-ios-" + p, Platform: p, Version: release.Tag, URL: asset.URL, Files: map[string]string{src: dst}}
			m.Archives = append(m.Archives, a)
			expected[a.ID] = asset.Digest
		}
	}
	if len(m.Archives) != 2 {
		return fmt.Errorf("go-ios Mac or Windows release asset missing")
	}
	for _, p := range []string{"mac", "win"} {
		osName := "darwin"
		files := map[string]string{"platform-tools/adb": "adb", "platform-tools/NOTICE.txt": "adb-NOTICE.txt"}
		if p == "win" {
			osName = "windows"
			files = map[string]string{"platform-tools/adb.exe": "adb.exe", "platform-tools/AdbWinApi.dll": "AdbWinApi.dll", "platform-tools/AdbWinUsbApi.dll": "AdbWinUsbApi.dll", "platform-tools/NOTICE.txt": "adb-NOTICE.txt"}
		}
		m.Archives = append(m.Archives, Archive{ID: "adb-" + p, Platform: p, URL: "https://dl.google.com/android/repository/platform-tools-latest-" + osName + ".zip", Files: files})
	}
	m.Archives = append(m.Archives, Archive{ID: "wintun-win", Platform: "win", Version: "0.14.1", URL: "https://www.wintun.net/builds/wintun-0.14.1.zip", SHA256: "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51", Files: map[string]string{"wintun/bin/amd64/wintun.dll": "wintun.dll", "wintun/LICENSE.txt": "wintun-LICENSE.txt"}})
	adbVersion := ""
	for i := range m.Archives {
		a := &m.Archives[i]
		b, err := fetch(a.URL)
		if err != nil {
			return err
		}
		hash := digest(b)
		if a.SHA256 != "" && a.SHA256 != hash {
			return fmt.Errorf("SHA-256 mismatch: %s", a.ID)
		}
		if d := expected[a.ID]; d != "" && d != "sha256:"+hash {
			return fmt.Errorf("release digest mismatch: %s", a.ID)
		}
		a.SHA256 = hash
		if strings.HasPrefix(a.ID, "adb-") {
			props, err := entries(b, map[string]string{"platform-tools/source.properties": "properties"})
			if err != nil {
				return err
			}
			for _, line := range strings.Split(string(props["properties"]), "\n") {
				key, value, ok := strings.Cut(line, "=")
				if ok && strings.TrimSpace(key) == "Pkg.Revision" {
					a.Version = strings.TrimSpace(value)
				}
			}
			// Official latest URLs are the stable channel; reject preview revision suffixes too.
			if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(a.Version) {
				return fmt.Errorf("invalid stable adb revision: %s", a.Version)
			}
			if adbVersion != "" && adbVersion != a.Version {
				return fmt.Errorf("adb versions differ between Mac and Windows")
			}
			adbVersion = a.Version
			// Prefer a versioned official URL when it serves the identical archive.
			osName := "darwin"
			if a.Platform == "win" {
				osName = "windows"
			}
			pinnedURL := "https://dl.google.com/android/repository/platform-tools_r" + a.Version + "-" + osName + ".zip"
			if pinned, err := fetch(pinnedURL); err == nil && digest(pinned) == hash {
				a.URL = pinnedURL
			}
		}
		if _, err := entries(b, a.Files); err != nil {
			return err
		}
		if err := atomicWrite(filepath.Join(cacheDir, hash+".zip"), b, 0644); err != nil {
			return err
		}
	}
	if err := validate(m); err != nil {
		return err
	}
	b, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(LockPath, append(b, '\n'), 0644)
}
