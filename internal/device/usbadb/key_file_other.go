//go:build !windows

// 仕様: docs/spec/android-direct-connection.md#認証に使う鍵
package usbadb

import "os"

func createPrivateKeyTemp(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".adbkey-*")
}
