// 仕様: docs/spec/bugs/LOCAL-048_Windowsでadbサーバーの起動時に固まり端末が一覧に出ない.md
package device

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestADBServerOutput(t *testing.T) {
	for _, mode := range []string{"success", "failure"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestADBServerHelper$")
			cmd.Env = append(os.Environ(), "OMNISHOT_ADB_HELPER="+mode)
			message, err := runADBServer(cmd)
			if !strings.Contains(message, "daemon started successfully") {
				t.Fatalf("startup diagnostic lost: %q", message)
			}
			if (err != nil) != (mode == "failure") {
				t.Fatalf("startup error: %v", err)
			}
			if _, ok := cmd.Stderr.(*os.File); !ok || cmd.Stdout != nil {
				t.Fatal("server startup must not capture inherited output pipes")
			}
		})
	}
}

func TestADBServerHelper(t *testing.T) {
	mode := os.Getenv("OMNISHOT_ADB_HELPER")
	if mode == "" {
		return
	}
	_, _ = os.Stderr.WriteString("daemon started successfully\n")
	if mode == "failure" {
		os.Exit(1)
	}
	os.Exit(0)
}
