package agent

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/devicebus"
	"golang.org/x/term"
)

func TestAntigravityComposerRows(t *testing.T) {
	const border = "────────"
	for _, tc := range []struct {
		name, input, footer, draft string
		want                       bool
	}{
		{"empty", ">", "? for shortcuts", "", true},
		{"placeholder", "\x1b[94m>\x1b[39m \x1b[90mAuto mode\x1b[39m", "? for shortcuts", "", true},
		{"typed placeholder", "> Auto mode", "? for shortcuts", "", false},
		{"draft", "> unfinished", "? for shortcuts", "", false},
		{"busy", ">", "esc to cancel", "", false},
		{"dialog", "> Confirm", "enter Confirm", "", false},
		{"expected notice", "> " + agyWakePrompt, "    auto", agyWakePrompt, true},
		{"turn started", "> " + agyWakePrompt, "esc to cancel", agyWakePrompt, false},
		{"edited notice", "> " + agyWakePrompt + "!", "", agyWakePrompt, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := agyComposerRows(strings.Join([]string{border, tc.input, border, tc.footer, ""}, "\n"), 8, tc.draft)
			if got != tc.want {
				t.Fatalf("accepted=%v want %v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		rows   []string
		draft  string
		want   bool
		reason string
	}{
		{
			name: "one background task",
			rows: []string{
				border, ">", border,
				"\x1b[39m  \x1b[33m●\x1b[39m [16:19:49] \x1b[94mcron (every 15 minutes)\x1b[39m \x1b[33mrunning\x1b[39m",
				border, "? for shortcuts",
			},
			want: true,
		},
		{
			name: "five tasks with overflow",
			rows: []string{
				border, ">", border,
				"  ● [20:35:07] node a running",
				"  ● [20:35:06] node b running",
				"  ● [20:35:05] node c running",
				"  ● [20:35:04] node d running",
				"  ● [20:32:33] node e running",
				"\x1b[2m\x1b[39m  ↓ 8 more\x1b[0m",
				border, "? for shortcuts  auto · 13 task(s) · /tasks",
			},
			want: true,
		},
		{
			name: "subagents and cron",
			rows: []string{
				border, ">", border,
				"\x1b[39m  \x1b[38;5;220m●\x1b[39m Agent(neon-implementer: ONT-07d4)  \x1b[37mRunning command\x1b[90m · 4m3s\x1b[39m",
				"\x1b[39m  \x1b[33m●\x1b[39m [16:19:49] \x1b[94mcron (every 15 minutes)\x1b[39m \x1b[33mrunning\x1b[39m",
				border, "? for shortcuts  auto · 2 subagent(s)",
			},
			want: true,
		},
		{
			name: "tray with expected notice typed",
			rows: []string{
				border, "> " + agyWakePrompt, border,
				"  ● [16:19:49] cron (every 15 minutes) running",
				border, "    auto · 2 task(s)",
			},
			draft: agyWakePrompt,
			want:  true,
		},
		{
			name: "tray while generating",
			rows: []string{
				border, ">", border,
				"  ● [16:19:49] cron (every 15 minutes) running",
				border, "esc to cancel  auto · 3 task(s)",
			},
			want:   false,
			reason: "footer",
		},
		{
			name: "tray with unrecognized dialog row",
			rows: []string{
				border, ">", border,
				"  Press Enter to confirm",
				border, "? for shortcuts",
			},
			want:   false,
			reason: "tray",
		},
		{
			name: "overflow-only tray",
			rows: []string{
				border, ">", border,
				"  ↓ 1 more",
				border, "? for shortcuts",
			},
			want:   false,
			reason: "tray",
		},
		{
			name: "missing tray bottom border",
			rows: []string{
				border, ">", border,
				"  ● [16:19:49] cron (every 15 minutes) running",
				"  ● [16:20:00] cron (every 1 hour) running",
				"? for shortcuts",
			},
			want:   false,
			reason: "border",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := agyComposerRows(strings.Join(append(tc.rows, ""), "\n"), 8, tc.draft)
			if got != tc.want || (!tc.want && reason != tc.reason) {
				t.Fatalf("got (%v, %q), want (%v, %q)", got, reason, tc.want, tc.reason)
			}
		})
	}
	if uniqueAntigravityPID(map[string]int{"a": 42, "b": 42}, "a") != 0 {
		t.Fatal("ambiguous lock holder")
	}
}

// The isolated tmux test launches this executable as agy. It holds a real
// conversation lock and implements only the four composer rows we inspect.
func TestAntigravityComposerProcess(t *testing.T) {
	root := os.Getenv("FLOPWIRE_TEST_AGY_COMPOSER")
	if root == "" {
		return
	}
	lock, err := os.OpenFile(filepath.Join(root, "presence", agySession+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	fd := int(os.Stdin.Fd())
	mode, err := term.MakeRaw(fd)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Restore(fd, mode)
	w, h, err := term.GetSize(fd)
	if err != nil {
		t.Fatal(err)
	}
	draw := func(draft string) {
		border := strings.Repeat("─", w)
		footer := "? for shortcuts"
		if draft != "" {
			footer = "    auto       "
		}
		if os.Getenv("FLOPWIRE_TEST_AGY_TRAY") != "" {
			fmt.Printf("\x1b[?1049h\x1b[%d;1H%s\x1b[%d;1H> %s\x1b[%d;1H%s\x1b[%d;1H  \x1b[33m●\x1b[39m [16:19:49] \x1b[94mcron (every 15 minutes)\x1b[39m \x1b[33mrunning\x1b[39m\x1b[%d;1H%s\x1b[%d;1H%s\x1b[%d;%dH",
				h-5, border, h-4, draft, h-3, border, h-2, h-1, border, h, footer, h-4, 3+len(draft))
			return
		}
		fmt.Printf("\x1b[?1049h\x1b[%d;1H%s\x1b[%d;1H> %s\x1b[%d;1H%s\x1b[%d;1H%s\x1b[%d;%dH", h-3, border, h-2, draft, h-1, border, h, footer, h-2, 3+len(draft))
	}
	draw("")
	var draft bytes.Buffer
	var input [128]byte
	for {
		n, err := os.Stdin.Read(input[:])
		if err != nil {
			return
		}
		for _, c := range input[:n] {
			if c == '\r' {
				if err := os.WriteFile(filepath.Join(root, "submitted"), draft.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
				return
			}
			draft.WriteByte(c)
		}
		draw(draft.String())
	}
}

func TestAntigravityWakeInPrivateTmux(t *testing.T) {
	testAntigravityWakeInPrivateTmux(t, false)
}

func TestAntigravityWakeInPrivateTmuxWithTaskTray(t *testing.T) {
	testAntigravityWakeInPrivateTmux(t, true)
}

func testAntigravityWakeInPrivateTmux(t *testing.T, withTray bool) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	root, err := os.MkdirTemp("/tmp", "fw-agy-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	for _, dir := range []string{"presence", "brain"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	helper := filepath.Join(root, "agy")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", exe, helper).CombinedOutput(); err != nil {
		t.Fatalf("copy helper: %v %s", err, out)
	}
	socket := filepath.Join(root, "tmux")
	t.Setenv("TMUX", socket+",0,0")
	t.Setenv("FLOPWIRE_TEST_AGY_COMPOSER", root)
	if withTray {
		t.Setenv("FLOPWIRE_TEST_AGY_TRAY", "1")
	}
	cmd := exec.Command("tmux", "-S", socket, "-f", "/dev/null", "new-session", "-d", "-x", "80", "-y", "24", helper, "-test.run=^TestAntigravityComposerProcess$")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("private tmux: %v %s", err, out)
	}
	defer exec.Command("tmux", "-S", socket, "kill-server").Run()
	f := newFixture(t, "-")
	f.a.cfg.AntigravityRoot = filepath.Join(root, "brain")
	var target devicebus.Session
	target.SessionID = agySession
	lock := filepath.Join(root, "presence", agySession+".lock")
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(lock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture did not open lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := f.a.wakeAntigravity(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "submitted")
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(file); err == nil && string(raw) == agyWakePrompt {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("expected fixed notice and Enter")
}
