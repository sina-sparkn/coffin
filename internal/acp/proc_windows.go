//go:build windows

package acp

import "os/exec"

func setProcessGroup(cmd *exec.Cmd) {}

func killProcessGroup(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if exited != nil && isStopped(exited) {
		return
	}
	_ = cmd.Process.Kill()
}

func exitSignal(err *exec.ExitError) *string {
	return nil
}
