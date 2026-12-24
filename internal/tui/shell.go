package tui

import (
	"context"
	"errors"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	defaultShellTimeout = 2 * time.Minute
	maxShellOutputBytes = 256 * 1024
)

// shellBuffer is a thread-safe bounded output writer that retains up to limit
// bytes (keeping the tail) so runaway shell commands cannot exhaust memory.
type shellBuffer struct {
	mu        sync.Mutex
	limit     int
	data      []byte
	truncated bool
}

func (b *shellBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if b.limit > 0 && len(b.data) > b.limit {
		drop := len(b.data) - b.limit
		b.data = append([]byte(nil), b.data[drop:]...)
		b.truncated = true
	}
	return len(p), nil
}

func (b *shellBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data), b.truncated
}

func runShellCmd(ctx context.Context, sessionID int, blockID uint64, runID int, cwd, command string, timeout time.Duration, maxBytes int) tea.Cmd {
	return func() tea.Msg {
		if timeout <= 0 {
			timeout = defaultShellTimeout
		}
		if maxBytes <= 0 {
			maxBytes = maxShellOutputBytes
		}
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		buf := &shellBuffer{limit: maxBytes}
		code, startErr := execShellProcess(runCtx, cwd, command, buf)
		if startErr != nil {
			return shellDoneMsg{
				sessionID: sessionID,
				blockID:   blockID,
				runID:     runID,
				output:    startErr.Error(),
				exitCode:  -1,
			}
		}

		out, truncated := buf.snapshot()
		cancelled := errors.Is(ctx.Err(), context.Canceled)
		timedOut := !cancelled && errors.Is(runCtx.Err(), context.DeadlineExceeded)
		return shellDoneMsg{
			sessionID: sessionID,
			blockID:   blockID,
			runID:     runID,
			output:    out,
			exitCode:  code,
			cancelled: cancelled,
			timedOut:  timedOut,
			truncated: truncated,
		}
	}
}
