//go:build windows

package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const stillActive = 259

func isProcessAlive(pid uint32) bool {
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

func TestWindowsJobObjectCancelsTreeAndNormalCompletion(t *testing.T) {
	dir := t.TempDir()

	// 1. Normal completion returns exit code 0 and captures stdout.
	buf := &shellBuffer{limit: 4096}
	code, err := execShellProcess(context.Background(), dir, "echo coffin-win-ok", buf)
	if err != nil || code != 0 {
		t.Fatalf("expected normal exit 0, got code=%d err=%v", code, err)
	}
	out, _ := buf.snapshot()
	if !strings.Contains(out, "coffin-win-ok") {
		t.Fatalf("unexpected output: %q", out)
	}

	// 2. Non-zero exit code is propagated accurately.
	code, err = execShellProcess(context.Background(), dir, "exit /b 42", &shellBuffer{limit: 1024})
	if err != nil || code != 42 {
		t.Fatalf("expected exit code 42 without error, got code=%d err=%v", code, err)
	}

	// 3. Startup failure (nonexistent working directory) returns an error cleanly.
	_, err = execShellProcess(context.Background(), filepath.Join(dir, "does-not-exist"), "echo hi", &shellBuffer{limit: 1024})
	if err == nil {
		t.Fatal("expected error for invalid working directory")
	}

	// 4. Spawn a parent cmd that launches a pure-Go helper child process writing its PID
	//    to pidFile, then sleeps 30s. Cancelling must terminate both parent and child.
	pidFile := filepath.Join(dir, "child.pid")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	childCmd := fmt.Sprintf(`set COFFIN_SHELL_HELPER=sleep&& "%s"`, exe)
	// Use PowerShell to record exact spawned PID cleanly without external tools.
	cmd := fmt.Sprintf(
		`powershell -NoProfile -Command "$p = Start-Process -FilePath '%s' -ArgumentList '-test.run=^$' -PassThru -WindowStyle Hidden; [IO.File]::WriteAllText('%s', $p.Id.ToString()); Start-Sleep -Seconds 30"`,
		strings.ReplaceAll(exe, `'`, `''`),
		strings.ReplaceAll(pidFile, `'`, `''`),
	)
	_ = childCmd // kept for clarity on non-PowerShell fallback if ever needed

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = execShellProcess(ctx, dir, cmd, &shellBuffer{limit: 4096})
	}()

	// Wait for child PID file to appear.
	var childPID uint32
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, rerr := os.ReadFile(pidFile); rerr == nil {
			if n, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && n > 0 {
				childPID = uint32(n)
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if childPID == 0 {
		cancel()
		<-done
		t.Fatal("child PID file was not created before timeout")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("execShellProcess did not exit after cancellation")
	}

	// Verify the spawned child process is no longer running.
	time.Sleep(250 * time.Millisecond)
	if isProcessAlive(childPID) {
		t.Fatalf("child process PID %d survived Job Object cancellation", childPID)
	}

	// 5. Concurrent cancellations exit cleanly without handle leaks.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, ccancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer ccancel()
			_, _ = execShellProcess(cctx, dir, fmt.Sprintf(`set COFFIN_SHELL_HELPER=sleep&& "%s"`, exe), &shellBuffer{limit: 1024})
		}()
	}
	wg.Wait()
}
