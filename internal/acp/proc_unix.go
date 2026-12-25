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
// escalates to SIGKILL if processes remain in the group within the grace window.
// Even if the group leader has already exited, background children in the same
// PGID keep the group ID alive until signalled; checking syscall.Kill(-pid, 0)
// avoids signalling an already-empty group while reliably killing orphans.
func killProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if exited != nil && isStopped(exited) {
		// Parent exited already; only signal if background children still inhabit PGID.
		if syscall.Kill(-pid, 0) != nil {
			return
		}
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		deadline := time.Now().Add(500 * time.Millisecond)
		for time.Now().Before(deadline) {
			if syscall.Kill(-pid, 0) != nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)

	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	if exited != nil {
		select {
		case <-exited:
			if syscall.Kill(-pid, 0) == nil {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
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
