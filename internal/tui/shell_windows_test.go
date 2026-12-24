//go:build windows

package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWindowsJobObjectCancelsTreeAndNormalCompletion(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "orphan-check.txt")

	// Normal completion without cancellation.
	buf := &shellBuffer{limit: 4096}
	code, err := execShellProcess(context.Background(), dir, "echo coffin-win-ok", buf)
	if err != nil || code != 0 {
		t.Fatalf("expected normal exit 0, got code=%d err=%v", code, err)
	}
	out, _ := buf.snapshot()
	if !strings.Contains(out, "coffin-win-ok") {
		t.Fatalf("unexpected output: %q", out)
	}

	// Spawn a parent cmd that launches a delayed child writing marker after 2s.
	// Cancelling after 200ms must kill the entire Job Object so marker never appears.
	ctx, cancel := context.WithCancel(context.Background())
	cmd := `start /b cmd /c "timeout /t 3 /nobreak >nul && echo escaped > "` + marker + `"" && timeout /t 10 /nobreak >nul`
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = execShellProcess(ctx, dir, cmd, &shellBuffer{limit: 4096})
	}()
	time.Sleep(250 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("execShellProcess did not exit after cancellation")
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("child process escaped Job Object and wrote marker file")
	}

	// Concurrent cancellations must exit cleanly without leaking handles.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, ccancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer ccancel()
			_, _ = execShellProcess(cctx, dir, "timeout /t 10 /nobreak >nul", &shellBuffer{limit: 1024})
		}()
	}
	wg.Wait()
}
