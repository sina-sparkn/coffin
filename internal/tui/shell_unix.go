//go:build !windows

package tui

import (
	"os/exec"
	"syscall"
	"time"
)

type shellHandle struct{}

func setShellProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachShellHandle(_ *exec.Cmd) *shellHandle {
	return &shellHandle{}
}

func (h *shellHandle) kill(cmd *exec.Cmd, exited <-chan struct{}) {
	killShellProcessGroup(cmd, exited)
}

func (h *shellHandle) close() {}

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
	go func() {
		timer := time.NewTimer(1 * time.Second)
		defer timer.Stop()
		select {
		case <-exited:
			return
		case <-timer.C:
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}()
}
