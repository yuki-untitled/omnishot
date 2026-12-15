// 仕様: docs/spec/go-native-migration.md#制約関連機能
// Native packaging runs on the target OS because the Fyne desktop driver uses CGO.
package main

import (
	"encoding/xml"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/yuki-untitled/omnishot/internal/tooldeps"
)

func main() {
	version := flag.String("version", "dev", "release version (vX.Y.Z), or dev")
	offline := flag.Bool("offline-tools", false, "prepare locked tools from cache only")
	flag.Parse()
	if *version != "dev" && !regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`).MatchString(*version) {
		fail(fmt.Errorf("invalid version: %s", *version))
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		fail(fmt.Errorf("package on macOS or Windows"))
	}
	// 仕様: docs/spec/bundled-tools.md#受入基準
	platform := "mac"
	if runtime.GOOS == "windows" {
		platform = "win"
	}
	if err := tooldeps.Sync(platform, *offline); err != nil {
		fail(err)
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		fail(err)
	}
	output := filepath.Join("dist", "OmniShot.exe")
	flags := "-s -w -X main.version=" + *version
	if runtime.GOOS == "darwin" {
		contents := filepath.Join("dist", "OmniShot.app", "Contents")
		for _, dir := range []string{"MacOS", "Resources"} {
			if err := os.MkdirAll(filepath.Join(contents, dir), 0755); err != nil {
				fail(err)
			}
		}
		output = filepath.Join(contents, "MacOS", "OmniShot")
		icon, err := os.ReadFile("myicon.icns")
		if err != nil {
			fail(err)
		}
		if err := os.WriteFile(filepath.Join(contents, "Resources", "OmniShot.icns"), icon, 0644); err != nil {
			fail(err)
		}
		numeric := strings.TrimPrefix(*version, "v")
		if numeric == "dev" {
			numeric = "0.0.0"
		}
		var escaped strings.Builder
		if err := xml.EscapeText(&escaped, []byte(numeric)); err != nil {
			fail(err)
		}
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>OmniShot</string>
<key>CFBundleDisplayName</key><string>OmniShot</string>
<key>CFBundleIdentifier</key><string>io.github.yuki-untitled.omnishot</string>
<key>CFBundleExecutable</key><string>OmniShot</string>
<key>CFBundleIconFile</key><string>OmniShot.icns</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>` + escaped.String() + `</string>
<key>CFBundleVersion</key><string>` + escaped.String() + `</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
`
		if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0644); err != nil {
			fail(err)
		}
	} else {
		flags += " -H=windowsgui"
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", flags, "-o", output, "./cmd/omnishot")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fail(err)
	}
	manifest, err := os.ReadFile(tooldeps.LockPath)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join("dist", tooldeps.LockPath), manifest, 0644); err != nil {
		fail(err)
	}
	fmt.Println(output)
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
