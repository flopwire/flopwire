package upgrade

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// RestartLaunchd reloads the launchd device agent (com.flopwire.agent)
// when it is loaded and runs binary; it reports what it did, or what to
// fix when the agent runs another binary. No loaded agent is not an
// error.
//
// Reloading via bootout + bootstrap clears launchd's managed LWCR
// (which pins the old ad-hoc-signed binary's cdhash); `launchctl
// kickstart -k` alone leaves the job failing with OS_REASON_CODESIGNING.
func RestartLaunchd(ctx context.Context, binary string) (string, error) {
	return restartLaunchd(ctx, binary, launchdEnv{
		uid: os.Getuid(),
		run: func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
		},
		fileExists: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && !info.IsDir()
		},
		sleep:            sleepContext,
		now:              time.Now,
		unloadTimeout:    launchdUnloadTimeout,
		bootstrapTimeout: launchdBootstrapTimeout,
		pollInterval:     launchdPollInterval,
	})
}
