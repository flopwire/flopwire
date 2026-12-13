package agent

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/flopwire/flopwire/internal/fsprobe"
)

// Codex writer lock states (codexWriter).
const (
	codexUnknown  = iota // could not tell this time
	codexHeld            // a running Codex holds the thread's writer lock
	codexReleased        // the lock file is there and nobody holds it
)

// codexWriter reports whether a Codex process holds the writer lock
// thread-writer-locks/<thread>.lock. Codex (codex-rs/rollout writer_lock.rs)
// holds an exclusive flock on that file while a process writes the
// thread, and the kernel releases it when the process exits, also on
// SIGKILL; the file itself is left behind by an exit that skips cleanup
// (codex exec), so its existence says nothing.
//
// Every Codex writer takes the directory's .coordination.lock before it
// tries the thread lock, and so does its cleanup. codexWriters takes the
// coordination lock once (with a brief bounded retry on EWOULDBLOCK, else
// unknown this time) and probes every thread lock file without waiting
// (refused: held), then releases it. A Codex that starts meanwhile waits on
// the coordination lock briefly; it is never refused its thread. Without a
// coordination file (a Codex from before it) the state is unknown. Nothing
// is written.
func codexWriter(lock string) int {
	return codexWriters(filepath.Dir(lock), []string{lock})[lock]
}

// codexWriters probes every lock file in locks under a single acquisition of
// dir/.coordination.lock.
func codexWriters(dir string, locks []string) map[string]int {
	return codexWritersWithRetry(dir, locks, nil)
}

func defaultCodexLockRetry(attempt int) bool {
	if attempt >= 4 {
		return false
	}
	time.Sleep(2 * time.Millisecond)
	return true
}

func codexWritersWithRetry(dir string, locks []string, retry func(int) bool) map[string]int {
	out := make(map[string]int, len(locks))
	for _, lock := range locks {
		out[lock] = codexUnknown
	}
	if len(locks) == 0 {
		return out
	}
	if retry == nil {
		retry = defaultCodexLockRetry
	}
	coord, err := fsprobe.Open(filepath.Join(dir, ".coordination.lock"))
	if err != nil {
		return out
	}
	defer coord.Close()
	for attempt := 0; ; attempt++ {
		err := unix.Flock(int(coord.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) || !retry(attempt) {
			return out
		}
	}
	defer unix.Flock(int(coord.Fd()), unix.LOCK_UN)
	for _, lock := range locks {
		out[lock] = probeCodexLock(lock)
	}
	return out
}

func probeCodexLock(lock string) int {
	f, err := fsprobe.Open(lock)
	if errors.Is(err, os.ErrNotExist) {
		return codexReleased // removed by its writer's cleanup meanwhile
	}
	if err != nil {
		return codexUnknown
	}
	defer f.Close()
	switch err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); {
	case errors.Is(err, unix.EWOULDBLOCK):
		return codexHeld
	case err != nil:
		return codexUnknown
	}
	unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return codexReleased
}
