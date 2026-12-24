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

// killProcessGroup terminates cmd's process group with SIGTERM and synchronously
// escalates to SIGKILL if exited has not closed within the grace window, so
// processes ignoring SIGTERM are killed before Stop() returns and Coffin exits.
func killProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if exited != nil && isStopped(exited) {
		return
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)

	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	if exited != nil {
		select {
		case <-exited:
			// Also ensure no orphaned child process remains in the group.
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			return
		case <-timer.C:
		}
	} else {
		<-timer.C
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	if exited != nil {
		killWait := time.NewTimer(500 * time.Millisecond)
		defer killWait.Stop()
		select {
		case <-exited:
		case <-killWait.C:
		}
	}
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
