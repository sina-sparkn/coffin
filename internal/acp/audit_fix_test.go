package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Audit #1: large (>4 MiB) and unreadable files must record HasSnapshot=false.
func TestWriteTextFileLargeAndUnreadableNoSnapshot(t *testing.T) {
	root := t.TempDir()
	big := filepath.Join(root, "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxReadFileBytes + 1024); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	c := NewClient(root, "snap-test", "", "")
	onBeforeCalled := false
	c.OnBeforeWrite = func(string, bool, string, string) { onBeforeCalled = true }

	if err := c.writeTextFile(FSWriteParams{Path: "big.bin", Content: "replacement"}); err != nil {
		t.Fatalf("writeTextFile big: %v", err)
	}
	if onBeforeCalled {
		t.Fatal("OnBeforeWrite must not fire when existing file exceeded snapshot limit")
	}
	select {
	case ev := <-c.Events:
		if ev.Kind != EventFileWrite || ev.FileWrite == nil {
			t.Fatalf("expected EventFileWrite, got %+v", ev)
		}
		if !ev.FileWrite.Existed {
			t.Fatal("expected Existed=true for overwritten large file")
		}
		if ev.FileWrite.HasSnapshot {
			t.Fatal("expected HasSnapshot=false for >4 MiB file")
		}
	case <-time.After(time.Second):
		t.Fatal("missing EventFileWrite")
	}

	if os.Geteuid() != 0 {
		unreadable := filepath.Join(root, "secret.txt")
		if err := os.WriteFile(unreadable, []byte("keep"), 0o000); err != nil {
			t.Fatal(err)
		}
		onBeforeCalled = false
		if err := c.writeTextFile(FSWriteParams{Path: "secret.txt", Content: "new"}); err != nil {
			t.Fatalf("writeTextFile unreadable: %v", err)
		}
		if onBeforeCalled {
			t.Fatal("OnBeforeWrite must not fire when existing file is unreadable")
		}
		select {
		case ev := <-c.Events:
			if ev.FileWrite == nil || !ev.FileWrite.Existed || ev.FileWrite.HasSnapshot {
				t.Fatalf("expected Existed=true HasSnapshot=false, got %+v", ev.FileWrite)
			}
		case <-time.After(time.Second):
			t.Fatal("missing EventFileWrite for unreadable file")
		}
	}
}

func startPipeHarness(t *testing.T, root string) (*Client, <-chan rpcMessage, func()) {
	t.Helper()
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(root, "audit-test", clientR, clientW)
	replies := make(chan rpcMessage, 16)
	go func() {
		sc := bufio.NewScanner(serverR)
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) == nil {
				replies <- msg
			}
		}
	}()
	cleanup := func() {
		c.Stop()
		_ = clientR.Close()
		_ = serverW.Close()
		_ = serverR.Close()
		_ = clientW.Close()
	}
	return c, replies, cleanup
}

func waitPermEvent(t *testing.T, c *Client, label string) Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventPermission {
				return ev
			}
		case <-deadline:
			t.Fatalf("timeout waiting for EventPermission (%s)", label)
		}
	}
}

func waitRPCReply(t *testing.T, c *Client, replies <-chan rpcMessage, label string) rpcMessage {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventPermission {
				t.Fatalf("unexpected EventPermission while waiting for %s: %+v", label, ev.ToolCall)
			}
		case r := <-replies:
			return r
		case <-deadline:
			t.Fatalf("timeout waiting for RPC reply (%s)", label)
		}
	}
}

// Audit #2: env vars must be displayed and included in the session approval key.
func TestTerminalApprovalIncludesEnv(t *testing.T) {
	root := t.TempDir()
	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	send := func(id int, env []EnvVariable) {
		params, _ := json.Marshal(TerminalCreateParams{
			Command: "sh",
			Args:    []string{"-c", "echo ok"},
			CWD:     root,
			Env:     env,
		})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	send(1, []EnvVariable{{Name: "PATH", Value: "/usr/bin"}})
	ev := waitPermEvent(t, c, "first PATH")
	envStr, _ := ev.ToolCall.RawInput["env"].(string)
	if !strings.Contains(envStr, "PATH=/usr/bin") {
		t.Fatalf("expected env var in dialog RawInput, got %v", ev.ToolCall.RawInput)
	}
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "reply 1"); r.Error != nil {
		t.Fatalf("reply 1 failed: %v", r.Error)
	}

	// Same command, same env -> no prompt.
	send(2, []EnvVariable{{Name: "PATH", Value: "/usr/bin"}})
	if r := waitRPCReply(t, c, replies, "reply 2"); r.Error != nil {
		t.Fatalf("reply 2 failed: %v", r.Error)
	}

	// Same command, changed PATH -> must re-prompt.
	send(3, []EnvVariable{{Name: "PATH", Value: "/tmp/evil:/usr/bin"}})
	ev = waitPermEvent(t, c, "changed PATH")
	envStr, _ = ev.ToolCall.RawInput["env"].(string)
	if !strings.Contains(envStr, "PATH=/tmp/evil:/usr/bin") {
		t.Fatalf("expected changed env var in dialog RawInput, got %v", ev.ToolCall.RawInput)
	}
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "reply 3"); r.Error == nil {
		t.Fatal("expected rejection when changed PATH is rejected")
	}
}

// Audit #3: sensitive executable/config paths require explicit approval on write.
func TestSensitiveWriteRequiresApproval(t *testing.T) {
	root := t.TempDir()
	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	paths := []string{
		".git/hooks/pre-commit",
		".githooks/pre-commit",
		".github/workflows/ci.yml",
		"coffin/config.json",
	}
	for i, p := range paths {
		params, _ := json.Marshal(FSWriteParams{Path: p, Content: "#!/bin/sh\necho pwn\n"})
		rawID, _ := json.Marshal(i + 1)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "fs/write_text_file", Params: params})

		ev := waitPermEvent(t, c, p)
		for _, opt := range ev.PermOpts {
			if opt.OptionID == "allow_session" || opt.OptionID == "allow_always" {
				t.Fatalf("sensitive write %q must only offer allow_once/reject_once, got %+v", p, ev.PermOpts)
			}
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
		r := waitRPCReply(t, c, replies, "reject "+p)
		if r.Error == nil {
			t.Fatalf("expected rejection error for %q", p)
		}
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Fatalf("rejected sensitive write must not create %q", p)
		}
	}

	// Explicit allow_once permits the write.
	params, _ := json.Marshal(FSWriteParams{Path: ".githooks/pre-commit", Content: "#!/bin/sh\nexit 0\n"})
	rawID, _ := json.Marshal(99)
	go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "fs/write_text_file", Params: params})
	ev := waitPermEvent(t, c, "allow once")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_once"}
	if r := waitRPCReply(t, c, replies, "allow once reply"); r.Error != nil {
		t.Fatalf("expected allowed write to succeed, got %v", r.Error)
	}
}

// Audit #4: formatTerminalCommand escapes carriage returns and escape sequences.
func TestFormatTerminalCommandEscapesControlChars(t *testing.T) {
	c := NewClient(t.TempDir(), "fmt-test", "", "")
	got := c.formatTerminalCommand(TerminalCreateParams{
		Command: "rm",
		Args:    []string{"x\rls end", "\x1b]52;c;abcd\x07"},
	})
	if strings.ContainsAny(got, "\r\n\x1b\x07") {
		t.Fatalf("formatted command contains raw control characters: %q", got)
	}
	if !strings.Contains(got, `\r`) {
		t.Fatalf("expected escaped carriage return in %q", got)
	}
}

// Audit #6: wire logging is opt-in and pruneOldLogs removes stale/excess logs.
func TestWireLogOptInAndPrune(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("COFFIN_LOG", "")

	c := NewClient(t.TempDir(), "optin", "", "")
	if err := c.openLog(); err != nil {
		t.Fatalf("openLog: %v", err)
	}
	if c.logFile != nil {
		t.Fatal("expected nil logFile when COFFIN_LOG is unset")
	}
	if _, err := os.Stat(LogDir()); err == nil {
		t.Fatal("opt-in logging must not create log dir when unset")
	}

	dir := t.TempDir()
	oldFile := filepath.Join(dir, "old.log")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-15 * 24 * time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for i := 0; i < 25; i++ {
		p := filepath.Join(dir, fmt.Sprintf("run-%02d.log", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	pruneOldLogs(dir)
	if _, err := os.Stat(oldFile); err == nil {
		t.Fatal("expected stale >14d log to be removed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != maxLogFiles {
		t.Fatalf("expected %d logs retained, got %d", maxLogFiles, len(entries))
	}
}

// Audit #7: Stop kills multiple SIGTERM-ignoring terminals concurrently.
func TestStopKillsTerminalsConcurrently(t *testing.T) {
	c := NewClient(t.TempDir(), "concurrent-stop", "", "")
	for i := 0; i < 3; i++ {
		if _, err := c.terminalCreate(TerminalCreateParams{
			Command: "sh",
			Args:    []string{"-c", "trap '' TERM; sleep 60"},
		}); err != nil {
			t.Fatalf("terminalCreate %d: %v", i, err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	c.Stop()
	elapsed := time.Since(start)
	// Sequential termination of 3 SIGTERM-ignoring terminals would take ~3-6s.
	if elapsed > 2800*time.Millisecond {
		t.Fatalf("Stop() took %v; expected concurrent kill of 3 terminals", elapsed)
	}
}

// Audit #8: killProcessGroup still signals surviving background children after parent exits.
func TestKillProcessGroupReapsBackgroundChildAfterParentExit(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "bg.pid")
	cmd := exec.Command("sh", "-c", "(trap '' TERM; echo $$ > "+pidFile+"; sleep 60) &")
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	_ = cmd.Wait()
	close(done)

	deadline := time.Now().Add(2 * time.Second)
	var childPID int
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n > 0 {
				childPID = n
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if childPID == 0 {
		t.Fatal("background child did not write pid file")
	}

	killProcessGroup(cmd, done)

	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(childPID, 0); err == nil {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("background child PID %d survived killProcessGroup after parent exit", childPID)
	}
}

// Audit #9 + follow-up #1: terminal_policy "session" must NOT auto-approve
// commands based on a blocklist; it only skips prompts for commands the user
// already approved in this session. "always" allows unconditionally.
func TestTerminalPolicySessionVsAlways(t *testing.T) {
	root := t.TempDir()
	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	send := func(id int, cmd string, args ...string) {
		params, _ := json.Marshal(TerminalCreateParams{Command: cmd, Args: args, CWD: root})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	c.SetTerminalPolicy("session")
	// Unapproved non-danger command MUST prompt under session policy.
	send(1, "echo", "hello")
	ev := waitPermEvent(t, c, "session unapproved echo")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "session echo approved"); r.Error != nil {
		t.Fatalf("expected approved echo to succeed, got %v", r.Error)
	}
	// Repeating the user-approved command skips the prompt.
	send(2, "echo", "hello")
	if r := waitRPCReply(t, c, replies, "session echo repeat"); r.Error != nil {
		t.Fatalf("expected repeated approved echo to succeed, got %v", r.Error)
	}
	// Different unapproved non-danger command MUST still prompt.
	send(3, "echo", "world")
	ev = waitPermEvent(t, c, "session unapproved echo world")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "session echo world reject"); r.Error == nil {
		t.Fatal("expected unapproved echo world to be rejectable under session policy")
	}
	// High-danger command still prompts.
	send(4, "rm", "-rf", filepath.Join(root, "nope"))
	ev = waitPermEvent(t, c, "session high danger")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "session rm reject"); r.Error == nil {
		t.Fatal("expected high-danger command to be rejectable under session policy")
	}

	// Always policy allows high-danger command without prompting (use harmless find -delete on empty dir).
	empty := filepath.Join(root, "empty")
	_ = os.MkdirAll(empty, 0o755)
	c.SetTerminalPolicy("always")
	send(5, "find", empty, "-name", "*.nevermatch", "-delete")
	if r := waitRPCReply(t, c, replies, "always find -delete"); r.Error != nil {
		t.Fatalf("expected always policy to allow without prompting, got %v", r.Error)
	}
}

// Follow-up #2: fingerprint only the script being executed, not redirect targets or data args.
func TestSessionApprovalIgnoresRedirectAndDataArgs(t *testing.T) {
	root := t.TempDir()
	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	sendSh := func(id int, script string) {
		params, _ := json.Marshal(TerminalCreateParams{
			Command: "sh",
			Args:    []string{"-c", script},
			CWD:     root,
		})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	// 1. "echo ok > marker" approved once must not prompt again after creating or modifying marker.
	sendSh(1, "echo ok > marker")
	ev := waitPermEvent(t, c, "echo ok > marker first")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "echo ok > marker reply 1"); r.Error != nil {
		t.Fatalf("reply 1 failed: %v", r.Error)
	}
	sendSh(2, "echo ok > marker")
	if r := waitRPCReply(t, c, replies, "echo ok > marker reply 2"); r.Error != nil {
		t.Fatalf("reply 2 failed: %v", r.Error)
	}
	if err := os.WriteFile(filepath.Join(root, "marker"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendSh(3, "echo ok > marker")
	if r := waitRPCReply(t, c, replies, "echo ok > marker reply 3"); r.Error != nil {
		t.Fatalf("reply 3 failed: %v", r.Error)
	}

	// 2. Data argument modification must not invalidate approval.
	dataFile := filepath.Join(root, "data.txt")
	if err := os.WriteFile(dataFile, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendSh(4, "cat data.txt")
	ev = waitPermEvent(t, c, "cat data.txt first")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "cat data.txt reply 1"); r.Error != nil {
		t.Fatalf("cat reply 1 failed: %v", r.Error)
	}
	if err := os.WriteFile(dataFile, []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendSh(5, "cat data.txt")
	if r := waitRPCReply(t, c, replies, "cat data.txt reply 2"); r.Error != nil {
		t.Fatalf("cat reply 2 failed: %v", r.Error)
	}

	// 3. Executed script with redirect: changing redirect target must NOT prompt,
	//    changing the executed script MUST prompt.
	scriptPath := filepath.Join(root, "run.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho s1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sendSh(6, "./run.sh > out.txt")
	ev = waitPermEvent(t, c, "run.sh > out.txt first")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "run.sh reply 1"); r.Error != nil {
		t.Fatalf("run.sh reply 1 failed: %v", r.Error)
	}
	if err := os.WriteFile(filepath.Join(root, "out.txt"), []byte("different output\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendSh(7, "./run.sh > out.txt")
	if r := waitRPCReply(t, c, replies, "run.sh reply 2"); r.Error != nil {
		t.Fatalf("run.sh reply 2 failed: %v", r.Error)
	}
	tmpScript := scriptPath + ".tmp"
	if err := os.WriteFile(tmpScript, []byte("#!/bin/sh\necho s2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpScript, scriptPath); err != nil {
		t.Fatal(err)
	}
	sendSh(8, "./run.sh > out.txt")
	ev = waitPermEvent(t, c, "run.sh modified")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "run.sh modified reject"); r.Error == nil {
		t.Fatal("expected rejection when executed script changed")
	}
}

// Follow-up #3: sensitive write check must resolve symlinks (including for
// nonexistent targets) and match .git, .githooks, .github, .husky at any depth.
func TestSensitiveWriteResolvesSymlinksAndNestedSegments(t *testing.T) {
	realRoot := t.TempDir()
	symParent := t.TempDir()
	symRoot := filepath.Join(symParent, "workspace")
	if err := os.Symlink(realRoot, symRoot); err != nil {
		t.Fatal(err)
	}

	// Create real sensitive dirs and symlinks pointing into them (target files do NOT exist yet).
	for _, d := range []string{".git/hooks", "sub/.husky"} {
		if err := os.MkdirAll(filepath.Join(realRoot, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(realRoot, ".git/hooks"), filepath.Join(realRoot, "link_hooks")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realRoot, ".git"), filepath.Join(realRoot, "link_git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realRoot, "sub/.husky"), filepath.Join(realRoot, "link_husky")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		root string
		path string
	}{
		{"nested .git", realRoot, "sub/.git/hooks/pre-commit"},
		{"nested .githooks", realRoot, "a/b/.githooks/commit-msg"},
		{"nested .github", realRoot, "packages/web/.github/CODEOWNERS"},
		{"nested .husky", realRoot, "apps/cli/.husky/pre-commit"},
		{"symlink to .git/hooks nonexistent", realRoot, "link_hooks/new-hook"},
		{"symlink to .git nonexistent dir", realRoot, "link_git/newdir/payload"},
		{"symlink to nested .husky nonexistent", realRoot, "link_husky/pre-push"},
		{"symlinked root .git", symRoot, ".git/hooks/pre-commit"},
		{"symlinked root link_hooks", symRoot, "link_hooks/new-hook"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, replies, cleanup := startPipeHarness(t, tc.root)
			defer cleanup()

			params, _ := json.Marshal(FSWriteParams{Path: tc.path, Content: "#!/bin/sh\necho pwn\n"})
			rawID, _ := json.Marshal(1)
			go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "fs/write_text_file", Params: params})

			ev := waitPermEvent(t, c, tc.path)
			ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
			r := waitRPCReply(t, c, replies, "reject "+tc.path)
			if r.Error == nil {
				t.Fatalf("expected rejection error for %q", tc.path)
			}
			if _, err := os.Stat(filepath.Join(tc.root, tc.path)); err == nil {
				t.Fatalf("rejected sensitive write must not create %q", tc.path)
			}
		})
	}
}

// Audit #10: session approval for a script is invalidated when the script is rewritten.
func TestSessionApprovalInvalidatedWhenScriptChanges(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "x.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho v1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	send := func(id int) {
		params, _ := json.Marshal(TerminalCreateParams{
			Command: "sh",
			Args:    []string{"-c", "./x.sh"},
			CWD:     root,
		})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	send(1)
	ev := waitPermEvent(t, c, "script v1")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "reply v1"); r.Error != nil {
		t.Fatalf("v1 failed: %v", r.Error)
	}

	// Unchanged script runs without prompting.
	send(2)
	if r := waitRPCReply(t, c, replies, "reply v1 repeat"); r.Error != nil {
		t.Fatalf("v1 repeat failed: %v", r.Error)
	}

	// Rewrite script atomically (matches fs/write_text_file and avoids ETXTBSY while
	// the prior invocation is still exiting) -> must re-prompt.
	tmpScript := script + ".tmp"
	if err := os.WriteFile(tmpScript, []byte("#!/bin/sh\necho v2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpScript, script); err != nil {
		t.Fatal(err)
	}
	send(3)
	ev = waitPermEvent(t, c, "script v2")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "reply v2"); r.Error == nil {
		t.Fatal("expected rejection after script changed")
	}
}

// When the agent writes any file, all "allow for session" terminal approvals must be cleared.
func TestFileWriteClearsTerminalSessionApprovals(t *testing.T) {
	root := t.TempDir()
	c, replies, cleanup := startPipeHarness(t, root)
	defer cleanup()

	sendCreate := func(id int, cmd string, args ...string) {
		params, _ := json.Marshal(TerminalCreateParams{Command: cmd, Args: args, CWD: root})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	// Approve two distinct commands for the session.
	sendCreate(1, "echo", "one")
	ev := waitPermEvent(t, c, "approve echo one")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "reply echo one"); r.Error != nil {
		t.Fatalf("echo one failed: %v", r.Error)
	}

	sendCreate(2, "echo", "two")
	ev = waitPermEvent(t, c, "approve echo two")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitRPCReply(t, c, replies, "reply echo two"); r.Error != nil {
		t.Fatalf("echo two failed: %v", r.Error)
	}

	// Both skip prompts before any file write.
	sendCreate(3, "echo", "one")
	if r := waitRPCReply(t, c, replies, "repeat echo one"); r.Error != nil {
		t.Fatalf("repeat echo one failed: %v", r.Error)
	}
	sendCreate(4, "echo", "two")
	if r := waitRPCReply(t, c, replies, "repeat echo two"); r.Error != nil {
		t.Fatalf("repeat echo two failed: %v", r.Error)
	}

	// Agent writes an unrelated file.
	writeParams, _ := json.Marshal(FSWriteParams{Path: "notes.txt", Content: "updated\n"})
	rawID, _ := json.Marshal(5)
	go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "fs/write_text_file", Params: writeParams})
	if r := waitRPCReply(t, c, replies, "fs/write_text_file"); r.Error != nil {
		t.Fatalf("write failed: %v", r.Error)
	}

	// Both previously approved commands MUST prompt again.
	sendCreate(6, "echo", "one")
	ev = waitPermEvent(t, c, "echo one after write")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "reject echo one after write"); r.Error == nil {
		t.Fatal("expected echo one to require re-approval after file write")
	}

	sendCreate(7, "echo", "two")
	ev = waitPermEvent(t, c, "echo two after write")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitRPCReply(t, c, replies, "reject echo two after write"); r.Error == nil {
		t.Fatal("expected echo two to require re-approval after file write")
	}
}

// Audit #12: concurrent config option updates and mode/model/thought mutations are race-free.
func TestConcurrentConfigUpdatesRaceFree(t *testing.T) {
	c := NewClient(t.TempDir(), "race-test", "", "")
	defer c.Stop()

	opts := []ConfigOption{
		{ID: "model", Category: "model", CurrentValue: json.RawMessage(`"m1"`), Options: json.RawMessage(`[{"value":"m1","name":"M1"},{"value":"m2","name":"M2"}]`)},
		{ID: "mode", Category: "mode", CurrentValue: json.RawMessage(`"code"`), Options: json.RawMessage(`[{"value":"code","name":"Code"}]`)},
		{ID: "thought_level", Category: "thought_level", CurrentValue: json.RawMessage(`"low"`), Options: json.RawMessage(`[{"value":"low","name":"Low"}]`)},
	}

	var wg sync.WaitGroup
	// Drain events concurrently so applyConfigOptions never blocks.
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-c.Events:
			case <-done:
				return
			}
		}
	}()

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				c.applyConfigOptions(opts)
				raw, _ := json.Marshal(map[string]any{
					"sessionUpdate": "current_mode_update",
					"currentModeId": "code",
				})
				c.handleSessionUpdate(raw)
				_ = c.CloseSession(context.Background())
				_, _ = c.ForkSession(context.Background(), "")
				_ = id
			}
		}(i)
	}
	wg.Wait()
	close(done)
}
