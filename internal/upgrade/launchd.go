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
	launchdRunningTimeout   = 3 * time.Second
	launchdPollInterval     = 100 * time.Millisecond
)

type launchdService struct {
	program        string
	plistPath      string
	state          string
	lastExitReason string
	lastExitCode   string
	runAtLoad      bool
}

// parseLaunchdPrint extracts top-level program, plist path, state, last exit
// details, and RunAtLoad property from `launchctl print` output while ignoring
// nested blocks such as LWCR, arguments, or resource coalitions.
func parseLaunchdPrint(out string) launchdService {
	var info launchdService
	depth := 0
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "}" && depth > 0 {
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
			if info.state == "" {
				if s, ok := strings.CutPrefix(trimmed, "state = "); ok {
					info.state = strings.TrimSpace(s)
				}
			}
			if info.lastExitReason == "" {
				if r, ok := strings.CutPrefix(trimmed, "last exit reason = "); ok {
					info.lastExitReason = strings.TrimSpace(r)
				}
			}
			if info.lastExitCode == "" {
				if c, ok := strings.CutPrefix(trimmed, "last exit code = "); ok {
					info.lastExitCode = strings.TrimSpace(c)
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
		if strings.HasSuffix(trimmed, "= {") || strings.HasSuffix(trimmed, "=> {") {
			depth++
		}
	}
	return info
}

type launchdEnv struct {
	uid              int
	run              func(ctx context.Context, args ...string) ([]byte, error)
	validatePlist    func(ctx context.Context, path string) ([]byte, error)
	fileExists       func(path string) bool
	sleep            func(ctx context.Context, d time.Duration) error
	now              func() time.Time
	unloadTimeout    time.Duration
	bootstrapTimeout time.Duration
	runningTimeout   time.Duration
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
		plist := "<plist>"
		if info.plistPath != "" {
			plist = shellQuote(info.plistPath)
		}
		return fmt.Sprintf("the device agent (launchd %s) runs %s, not %s; point its plist at the new binary and run launchctl bootout %s && launchctl bootstrap %s %s", launchdLabel, info.program, binary, svc, domain, plist), nil
	}

	if info.plistPath == "" || !env.fileExists(info.plistPath) {
		out, err := env.run(ctx, "kickstart", "-k", svc)
		if err != nil {
			return "", fmt.Errorf("%w (plist path unavailable for full bootout/bootstrap reload)", launchctlErr("launchctl kickstart -k "+svc, out, err))
		}
		if err := verifyLaunchdRunning(ctx, svc, env); err != nil {
			return "", fmt.Errorf("%w (plist path unavailable for full bootout/bootstrap reload)", err)
		}
		return fmt.Sprintf("restarted the device agent (launchd %s) via kickstart -k (plist path unavailable for full bootout/bootstrap reload)", launchdLabel), nil
	}

	plistQuoted := shellQuote(info.plistPath)
	if env.validatePlist != nil {
		if out, err := env.validatePlist(ctx, info.plistPath); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("invalid launchd plist %s (running agent left untouched): %w", plistQuoted, launchctlErr("plutil -lint "+plistQuoted, out, err))
		}
	}

	// Once bootout begins, finish reloading even if the caller's context is
	// cancelled (e.g. SIGINT/SIGTERM) so the agent is not left unloaded.
	reloadCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		env.unloadTimeout+env.bootstrapTimeout+env.runningTimeout+5*time.Second,
	)
	defer cancel()

	unloaded := false
	bootoutOut, bootoutErr := env.run(reloadCtx, "bootout", svc)
	if bootoutErr != nil {
		if reloadCtx.Err() != nil {
			return "", fmt.Errorf("launchctl bootout %s: %w; wait until `launchctl print %s` reports unloaded, then run: launchctl bootstrap %s %s", svc, reloadCtx.Err(), svc, domain, plistQuoted)
		}
		if !isLaunchdInProgress(bootoutOut) {
			if _, printErr := env.run(reloadCtx, "print", svc); printErr == nil {
				return "", launchctlErr("launchctl bootout "+svc, bootoutOut, bootoutErr)
			}
			unloaded = true
		}
	}

	if !unloaded {
		unloadDeadline := env.now().Add(env.unloadTimeout)
		for {
			if _, err := env.run(reloadCtx, "print", svc); err != nil {
				break
			}
			if !env.now().Before(unloadDeadline) {
				return "", fmt.Errorf("launchctl bootout %s: service still loaded after %s; wait until `launchctl print %s` reports unloaded, then run: launchctl bootstrap %s %s", svc, env.unloadTimeout, svc, domain, plistQuoted)
			}
			if err := env.sleep(reloadCtx, env.pollInterval); err != nil {
				return "", fmt.Errorf("launchctl bootout %s: %w; wait until `launchctl print %s` reports unloaded, then run: launchctl bootstrap %s %s", svc, err, svc, domain, plistQuoted)
			}
		}
	}

	bootstrapDeadline := env.now().Add(env.bootstrapTimeout)
	for {
		out, err := env.run(reloadCtx, "bootstrap", domain, info.plistPath)
		if err == nil {
			break
		}
		// launchd returns exit 5 (EIO) for already-loaded services (e.g.
		// concurrent upgrades) as well as missing plists; inspect state first.
		if _, printErr := env.run(reloadCtx, "print", svc); printErr == nil {
			break
		}
		if !env.fileExists(info.plistPath) {
			return "", fmt.Errorf("%w; plist disappeared; recover with: launchctl bootstrap %s %s", launchctlErr("launchctl bootstrap "+domain+" "+plistQuoted, out, err), domain, plistQuoted)
		}
		if !isTransientBootstrapErr(out, err) || !env.now().Before(bootstrapDeadline) {
			return "", fmt.Errorf("%w; recover with: launchctl bootstrap %s %s", launchctlErr("launchctl bootstrap "+domain+" "+plistQuoted, out, err), domain, plistQuoted)
		}
		if err := env.sleep(reloadCtx, env.pollInterval); err != nil {
			return "", fmt.Errorf("%w; recover with: launchctl bootstrap %s %s", launchctlErr("launchctl bootstrap "+domain+" "+plistQuoted, out, err), domain, plistQuoted)
		}
	}

	if !info.runAtLoad {
		out, err := env.run(reloadCtx, "kickstart", svc)
		if err != nil {
			return "", launchctlErr("launchctl kickstart "+svc, out, err)
		}
	}

	if err := verifyLaunchdRunning(reloadCtx, svc, env); err != nil {
		return "", fmt.Errorf("%w; check ~/Library/Logs/flopwire-agent.log, then reload with: launchctl bootout %s && launchctl bootstrap %s %s", err, svc, domain, plistQuoted)
	}

	return fmt.Sprintf("restarted the device agent (launchd %s)", launchdLabel), nil
}

func verifyLaunchdRunning(ctx context.Context, svc string, env launchdEnv) error {
	deadline := env.now().Add(env.runningTimeout)
	var last launchdService
	var lastErr error
	for {
		out, err := env.run(ctx, "print", svc)
		if err == nil {
			last = parseLaunchdPrint(string(out))
			lastErr = nil
			if strings.EqualFold(last.state, "running") {
				return nil
			}
		} else {
			lastErr = err
		}
		if !env.now().Before(deadline) {
			break
		}
		if err := env.sleep(ctx, env.pollInterval); err != nil {
			return fmt.Errorf("device agent (%s) did not reach running state: %w", svc, err)
		}
	}
	if lastErr != nil {
		return fmt.Errorf("device agent (%s) did not reach running state after %s: %w", svc, env.runningTimeout, lastErr)
	}
	state := last.state
	if state == "" {
		state = "unknown"
	}
	details := fmt.Sprintf("state = %s", state)
	if last.lastExitReason != "" {
		details += fmt.Sprintf(", last exit reason = %s", last.lastExitReason)
	}
	if last.lastExitCode != "" {
		details += fmt.Sprintf(", last exit code = %s", last.lastExitCode)
	}
	return fmt.Errorf("device agent (%s) did not reach running state after %s (%s)", svc, env.runningTimeout, details)
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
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
