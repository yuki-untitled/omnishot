// 仕様: docs/spec/bundled-tools.md（検証した固定版を同梱）
package omnishot

import "embed"

//go:embed bin/mac/adb bin/mac/go-ios bin/mac/adb-NOTICE.txt
var toolFiles embed.FS

const toolDir = "bin/mac"
