// 仕様: docs/spec/web-ui-migration.md#実現内容what
package frontend

import "embed"

// Files contains the locally compiled UI; no network assets are required.
//go:embed all:dist
var Files embed.FS
