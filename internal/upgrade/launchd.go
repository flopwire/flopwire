package upgrade

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	launchdLabel            = "com.flopwire.agent"
	launchdUnloadTimeout    = 15 * time.Second
	launchdBootstrapTimeout = 5 * time.Second
	launchdPollInterval     = 100 * time.Millisecond
)

type launchdService struct {
	program   string
	plistPath string
	runAtLoad bool
}

// parseLaunchdPrint extracts top-level program, plist path, and RunAtLoad
// property from `launchctl print` output while ignoring nested blocks such as
// LWCR or resource coalitions.
func parseLaunchdPrint(out string) launchdService {
	var info launchdService
	depth := 0
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "}") && depth > 0 {
			depth--
		}
		if depth <= 1 {
			if info.program == "" {
				if p, ok := strings.CutPrefix(trimmed, "program = "); ok {
					info.program = strings.TrimSpace(p)
				}
			}
			if info.plistPath == "" {
				if p, ok := strings.CutPrefix(trimmed, "path = "); ok {
					info.plistPath = strings.TrimSpace(p)
				}
			}
			if props, ok := strings.CutPrefix(trimmed, "properties = "); ok {
				for _, tok := range strings.Split(props, "|") {
					if strings.EqualFold(strings.TrimSpace(tok), "runatload") {
						info.runAtLoad = true
						break
					}
				}
			}
		}
		if strings.HasSuffix(trimmed, "{") {
			depth++
		}
	}
	return info
}

type launchdEnv struct {
	uid              int
	run              func(ctx context.Context, args ...string) ([]byte, error)
	fileExists       func(path string) bool
	sleep            func(ctx context.Context, d time.Duration) error
	now              func() time.Time
	unloadTimeout    time.Duration
	bootstrapTimeout time.Duration
	pollInterval     time.Duration
}

func restartLaunchd(ctx context.Context, binary string, env launchdEnv) (string, error) {
	domain := fmt.Sprintf("gui/%d", env.uid)
	svc := domain + "/" + launchdLabel

	out, err := env.run(ctx, "print", svc)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", nil // not loaded
	}

	info := parseLaunchdPrint(string(out))
	if info.program != "" && info.program != binary {
		plist := info.plistPath
		if plist == "" {
			plist = "<plist>"
		}
		return fmt.Sprintf("the device agent (launchd %s) runs %s, not %s; point its plist at the new binary and run launchctl bootout %s && launchctl bootstrap %s %s", launchdLabel, info.program, binary, svc, domain, plist), nil
	}

	if info.plistPath == "" || !env.fileExists(info.plistPath) {
		out, err := env.run(ctx, "kickstart", "-k", svc)
		if err != nil {
			return "", launchctlErr("launchctl kickstart -k "+svc, out, err)
		}
		return fmt.Sprintf("restarted the device agent (launchd %s)", launchdLabel), nil
	}

	unloaded := false
	bootoutOut, bootoutErr := env.run(ctx, "bootout", svc)
	if bootoutErr != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !isLaunchdInProgress(bootoutOut) {
			if _, printErr := env.run(ctx, "print", svc); printErr == nil {
				return "", launchctlErr("launchctl bootout "+svc, bootoutOut, bootoutErr)
			} else if ctx.Err() != nil {
				return "", ctx.Err()
			}
			unloaded = true
		}
	}

	if !unloaded {
		unloadDeadline := env.now().Add(env.unloadTimeout)
		for {
			if _, err := env.run(ctx, "print", svc); err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				break
			}
			if !env.now().Before(unloadDeadline) {
				return "", fmt.Errorf("launchctl bootout %s: service still loaded after %s; recover with: launchctl bootstrap %s %s", svc, env.unloadTimeout, domain, info.plistPath)
			}
			if err := env.sleep(ctx, env.pollInterval); err != nil {
				return "", err
			}
		}
	}

	bootstrapDeadline := env.now().Add(env.bootstrapTimeout)
	for {
		out, err := env.run(ctx, "bootstrap", domain, info.plistPath)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !isTransientBootstrapErr(out, err) || !env.now().Before(bootstrapDeadline) {
			return "", fmt.Errorf("%w; recover with: launchctl bootstrap %s %s", launchctlErr("launchctl bootstrap "+domain+" "+info.plistPath, out, err), domain, info.plistPath)
		}
		if err := env.sleep(ctx, env.pollInterval); err != nil {
			return "", err
		}
	}

	if !info.runAtLoad {
		out, err := env.run(ctx, "kickstart", svc)
		if err != nil {
			return "", launchctlErr("launchctl kickstart "+svc, out, err)
		}
	}

	return fmt.Sprintf("restarted the device agent (launchd %s)", launchdLabel), nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func launchctlErr(cmd string, out []byte, err error) error {
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return fmt.Errorf("%s: %w", cmd, err)
	}
	return fmt.Errorf("%s: %w (%s)", cmd, err, msg)
}

func isLaunchdInProgress(out []byte) bool {
	return strings.Contains(strings.ToLower(string(out)), "in progress")
}

func isTransientBootstrapErr(out []byte, err error) bool {
	lower := strings.ToLower(string(out))
	if strings.Contains(lower, "input/output error") || strings.Contains(lower, "in progress") {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		switch exitErr.ExitCode() {
		case 5, 36, 37: // EIO, EINPROGRESS, EALREADY
			return true
		}
	}
	return false
}
