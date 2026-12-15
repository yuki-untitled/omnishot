//go:build !windows

// 仕様: docs/spec/go-native-migration.md（Mac対応）
package device

import "os/exec"

func hideConsole(cmd *exec.Cmd) {}
