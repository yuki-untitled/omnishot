//go:build bundledadb && !noadb

// 仕様: docs/spec/bundled-tools.md（検証した固定版を同梱）
package omnishot

import "embed"

//go:embed bin/win/adb.exe bin/win/AdbWinApi.dll bin/win/AdbWinUsbApi.dll bin/win/adb-NOTICE.txt
var toolFiles embed.FS

const toolDir = "bin/win"
const AndroidDirect = false
