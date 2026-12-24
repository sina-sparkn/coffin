//go:build !windows

package acp

import (
	"os/exec"
	"syscall"
	"time"
)

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup terminates cmd's process group with SIGTERM and escalates to
// SIGKILL only if exited has not closed within the grace window, preventing
// SIGKILL from hitting a recycled PGID.
func killProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if exited != nil && isStopped(exited) {
		return
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		timer := time.NewTimer(1500 * time.Millisecond)
		defer timer.Stop()
		if exited != nil {
			select {
			case <-exited:
				return
			case <-timer.C:
			}
		} else {
			<-timer.C
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}()
}

func exitSignal(err *exec.ExitError) *string {
	if err == nil {
		return nil
	}
	if ws, ok := err.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		s := ws.Signal().String()
		return &s
	}
	return nil
}
