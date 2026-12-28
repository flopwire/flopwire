//go:build unix

package upgrade

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRestartLaunchdProcessGroupSignalHelper(t *testing.T) {
	if os.Getenv("FLOPWIRE_TEST_PGROUP_HELPER") != "1" {
		return
	}
	marker := os.Getenv("FLOPWIRE_TEST_MARKER")
	stub := os.Getenv("FLOPWIRE_TEST_STUB")
	plist := os.Getenv("FLOPWIRE_TEST_PLIST")

	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGHUP, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := launchdEnv{
		uid: 501,
		run: func(ctx context.Context, args ...string) ([]byte, error) {
			return newIsolatedCmd(ctx, stub, args...).CombinedOutput()
		},
		fileExists: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && !info.IsDir()
		},
		sleep:            sleepContext,
		now:              time.Now,
		unloadTimeout:    3 * time.Second,
		bootstrapTimeout: 3 * time.Second,
		runningTimeout:   3 * time.Second,
		pollInterval:     20 * time.Millisecond,
	}
	if marker == "" || stub == "" || plist == "" {
		t.Fatal("missing helper env")
	}
	msg, err := restartLaunchd(ctx, "/fake/flopwire", env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restartLaunchd failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(msg)
}

func TestRestartLaunchdProcessGroupSignal(t *testing.T) {
	dir := t.TempDir()
	plist := filepath.Join(dir, "com.flopwire.agent.plist")
	if err := os.WriteFile(plist, []byte("plist"), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "bootstrap-started")
	state := filepath.Join(dir, "state")
	stub := filepath.Join(dir, "launchctl")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
state=%s
marker=%s
plist=%s
case "${1:-}" in
  print)
    if [ -f "$state.bootstrapped" ] || [ ! -f "$state.unloaded" ]; then
      printf 'gui/501/com.flopwire.agent = {\n\tpath = %%s\n\tprogram = /fake/flopwire\n\tstate = running\n\tproperties = runatload\n}\n' "$plist"
      exit 0
    fi
    echo "Could not find service" >&2
    exit 113
    ;;
  bootout)
    : >"$state.unloaded"
    exit 0
    ;;
  bootstrap)
    : >"$marker"
    sleep 0.25
    : >"$state.bootstrapped"
    exit 0
    ;;
  *)
    exit 1
    ;;
esac
`, shellQuote(state), shellQuote(marker), shellQuote(plist))
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestRestartLaunchdProcessGroupSignalHelper$")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(),
		"FLOPWIRE_TEST_PGROUP_HELPER=1",
		"FLOPWIRE_TEST_MARKER="+marker,
		"FLOPWIRE_TEST_STUB="+stub,
		"FLOPWIRE_TEST_PLIST="+plist,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Wait()
			t.Fatalf("timed out waiting for stub bootstrap marker; output:\n%s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Send SIGINT and SIGHUP to the helper's entire process group while child
	// `launchctl bootstrap` is sleeping.
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatalf("killpg SIGINT: %v", err)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP); err != nil {
		t.Fatalf("killpg SIGHUP: %v", err)
	}

	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper failed after process-group signals: %v\noutput:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "restarted the device agent (launchd com.flopwire.agent)") {
		t.Fatalf("unexpected helper output:\n%s", out.String())
	}
	if _, err := os.Stat(state + ".bootstrapped"); err != nil {
		t.Fatalf("expected bootstrap to finish: %v", err)
	}
}
