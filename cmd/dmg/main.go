// 仕様: docs/spec/mac-distribution.md#受入基準
// Build a read-only Mac installer from an already signed application bundle.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/leaanthony/dmg/dmg"
)

func main() {
	app := flag.String("app", "dist/OmniShot.app", "signed OmniShot application bundle")
	output := flag.String("output", "dist/OmniShot.dmg", "destination DMG")
	flag.Parse()
	if err := build(*app, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(*output)
}

// 仕様: docs/spec/mac-distribution.md#期待する動作what
func build(app, output string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("create DMG on macOS")
	}
	if filepath.Ext(output) != ".dmg" {
		return fmt.Errorf("output must end in .dmg")
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "OmniShot")); err != nil {
		return fmt.Errorf("application executable: %w", err)
	}
	if err := run("codesign", "--verify", "--deep", "--strict", app); err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "omnishot-dmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	app, icon, err := prepareRoundedApp(app, stage)
	if err != nil {
		return fmt.Errorf("rounded installer icon: %w", err)
	}
	background, err := makeBackground(stage)
	if err != nil {
		return fmt.Errorf("installer background: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		return err
	}
	image := filepath.Join(stage, "OmniShot.dmg")
	// 仕様: docs/spec/mac-distribution.md#受入基準
	// Write Finder metadata directly; CI needs no Finder/AppleScript session.
	if err := dmg.Build(dmg.Options{
		VolumeName:             "OmniShot",
		OutputPath:             image,
		Files:                  map[string]string{"OmniShot.app": app},
		AddApplicationsSymlink: true,
		Window:                 dmg.WindowConfig{X: 200, Y: 160, Width: windowWidth, Height: windowHeight},
		Icon:                   dmg.IconConfig{Size: 128, TextSize: 13, GridSpace: 100},
		IconPositions: map[string]dmg.IconPosition{
			"OmniShot.app": {X: appX, Y: iconsY},
			"Applications": {X: applicationsX, Y: iconsY},
		},
		Background: &dmg.BackgroundConfig{File: background},
		VolumeIcon: icon,
		FileIcon:   icon,
		Backend:    dmg.BackendHdiutil,
		Format:     dmg.FormatUDZO,
	}); err != nil {
		return err
	}
	if err := run("hdiutil", "verify", image); err != nil {
		return err
	}
	// ditto also supports destinations on a different filesystem from the staging directory.
	return run("ditto", image, output)
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
