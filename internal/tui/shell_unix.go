//go:build !windows

package tui

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func execShellProcess(runCtx context.Context, cwd, command string, buf *shellBuffer) (int, error) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = buf
	cmd.Stderr = buf

	if err := cmd.Start(); err != nil {
		return -1, err
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			killShellProcessGroup(cmd, done)
		case <-done:
		}
	}()

	err := cmd.Wait()
	close(done)

	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return -1, nil
}

func killShellProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	select {
	case <-exited:
		return
	default:
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	timer := time.NewTimer(1 * time.Second)
	defer timer.Stop()
	select {
	case <-exited:
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return
	case <-timer.C:
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	killWait := time.NewTimer(500 * time.Millisecond)
	defer killWait.Stop()
	select {
	case <-exited:
	case <-killWait.C:
	}
}
