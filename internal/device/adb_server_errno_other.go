//go:build !windows

package device

import "syscall"

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
const adbServerConnectionRefused = syscall.ECONNREFUSED
