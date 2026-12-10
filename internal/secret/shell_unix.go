//go:build !windows

package secret

import (
	"context"
	"os/exec"
	"syscall"
)

// runShell runs line in sh and returns what it printed. The command runs in
// a process group of its own, killed whole when ctx ends: a child left
// running would keep its output open.
func runShell(ctx context.Context, line string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", line)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = commandWaitDelay
	return cmd.Output()
}
