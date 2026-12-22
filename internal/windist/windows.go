// Package windist builds Windows distribution artifacts without runtime dependencies.
// 仕様: docs/spec/windows-distribution.md#受入基準
package windist

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func numericVersion(version string) (string, error) {
	if version == "dev" {
		return "0.0.0", nil
	}
	numeric := strings.TrimPrefix(version, "v")
	if !regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`).MatchString(numeric) {
		return "", fmt.Errorf("invalid Windows version: %s", version)
	}
	for _, part := range strings.Split(numeric, ".") {
		if _, err := strconv.ParseUint(part, 10, 16); err != nil {
			return "", fmt.Errorf("Windows version component must be 0..65535: %s", version)
		}
	}
	return numeric, nil
}

// WithResources embeds the icon Wails loads as resource 3, and removes the build-only object.
// 仕様: docs/spec/windows-distribution.md#受入基準
func WithResources(root, version string, build func() error) (result error) {
	numeric, err := numericVersion(version)
	if err != nil {
		return err
	}
	compiler, err := exec.LookPath("windres")
	if err != nil {
		return fmt.Errorf("Windows icon resources require MinGW-w64 windres on PATH: %w", err)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "omnishot-resources-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	resource := filepath.Join(root, "cmd", "omnishot", "omnishot_windows_amd64.syso")
	// Never overwrite an object belonging to a different build or the developer.
	file, err := os.OpenFile(resource, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(resource); err != nil && result == nil {
			result = err
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	icon := strconv.Quote(filepath.ToSlash(filepath.Join(root, "packaging", "windows", "OmniShot.ico")))
	manifest := strconv.Quote(filepath.ToSlash(filepath.Join(root, "packaging", "windows", "app.manifest")))
	rc := fmt.Sprintf(`// Specification: docs/spec/windows-distribution.md
3 ICON %s
1 24 %s
1 VERSIONINFO
FILEVERSION %s,0
PRODUCTVERSION %s,0
FILEOS 0x40004
FILETYPE 1
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "040904b0"
    BEGIN
      VALUE "FileDescription", "OmniShot\0"
      VALUE "FileVersion", "%s\0"
      VALUE "ProductName", "OmniShot\0"
      VALUE "ProductVersion", "%s\0"
      VALUE "OriginalFilename", "OmniShot.exe\0"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x409, 1200
  END
END
`, icon, manifest, strings.ReplaceAll(numeric, ".", ","), strings.ReplaceAll(numeric, ".", ","), version, version)
	input := filepath.Join(temp, "app.rc")
	if err := os.WriteFile(input, []byte(rc), 0600); err != nil {
		return err
	}
	if err := run(compiler, "--target=pe-x86-64", "--input-format=rc", "--output-format=coff", "--codepage=65001", "--input="+input, "--output="+resource); err != nil {
		return fmt.Errorf("Windows resources: %w", err)
	}
	return build()
}

// Create writes only setup and portable artifacts; the bare exe stays a build intermediate.
// 仕様: docs/spec/windows-distribution.md#実現内容what
func Create(root, dist, version string, bundleADB bool) error {
	numeric, err := numericVersion(version)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	compiler, err := findInnoSetup()
	if err != nil {
		return err
	}
	dist = filepath.Join(root, dist)
	base := "OmniShot-windows-x64"
	if version != "dev" {
		base = "OmniShot-v" + numeric + "-windows-x64"
	}
	args := []string{"/DSourceDir=" + dist, "/DAppVersion=" + version, "/DNumericVersion=" + numeric + ".0", "/O" + dist, "/F" + base + "-setup"}
	files := portableFiles(root, dist)
	if bundleADB {
		args = append(args, "/DBundleADB=1")
		files = append(files, archiveFile{filepath.Join(dist, "tool-dependencies.json"), "tool-dependencies.json"})
	}
	args = append(args, filepath.Join(root, "packaging", "windows", "installer.iss"))
	if err := run(compiler, args...); err != nil {
		return fmt.Errorf("Windows installer: %w", err)
	}
	return portableZIP(filepath.Join(dist, base+"-portable.zip"), files)
}

// CreateVerificationZIP packages the development build for USB testing.
// 仕様: docs/spec/windows-distribution.md#adb非同梱の検証版
func CreateVerificationZIP(root, dist string) (string, error) {
	output := filepath.Join(dist, "OmniShot-windows-x64-no-adb-portable.zip")
	return output, portableZIP(output, portableFiles(root, dist))
}

func portableFiles(root, dist string) []archiveFile {
	return []archiveFile{
		{filepath.Join(dist, "OmniShot.exe"), "OmniShot.exe"},
		{filepath.Join(dist, "go-ios-LICENSE.txt"), "go-ios-LICENSE.txt"},
		{filepath.Join(root, "packaging", "windows", "README.txt"), "README.txt"},
	}
}

func findInnoSetup() (string, error) {
	if path, err := exec.LookPath("ISCC.exe"); err == nil {
		return path, nil
	}
	for _, variable := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := os.Getenv(variable); dir != "" {
			path := filepath.Join(dir, "Inno Setup 6", "ISCC.exe")
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("install Inno Setup 6.3 or later and put ISCC.exe on PATH")
}

type archiveFile struct{ path, name string }

func portableZIP(output string, files []archiveFile) (result error) {
	file, err := os.Create(output)
	if err != nil {
		return err
	}
	defer func() {
		if err := file.Close(); result == nil {
			result = err
		}
		if result != nil {
			os.Remove(output)
		}
	}()
	archive := zip.NewWriter(file)
	for _, entry := range files {
		if err := appendFile(archive, entry); err != nil {
			archive.Close()
			return err
		}
	}
	return archive.Close()
}

func appendFile(archive *zip.Writer, entry archiveFile) error {
	file, err := os.Open(entry.path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer, err := archive.Create(entry.name)
	if err != nil {
		return err
	}
	_, err = io.Copy(writer, file)
	return err
}

func run(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
