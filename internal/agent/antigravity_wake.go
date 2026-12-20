package agent

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
	"github.com/flopwire/flopwire/internal/devicebus"
	"github.com/flopwire/flopwire/internal/retrieval/local"
	"github.com/flopwire/flopwire/internal/transcript"
)

// Only this fixed line enters the terminal. The existing hook carries the envelope.
const agyWakePrompt = "Check your Flopwire inbox."
const paneIdentity = "#{pane_pid} #{pane_current_command} #{pane_dead} #{pane_in_mode} #{synchronize-panes} #{alternate_on} #{cursor_flag}"

func wakeTmux(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-N"}, args...)...)
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd.Output()
}

// The PID must be the program tmux launched directly into the pane. A
// shell that runs agy and could regain its prompt cannot receive wake keys.
func antigravityPanes(ctx context.Context) map[int]string {
	panes := map[int]string{}
	raw, err := wakeTmux(ctx, "list-panes", "-a", "-F", "#{pane_id} "+paneIdentity)
	if err != nil {
		return panes
	}
	for _, row := range strings.Split(string(raw), "\n") {
		f := strings.Fields(row)
		if len(f) != 8 || strings.Join(f[2:7], " ") != "agy 0 0 0 1" || !strings.HasPrefix(f[0], "%") {
			continue
		}
		if pid, err := strconv.Atoi(f[1]); err == nil && pid > 1 {
			panes[pid] = f[0]
		}
	}
	return panes
}

const maxAgyTrayRows = 12

var agyPlaceholder = regexp.MustCompile(`^\x1b\[94m>\x1b\[39m \x1b\[90m[^\x1b]+(?:\x1b\[39m)?$`)
var agySGR = regexp.MustCompile("\x1b\\[[0-9;]*m")
var agyTrayTask = regexp.MustCompile(`^  ● \[\d{2}:\d{2}:\d{2}\] .+ running$`)
var agyTrayAgent = regexp.MustCompile(`^  ● Agent\(.+\)  .+ · (?:\d+[dhms])+$`)
var agyTrayOverflow = regexp.MustCompile(`^  ↓ [1-9][0-9]* more$`)

// Capture from the composer's top border through the footer. Antigravity may
// render a background task/subagent tray between the composer bottom border
// and the footer, shifting cursor_y upward. A draft may place the cursor at
// its start, so cursor position alone is insufficient. The placeholder is dim,
// unlike a draft containing the same words. Unknown layouts fail closed.
func checkAgyComposer(ctx context.Context, pane string, pid int, draft string) (string, error) {
	format := paneIdentity + " #{cursor_x} #{cursor_y} #{pane_width} #{pane_height}"
	raw, err := wakeTmux(ctx, "display-message", "-p", "-t", pane, format)
	if err != nil {
		return "", &wakeError{code: busproto.WakeReasonCommandFailed, detail: "tmux display-message", err: err}
	}
	state := strings.TrimSpace(string(raw))
	var actual, x, y, w, h int
	var cmd string
	var dead, mode, sync, alt, cursor int
	_, err = fmt.Sscan(state, &actual, &cmd, &dead, &mode, &sync, &alt, &cursor, &x, &y, &w, &h)
	if err != nil || actual != pid || cmd != "agy" || dead != 0 || mode != 0 || sync != 0 || alt != 1 || cursor != 1 {
		return "", &wakeError{code: busproto.WakeReasonComposerNotReady, detail: fmt.Sprintf("Antigravity pane is not at the expected composer (cmd=%s dead=%d mode=%d sync=%d alt=%d cursor=%d)", cmd, dead, mode, sync, alt, cursor)}
	}
	below := h - 1 - y
	if h < 4 || y < 1 || x != 2+len(draft) || w < 32 || w > 4096 || (below != 2 && (below < 4 || below > 3+maxAgyTrayRows)) {
		return "", &wakeError{code: busproto.WakeReasonComposerNotReady, detail: fmt.Sprintf("Antigravity pane is not at the expected composer (cursor=%d,%d size=%dx%d)", x, y, w, h)}
	}
	raw, err = wakeTmux(ctx, "capture-pane", "-p", "-e", "-t", pane, "-S", strconv.Itoa(y-1), "-E", strconv.Itoa(h-1))
	if err != nil {
		return "", &wakeError{code: busproto.WakeReasonCommandFailed, detail: "tmux capture-pane", err: err}
	}
	if ok, reason := agyComposerRows(string(raw), w, draft); !ok || len(strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")) != below+2 {
		if reason == "" {
			reason = "row_count"
		}
		return "", &wakeError{code: busproto.WakeReasonComposerNotReady, detail: fmt.Sprintf("Antigravity pane is not at the expected composer (check=%s cursor=%d,%d size=%dx%d)", reason, x, y, w, h)}
	}
	// Recheck the identity, mode, and cursor in tmux's command queue at
	// dispatch. Never submit after a pane replacement, resize or mode change.
	return "#{==:" + format + "," + state + "}", nil
}

func agyComposerRows(raw string, width int, draft string) (bool, string) {
	rows := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(rows) != 4 && (len(rows) < 6 || len(rows) > 5+maxAgyTrayRows) {
		return false, "row_count"
	}
	border := strings.Repeat("─", width)
	if agySGR.ReplaceAllString(rows[0], "") != border || agySGR.ReplaceAllString(rows[2], "") != border {
		return false, "border"
	}
	if len(rows) > 4 {
		if agySGR.ReplaceAllString(rows[len(rows)-2], "") != border {
			return false, "border"
		}
		tray := rows[3 : len(rows)-2]
		for i, r := range tray {
			plain := agySGR.ReplaceAllString(r, "")
			if agyTrayTask.MatchString(plain) || agyTrayAgent.MatchString(plain) {
				continue
			}
			if i == len(tray)-1 && len(tray) >= 2 && agyTrayOverflow.MatchString(plain) {
				continue
			}
			return false, "tray"
		}
	}
	line := agySGR.ReplaceAllString(rows[1], "")
	footer := agySGR.ReplaceAllString(rows[len(rows)-1], "")
	if draft != "" {
		if !strings.HasPrefix(footer, " ") {
			return false, "footer"
		}
		if line != "> "+draft {
			return false, "draft"
		}
		return true, ""
	}
	if !strings.HasPrefix(footer, "? for shortcuts") {
		return false, "footer"
	}
	if line == ">" || agyPlaceholder.MatchString(rows[1]) {
		return true, ""
	}
	return false, "draft"
}

func guardedAgyKeys(ctx context.Context, pane, guard, keys string) error {
	// Both branches run inside tmux. Only a positive marker confirms dispatch.
	out, err := wakeTmux(ctx, "if-shell", "-F", "-t", pane, guard, "send-keys -t "+pane+" "+keys+" ; display-message -p submitted", "display-message -p changed")
	if err != nil {
		return &wakeError{code: busproto.WakeReasonCommandFailed, detail: "tmux send-keys", err: err}
	}
	if strings.TrimSpace(string(out)) != "submitted" {
		return &wakeError{code: busproto.WakeReasonPaneChanged, detail: "Antigravity pane changed before keys were sent"}
	}
	return nil
}

func (a *Agent) wakeAntigravity(ctx context.Context, s devicebus.Session) error {
	if busy, _ := a.hookBusy(transcript.AgentAntigravity, s.SessionID); busy {
		return &wakeError{code: busproto.WakeReasonSessionBusy, detail: "Antigravity session is busy"}
	}
	// Bypass the presence cache when issuing actual input.
	var live local.AntigravityPresence
	holders, ok := live.Holders(ctx, a.cfg.AntigravityRoot)
	pid := uniqueAntigravityPID(holders, s.SessionID)
	if !ok || pid <= 1 {
		return &wakeError{code: busproto.WakeReasonLockNotHeld, detail: "Antigravity conversation lock is no longer held"}
	}
	pane := antigravityPanes(ctx)[pid]
	if pane == "" {
		return &wakeError{code: busproto.WakeReasonPaneNotFound, detail: "Antigravity process has no eligible tmux pane"}
	}
	guard, err := checkAgyComposer(ctx, pane, pid, "")
	if err != nil {
		return err
	}
	if err := guardedAgyKeys(ctx, pane, guard, "-l '"+agyWakePrompt+"'"); err != nil {
		return err
	}
	// The TUI renders asynchronously. Submit only after seeing our exact
	// notice as the entire draft, with the cursor at its end.
	for i := 0; i < 12; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
		guard, err = checkAgyComposer(ctx, pane, pid, agyWakePrompt)
		if err == nil {
			return guardedAgyKeys(ctx, pane, guard, "Enter")
		}
	}
	return &wakeError{code: busproto.WakeReasonPaneChanged, detail: "Antigravity composer did not show the expected wake notice"}
}

func uniqueAntigravityPID(holders map[string]int, session string) int {
	pid := holders[session]
	for id, other := range holders {
		if id != session && other == pid {
			return 0
		}
	}
	return pid
}
