// 仕様: docs/spec/bugs/LOCAL-048_WindowsでAndroidの撮影中にコンソールの窓が点滅する.md
package device

import (
	"os/exec"
	"syscall"
)

func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
