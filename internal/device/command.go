// 仕様: docs/spec/native-window.md、docs/spec/bugs/LOCAL-048_WindowsでAndroidの撮影中にコンソールの窓が点滅する.md
package device

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

type Manager struct {
	Bin, Config   string
	Log           func(string)
	androidDirect *androidDirect
}

type Device struct{ ID, Name, OS, Version, State string }

func (d Device) Label() string {
	id := d.ID
	if len(id) > 6 {
		id = id[len(id)-6:]
	}
	name := d.Name
	if name == "" {
		name = "端末名未取得"
	}
	return d.OS + " · " + name + " (" + id + ")"
}
func (m *Manager) command(ctx context.Context, tool string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(m.Bin, tool), args...)
	cmd.Dir = m.Config
	hideConsole(cmd)
	return cmd
}
func (m *Manager) run(ctx context.Context, timeout time.Duration, tool string, args ...string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := m.command(ctx, tool, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	return out, stderr.String(), err
}

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func (m *Manager) ADB(ctx context.Context, timeout time.Duration, args ...string) ([]byte, string, error) {
	if m.androidDirect != nil {
		return m.requestAndroidDirect(ctx, timeout, args...)
	}
	return m.run(ctx, timeout, "adb", args...)
}

// 仕様: docs/spec/bugs/LOCAL-048_Windowsでadbサーバーの起動時に固まり端末が一覧に出ない.md
func (m *Manager) startADBServer(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return runADBServer(m.command(ctx, "adb", "start-server"))
}

// Use file handles so a persistent adb child cannot keep output pipes open.
// 仕様: docs/spec/bugs/LOCAL-048_Windowsでadbサーバーの起動時に固まり端末が一覧に出ない.md
func runADBServer(cmd *exec.Cmd) (string, error) {
	stderr, err := os.CreateTemp("", "omnishot-adb-*.log")
	if err != nil {
		return "", err
	}
	defer os.Remove(stderr.Name())
	defer stderr.Close()
	cmd.Stderr = stderr
	err = cmd.Run()
	data, readErr := os.ReadFile(stderr.Name())
	if err != nil {
		return string(data), err
	}
	return string(data), readErr
}
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
