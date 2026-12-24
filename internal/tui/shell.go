package tui

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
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

		sh, flag := "sh", "-c"
		if runtime.GOOS == "windows" {
			sh, flag = "cmd", "/C"
		}
		cmd := exec.Command(sh, flag, command)
		cmd.Dir = cwd
		setShellProcessGroup(cmd)

		buf := &shellBuffer{limit: maxBytes}
		cmd.Stdout = buf
		cmd.Stderr = buf

		if err := cmd.Start(); err != nil {
			return shellDoneMsg{
				sessionID: sessionID,
				blockID:   blockID,
				runID:     runID,
				output:    err.Error(),
				exitCode:  -1,
			}
		}

		handle := attachShellHandle(cmd)
		defer handle.close()

		done := make(chan struct{})
		go func() {
			select {
			case <-runCtx.Done():
				handle.kill(cmd, done)
			case <-done:
			}
		}()

		err := cmd.Wait()
		close(done)

		out, truncated := buf.snapshot()
		cancelled := errors.Is(ctx.Err(), context.Canceled)
		timedOut := !cancelled && errors.Is(runCtx.Err(), context.DeadlineExceeded)
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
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
