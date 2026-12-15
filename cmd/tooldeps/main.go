// 仕様: docs/spec/bundled-tools.md
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/yuki-untitled/omnishot/internal/tooldeps"
)

func main() {
	if len(os.Args) < 2 {
		fail(fmt.Errorf("usage: tooldeps update | sync [-platform mac|win|all] [-offline]"))
	}
	switch os.Args[1] {
	case "update":
		if len(os.Args) != 2 {
			fail(fmt.Errorf("update takes no flags"))
		}
		if err := tooldeps.Update(); err != nil {
			fail(err)
		}
		fmt.Println("Updated tool-dependencies.json (candidates; device verification required)")
	case "sync":
		fs := flag.NewFlagSet("sync", flag.ExitOnError)
		host := "mac"
		if runtime.GOOS == "windows" {
			host = "win"
		}
		platform := fs.String("platform", host, "mac, win or all")
		offline := fs.Bool("offline", false, "use verified cache only")
		fs.Parse(os.Args[2:])
		if fs.NArg() != 0 {
			fail(fmt.Errorf("unexpected arguments"))
		}
		if err := tooldeps.Sync(*platform, *offline); err != nil {
			fail(err)
		}
		fmt.Println("Prepared locked tools:", *platform)
	default:
		fail(fmt.Errorf("unknown command: %s", os.Args[1]))
	}
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
