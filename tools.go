// 仕様: docs/spec/bundled-tools.md、docs/spec/bugs/LOCAL-053_Windowsで毎回adbのネットワークアクセス許可が表示される.md
package omnishot

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// PrepareTools keeps Windows tool paths stable across application sessions.
// 仕様: docs/spec/bugs/LOCAL-053_Windowsで毎回adbのネットワークアクセス許可が表示される.md
func PrepareTools(temp string) (string, error) {
	dir, err := toolsDirectory(temp, runtime.GOOS, os.UserCacheDir)
	if err == nil {
		err = ExtractTools(dir)
	}
	if err != nil {
		return "", fmt.Errorf("接続ツールを準備できません（%s）: %w", dir, err)
	}
	return dir, nil
}

func toolsDirectory(temp, platform string, cacheDir func() (string, error)) (string, error) {
	if platform != "windows" {
		return temp, nil
	}
	root, err := cacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "OmniShot", "tools"), nil
}

// ExtractTools extracts only the tools embedded for the host OS into an owned directory.
func ExtractTools(dir string) error {
	if AndroidDirect {
		return fmt.Errorf("このビルドにはadbを同梱していません")
	}
	return extractTools(dir, toolFiles, toolDir)
}

func extractTools(dir string, source fs.FS, sourceDir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := fs.ReadDir(source, sourceDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := fs.ReadFile(source, sourceDir+"/"+entry.Name())
		if err != nil {
			return err
		}
		path := filepath.Join(dir, entry.Name())
		current, err := os.ReadFile(path)
		if err == nil && bytes.Equal(current, data) {
			continue
		}
		if err := replaceTool(path, data); err != nil {
			return err
		}
	}
	return nil
}

// Write beside the destination so an interrupted write cannot leave a partial executable.
// 仕様: docs/spec/bugs/LOCAL-053_Windowsで毎回adbのネットワークアクセス許可が表示される.md#修正内容what
func replaceTool(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tool-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(0700); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
