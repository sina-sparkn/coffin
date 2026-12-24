package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"coffin/internal/styles"
)

func TestShellCommandOutputCap(t *testing.T) {
	cmd := runShellCmd(context.Background(), 1, 0, 1, t.TempDir(), "head -c 50000 /dev/zero | tr '\\0' 'A'", 5*time.Second, 1024)
	msg, ok := cmd().(shellDoneMsg)
	if !ok {
		t.Fatalf("expected shellDoneMsg, got %T", msg)
	}
	if !msg.truncated {
		t.Fatal("expected output to be marked truncated")
	}
	if len(msg.output) != 1024 {
		t.Fatalf("expected output capped at 1024 bytes, got %d", len(msg.output))
	}
	if msg.exitCode != 0 || msg.cancelled || msg.timedOut {
		t.Fatalf("unexpected shell status: %+v", msg)
	}
}

func TestShellCommandTimeout(t *testing.T) {
	cmd := runShellCmd(context.Background(), 1, 0, 1, t.TempDir(), "sleep 30", 150*time.Millisecond, 1024)
	msg := cmd().(shellDoneMsg)
	if !msg.timedOut || msg.cancelled {
		t.Fatalf("expected timedOut=true cancelled=false, got %+v", msg)
	}
}

func TestShellCommandCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := runShellCmd(ctx, 1, 0, 1, t.TempDir(), "sleep 30", 10*time.Second, 1024)
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	msg := cmd().(shellDoneMsg)
	if !msg.cancelled || msg.timedOut {
		t.Fatalf("expected cancelled=true timedOut=false, got %+v", msg)
	}
}

func TestShellBlockStatusBadges(t *testing.T) {
	th := styles.Default()
	re := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	strip := func(s string) string { return re.ReplaceAllString(s, "") }
	zero := 0

	cases := []struct {
		name string
		blk  block
		want string
	}{
		{"running", block{kind: blockShell, cmd: "sleep 5", shellRunning: true}, "running"},
		{"cancelled", block{kind: blockShell, cmd: "sleep 5", shellCancelled: true}, "cancelled"},
		{"timed_out", block{kind: blockShell, cmd: "sleep 5", shellTimedOut: true}, "timed out"},
		{"finished", block{kind: blockShell, cmd: "echo ok", exitCode: &zero, shellTruncated: true}, "exit 0"},
	}
	for _, tc := range cases {
		out := strip(tc.blk.render(th, 80, nil, true, false))
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: expected badge %q in:\n%s", tc.name, tc.want, out)
		}
	}
	done := strip((&block{kind: blockShell, cmd: "yes", exitCode: &zero, shellTruncated: true}).render(th, 80, nil, true, false))
	if !strings.Contains(done, "truncated") {
		t.Errorf("expected truncated badge in:\n%s", done)
	}
}
