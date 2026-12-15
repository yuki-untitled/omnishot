// 仕様: docs/spec/go-native-migration.md（同梱ツールと専用の一時領域）
package omnishot

import (
	"os"
	"path/filepath"
)

// ExtractTools extracts only the tools embedded for the host OS into an owned directory.
func ExtractTools(dir string) error {
	entries, err := toolFiles.ReadDir(toolDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := toolFiles.ReadFile(toolDir + "/" + entry.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), data, 0700); err != nil {
			return err
		}
	}
	return nil
}
