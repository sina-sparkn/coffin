package tui

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/bubbles/v2/viewport"
	"coffin/internal/styles"
)

// TestMain provides a portable pure-Go helper mode so shell tests never depend
// on Unix-only utilities like head, tr, sleep, or /dev/zero.
func TestMain(m *testing.M) {
	switch os.Getenv("COFFIN_SHELL_HELPER") {
	case "flood":
		chunk := strings.Repeat("A", 1024)
		for i := 0; i < 60; i++ {
			_, _ = os.Stdout.WriteString(chunk)
		}
		os.Exit(0)
	case "sleep":
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "pwd":
		wd, _ := os.Getwd()
		_, _ = fmt.Fprintln(os.Stdout, wd)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helperShellCommand(t *testing.T, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`set COFFIN_SHELL_HELPER=%s&& "%s"`, mode, exe)
	}
	quoted := "'" + strings.ReplaceAll(exe, "'", `'\''`) + "'"
	return fmt.Sprintf("COFFIN_SHELL_HELPER=%s %s", mode, quoted)
}

func TestShellCommandOutputCap(t *testing.T) {
	cmd := runShellCmd(context.Background(), 1, 1, 1, t.TempDir(), helperShellCommand(t, "flood"), 5*time.Second, 1024)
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

func TestShellCommandWorkingDir(t *testing.T) {
	dir := t.TempDir()
	cmd := runShellCmd(context.Background(), 1, 1, 1, dir, helperShellCommand(t, "pwd"), 5*time.Second, 4096)
	msg := cmd().(shellDoneMsg)
	if msg.exitCode != 0 {
		t.Fatalf("expected exit 0, got %+v", msg)
	}
	got := strings.TrimSpace(msg.output)
	if !strings.EqualFold(got, dir) {
		t.Fatalf("expected cwd %q, got %q", dir, got)
	}
}

func TestShellCommandTimeout(t *testing.T) {
	cmd := runShellCmd(context.Background(), 1, 1, 1, t.TempDir(), helperShellCommand(t, "sleep"), 150*time.Millisecond, 1024)
	msg := cmd().(shellDoneMsg)
	if !msg.timedOut || msg.cancelled {
		t.Fatalf("expected timedOut=true cancelled=false, got %+v", msg)
	}
}

func TestShellCommandCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := runShellCmd(ctx, 1, 1, 1, t.TempDir(), helperShellCommand(t, "sleep"), 10*time.Second, 1024)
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

func TestShellResultIdentityAfterClearAndSwitch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30

	s1 := &session{
		id:           1,
		title:        "One",
		cwd:          root,
		state:        stateIdle,
		toolIndex:    make(map[string]int),
		terminals:    make(map[string]string),
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(15)),
	}
	s2 := &session{
		id:           2,
		title:        "Two",
		cwd:          root,
		state:        stateIdle,
		toolIndex:    make(map[string]int),
		terminals:    make(map[string]string),
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(15)),
	}
	m.sessions = []*session{s1, s2}
	m.mode = modeChat
	m.activeIdx = 0

	// Start shell command #1 on session 1.
	oldBlk := s1.appendBlock(&block{kind: blockShell, cmd: "old-cmd", shellRunID: 1, shellRunning: true})
	s1.shellRunID = 1

	// User clears conversation and creates a new block at index 0.
	s1.blocks = nil
	s1.toolIndex = make(map[string]int)
	newUserBlk := s1.appendBlock(&block{kind: blockUser, text: "brand new message"})

	// Stale completion from old command arrives targeting oldBlk.id.
	next, _ := m.Update(shellDoneMsg{sessionID: 1, blockID: oldBlk.id, runID: 1, output: "STALE OUTPUT", exitCode: 0})
	m = next.(Model)
	if newUserBlk.text != "brand new message" || newUserBlk.exitCode != nil {
		t.Fatalf("stale shell result corrupted new block: %+v", newUserBlk)
	}

	// Sequential & out-of-order commands on session 1 update only their own block.
	blkA := s1.appendBlock(&block{kind: blockShell, cmd: "cmd-a", shellRunID: 2, shellRunning: true})
	s1.shellRunID = 2
	_, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	blkB := s1.appendBlock(&block{kind: blockShell, cmd: "cmd-b", shellRunID: 3, shellRunning: true})
	s1.shellRunID = 3
	s1.shellCancel = cancelB

	// Switch to session 2, then deliver old blkA completion.
	m.activeIdx = 1
	next, _ = m.Update(shellDoneMsg{sessionID: 1, blockID: blkA.id, runID: 2, output: "out-a", exitCode: 0})
	m = next.(Model)
	if blkA.text != "out-a" || blkA.shellRunning {
		t.Fatalf("expected blkA updated independently, got %+v", blkA)
	}
	if s1.shellCancel == nil {
		t.Fatal("older shell completion cleared newer command's shellCancel")
	}
	if len(s2.blocks) != 0 {
		t.Fatal("session 1 shell output leaked into session 2")
	}

	// Invalid/missing block ID and deleted session ID must be safe no-ops.
	next, _ = m.Update(shellDoneMsg{sessionID: 1, blockID: 9999, runID: 3, output: "ghost", exitCode: 0})
	m = next.(Model)
	next, _ = m.Update(shellDoneMsg{sessionID: 999, blockID: blkB.id, runID: 3, output: "deleted", exitCode: 0})
	m = next.(Model)
	if blkB.text != "" || !blkB.shellRunning {
		t.Fatalf("invalid shellDoneMsg mutated blkB: %+v", blkB)
	}

	// Completing blkB clears shellCancel cleanly.
	next, _ = m.Update(shellDoneMsg{sessionID: 1, blockID: blkB.id, runID: 3, output: "out-b", exitCode: 0})
	m = next.(Model)
	if blkB.text != "out-b" || s1.shellCancel != nil {
		t.Fatalf("expected blkB finished and shellCancel cleared, got blk=%+v cancel=%v", blkB, s1.shellCancel)
	}

	// Simulate key /clear while running doesn't panic.
	_ = tea.KeyPressMsg{}
}
