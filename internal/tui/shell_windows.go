//go:build windows

package tui

import "os/exec"

func setShellProcessGroup(cmd *exec.Cmd) {}

func killShellProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	select {
	case <-exited:
		return
	default:
	}
	_ = cmd.Process.Kill()
}
