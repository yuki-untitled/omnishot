// 仕様: docs/spec/web-ui-migration.md、docs/spec/native-window.md
package main

import (
	"fmt"
	"github.com/yuki-untitled/omnishot/internal/desktop"
	"os"
)

var version = "dev"

func main() {
	if err := desktop.Run(version); err != nil {
		fmt.Fprintln(os.Stderr, "OmniShotの起動に失敗しました:", err)
		os.Exit(1)
	}
}
