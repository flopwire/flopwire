//go:build unix

package upgrade

import (
	"context"
	"os/exec"
	"syscall"
)

// newIsolatedCmd puts child processes in their own process group so terminal
// SIGINT/SIGHUP sent to the parent's process group does not kill `launchctl`
// between bootout and bootstrap.
func newIsolatedCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}
