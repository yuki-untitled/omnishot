//go:build (!bundledadb || noadb) && (darwin || windows)

// 仕様: docs/spec/android-direct-connection.md#配布物
package omnishot

import "embed"

const AndroidDirect = true
const toolDir = ""

var toolFiles embed.FS
