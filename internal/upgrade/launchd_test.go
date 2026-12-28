package upgrade

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeLaunchdClock struct {
	t time.Time
}

func newFakeLaunchdClock() *fakeLaunchdClock {
	return &fakeLaunchdClock{t: time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)}
}

func (c *fakeLaunchdClock) now() time.Time { return c.t }
func (c *fakeLaunchdClock) sleep(_ context.Context, d time.Duration) error {
	c.t = c.t.Add(d)
	return nil
}

func makeExitErr(t *testing.T, code int) error {
	t.Helper()
	// Run a real subcommand that exits with the requested code so errors.As(*exec.ExitError) works.
	cmd := exec.Command("sh", "-c", "exit "+string(rune('0'+code)))
	err := cmd.Run()
	if err == nil {
		t.Fatalf("expected non-zero exit code %d", code)
	}
	return err
}

func fakeEnv(clock *fakeLaunchdClock, exists bool, run func(ctx context.Context, args ...string) ([]byte, error)) launchdEnv {
	return launchdEnv{
		uid:              501,
		run:              run,
		fileExists:       func(string) bool { return exists },
		sleep:            clock.sleep,
		now:              clock.now,
		unloadTimeout:    500 * time.Millisecond,
		bootstrapTimeout: 300 * time.Millisecond,
		pollInterval:     100 * time.Millisecond,
	}
}

const fullLaunchdPrintFixture = `gui/501/com.flopwire.agent = {
	active count = 1
	path = /Users/gary/Library/LaunchAgents/com.flopwire.agent.plist
	type = LaunchAgent
	state = running

	program = /Users/gary/.local/bin/flopwire
	stdout path = /Users/gary/Library/Logs/flopwire-agent.log
	stderr path = /Users/gary/Library/Logs/flopwire-agent.log

	LWCR = {
		"reqs" => {
			path = /decoy/should-not-match
			program = /decoy/binary
		}
		"vers" => 1
	}

	properties = runatload | inferred program | needs LWCR update | managed LWCR | has LWCR
}`

func TestParseLaunchdPrint(t *testing.T) {
	got := parseLaunchdPrint(fullLaunchdPrintFixture)
	want := launchdService{
		program:   "/Users/gary/.local/bin/flopwire",
		plistPath: "/Users/gary/Library/LaunchAgents/com.flopwire.agent.plist",
		runAtLoad: true,
	}
	if got != want {
		t.Fatalf("full fixture: got %+v, want %+v", got, want)
	}

	noRunAtLoad := strings.ReplaceAll(fullLaunchdPrintFixture, "runatload | ", "")
	if info := parseLaunchdPrint(noRunAtLoad); info.runAtLoad {
		t.Fatalf("expected runAtLoad=false, got %+v", info)
	}

	nestedBefore := `gui/501/com.flopwire.agent = {
	LWCR = {
		path = /decoy/path
		program = /decoy/program
		properties = runatload
	}
	path = /real/agent.plist
	program = /real/flopwire
	properties = inferred program
}`
	got = parseLaunchdPrint(nestedBefore)
	want = launchdService{
		program:   "/real/flopwire",
		plistPath: "/real/agent.plist",
		runAtLoad: false,
	}
	if got != want {
		t.Fatalf("nested before: got %+v, want %+v", got, want)
	}

	minimal := "\tprogram = /opt/bin/flopwire\n\tpath = /tmp/agent.plist\n\tproperties = RunAtLoad\n"
	got = parseLaunchdPrint(minimal)
	want = launchdService{
		program:   "/opt/bin/flopwire",
		plistPath: "/tmp/agent.plist",
		runAtLoad: true,
	}
	if got != want {
		t.Fatalf("minimal snippet: got %+v, want %+v", got, want)
	}
}

func TestRestartLaunchdNotLoaded(t *testing.T) {
	clock := newFakeLaunchdClock()
	var calls [][]string
	env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte("Could not find service"), errors.New("exit status 113")
	})

	msg, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
	if err != nil || msg != "" {
		t.Fatalf("not loaded: msg=%q err=%v", msg, err)
	}
	if len(calls) != 1 || calls[0][0] != "print" {
		t.Fatalf("unexpected calls: %v", calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	envCanceled := fakeEnv(clock, true, func(_ context.Context, _ ...string) ([]byte, error) {
		return nil, ctx.Err()
	})
	if _, err := restartLaunchd(ctx, "/Users/gary/.local/bin/flopwire", envCanceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: err=%v, want context.Canceled", err)
	}
}

func TestRestartLaunchdProgramMismatch(t *testing.T) {
	clock := newFakeLaunchdClock()
	var calls [][]string
	env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte(fullLaunchdPrintFixture), nil
	})

	msg, err := restartLaunchd(context.Background(), "/opt/other/flopwire", env)
	if err != nil {
		t.Fatalf("mismatch err=%v", err)
	}
	for _, want := range []string{"/Users/gary/.local/bin/flopwire", "/opt/other/flopwire", "launchctl bootout gui/501/com.flopwire.agent", "launchctl bootstrap gui/501 /Users/gary/Library/LaunchAgents/com.flopwire.agent.plist"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("mismatch msg %q missing %q", msg, want)
		}
	}
	if len(calls) != 1 || calls[0][0] != "print" {
		t.Fatalf("mutating commands run on mismatch: %v", calls)
	}
}

func TestRestartLaunchdBootoutBootstrap(t *testing.T) {
	clock := newFakeLaunchdClock()
	var calls [][]string
	printCount := 0
	bootstrapCount := 0
	env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[0] {
		case "print":
			printCount++
			if printCount <= 3 { // initial print + 2 polls still loaded
				return []byte(fullLaunchdPrintFixture), nil
			}
			return []byte("Could not find service"), errors.New("exit status 113")
		case "bootout":
			return nil, nil
		case "bootstrap":
			bootstrapCount++
			if bootstrapCount == 1 {
				return []byte("Bootstrap failed: 5: Input/output error"), errors.New("exit status 5")
			}
			return nil, nil
		default:
			t.Fatalf("unexpected launchctl call: %v", args)
			return nil, nil
		}
	})

	msg, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
	if err != nil {
		t.Fatalf("reload err=%v", err)
	}
	if msg != "restarted the device agent (launchd com.flopwire.agent)" {
		t.Fatalf("msg=%q", msg)
	}
	wantCalls := [][]string{
		{"print", "gui/501/com.flopwire.agent"},
		{"bootout", "gui/501/com.flopwire.agent"},
		{"print", "gui/501/com.flopwire.agent"},
		{"print", "gui/501/com.flopwire.agent"},
		{"print", "gui/501/com.flopwire.agent"},
		{"bootstrap", "gui/501", "/Users/gary/Library/LaunchAgents/com.flopwire.agent.plist"},
		{"bootstrap", "gui/501", "/Users/gary/Library/LaunchAgents/com.flopwire.agent.plist"},
	}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls:\ngot:  %v\nwant: %v", calls, wantCalls)
	}
}

func TestRestartLaunchdWithoutRunAtLoad(t *testing.T) {
	clock := newFakeLaunchdClock()
	fixture := strings.ReplaceAll(fullLaunchdPrintFixture, "runatload | ", "")
	var calls [][]string
	printCount := 0
	env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[0] {
		case "print":
			printCount++
			if printCount == 1 {
				return []byte(fixture), nil
			}
			return nil, errors.New("exit status 113")
		case "bootout", "bootstrap", "kickstart":
			return nil, nil
		default:
			t.Fatalf("unexpected call: %v", args)
			return nil, nil
		}
	})

	if _, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env); err != nil {
		t.Fatalf("err=%v", err)
	}
	wantLast := []string{"kickstart", "gui/501/com.flopwire.agent"}
	if len(calls) == 0 || !reflect.DeepEqual(calls[len(calls)-1], wantLast) {
		t.Fatalf("expected final call %v, got %v", wantLast, calls)
	}
}

func TestRestartLaunchdBootoutEdgeCases(t *testing.T) {
	t.Run("already unloaded", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		var calls [][]string
		printCount := 0
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			calls = append(calls, args)
			switch args[0] {
			case "print":
				printCount++
				if printCount == 1 {
					return []byte(fullLaunchdPrintFixture), nil
				}
				return []byte("Could not find service"), errors.New("exit status 113")
			case "bootout":
				return []byte("Boot-out failed: 3: No such process"), errors.New("exit status 3")
			case "bootstrap":
				return nil, nil
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		if _, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env); err != nil {
			t.Fatalf("already unloaded err=%v", err)
		}
		if last := calls[len(calls)-1]; last[0] != "bootstrap" {
			t.Fatalf("expected bootstrap, calls=%v", calls)
		}
	})

	t.Run("operation in progress", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		printCount := 0
		bootstrapped := false
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "print":
				printCount++
				if printCount <= 2 {
					return []byte(fullLaunchdPrintFixture), nil
				}
				return nil, errors.New("exit status 113")
			case "bootout":
				return []byte("Boot-out failed: 36: Operation now in progress"), errors.New("exit status 36")
			case "bootstrap":
				bootstrapped = true
				return nil, nil
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		if _, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env); err != nil {
			t.Fatalf("in progress err=%v", err)
		}
		if !bootstrapped {
			t.Fatal("expected bootstrap after in-progress bootout drained")
		}
	})

	t.Run("hard bootout error while loaded", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "print":
				return []byte(fullLaunchdPrintFixture), nil
			case "bootout":
				return []byte("Boot-out failed: 1: Operation not permitted"), errors.New("exit status 1")
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		_, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
		if err == nil || !strings.Contains(err.Error(), "Operation not permitted") {
			t.Fatalf("expected hard bootout error, got %v", err)
		}
	})
}

func TestRestartLaunchdFallbackKickstartWhenNoPlist(t *testing.T) {
	cases := []struct {
		name   string
		output string
		exists bool
	}{
		{
			name:   "empty path",
			output: "gui/501/com.flopwire.agent = {\n\tprogram = /Users/gary/.local/bin/flopwire\n}\n",
			exists: true,
		},
		{
			name:   "missing plist file",
			output: fullLaunchdPrintFixture,
			exists: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clock := newFakeLaunchdClock()
			var calls [][]string
			env := fakeEnv(clock, tc.exists, func(_ context.Context, args ...string) ([]byte, error) {
				calls = append(calls, args)
				if args[0] == "print" {
					return []byte(tc.output), nil
				}
				if args[0] == "kickstart" {
					return nil, nil
				}
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			})
			msg, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
			if err != nil || msg != "restarted the device agent (launchd com.flopwire.agent)" {
				t.Fatalf("msg=%q err=%v", msg, err)
			}
			wantCalls := [][]string{
				{"print", "gui/501/com.flopwire.agent"},
				{"kickstart", "-k", "gui/501/com.flopwire.agent"},
			}
			if !reflect.DeepEqual(calls, wantCalls) {
				t.Fatalf("calls=%v, want %v", calls, wantCalls)
			}
		})
	}
}

func TestRestartLaunchdErrors(t *testing.T) {
	t.Run("unload timeout", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "print":
				return []byte(fullLaunchdPrintFixture), nil
			case "bootout":
				return nil, nil
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		_, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
		if err == nil || !strings.Contains(err.Error(), "still loaded") || !strings.Contains(err.Error(), "launchctl bootstrap gui/501 /Users/gary/Library/LaunchAgents/com.flopwire.agent.plist") {
			t.Fatalf("unload timeout err=%v", err)
		}
	})

	t.Run("non-transient bootstrap failure fails fast", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		printCount := 0
		bootstrapCalls := 0
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "print":
				printCount++
				if printCount == 1 {
					return []byte(fullLaunchdPrintFixture), nil
				}
				return nil, errors.New("exit status 113")
			case "bootout":
				return nil, nil
			case "bootstrap":
				bootstrapCalls++
				return []byte("Bootstrap failed: 13: Permission denied"), errors.New("exit status 13")
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		_, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
		if err == nil || !strings.Contains(err.Error(), "Permission denied") || !strings.Contains(err.Error(), "recover with: launchctl bootstrap gui/501 /Users/gary/Library/LaunchAgents/com.flopwire.agent.plist") {
			t.Fatalf("non-transient bootstrap err=%v", err)
		}
		if bootstrapCalls != 1 {
			t.Fatalf("expected 1 bootstrap attempt, got %d", bootstrapCalls)
		}
	})

	t.Run("transient bootstrap timeout", func(t *testing.T) {
		clock := newFakeLaunchdClock()
		printCount := 0
		bootstrapCalls := 0
		exitErr := makeExitErr(t, 5)
		env := fakeEnv(clock, true, func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "print":
				printCount++
				if printCount == 1 {
					return []byte(fullLaunchdPrintFixture), nil
				}
				return nil, errors.New("exit status 113")
			case "bootout":
				return nil, nil
			case "bootstrap":
				bootstrapCalls++
				return []byte("Bootstrap failed: 5"), exitErr
			default:
				t.Fatalf("unexpected call: %v", args)
				return nil, nil
			}
		})
		_, err := restartLaunchd(context.Background(), "/Users/gary/.local/bin/flopwire", env)
		if err == nil || !strings.Contains(err.Error(), "recover with: launchctl bootstrap gui/501 /Users/gary/Library/LaunchAgents/com.flopwire.agent.plist") {
			t.Fatalf("transient bootstrap timeout err=%v", err)
		}
		if bootstrapCalls < 2 {
			t.Fatalf("expected retries on exit code 5, got %d attempt(s)", bootstrapCalls)
		}
	})
}
