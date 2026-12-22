package device

import "golang.org/x/sys/windows"

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
const adbServerConnectionRefused = windows.WSAECONNREFUSED
