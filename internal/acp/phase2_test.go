package acp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPhase2TerminalCreatePolicy(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "ran.txt")

	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	defer clientR.Close()
	defer serverW.Close()
	defer serverR.Close()
	defer clientW.Close()

	c := NewPipeClient(root, "term-policy", clientR, clientW)
	var alwaysCalled bool
	c.OnTerminalPolicyAlways = func() { alwaysCalled = true }

	replies := make(chan rpcMessage, 8)
	go func() {
		sc := bufio.NewScanner(serverR)
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) == nil {
				replies <- msg
			}
		}
	}()

	sendCreate := func(id int, args ...string) {
		params, _ := json.Marshal(TerminalCreateParams{
			Command: "sh",
			Args:    args,
			CWD:     root,
		})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	// 1. Default policy (ask): must emit EventPermission with exact command & cwd; reject blocks execution.
	sendCreate(1, "-c", "touch "+marker)
	select {
	case ev := <-c.Events:
		if ev.Kind != EventPermission {
			t.Fatalf("expected EventPermission for terminal/create, got %v", ev.Kind)
		}
		if gotCmd, _ := ev.ToolCall.RawInput["command"].(string); !strings.Contains(gotCmd, "touch "+marker) {
			t.Fatalf("expected exact command in RawInput, got %v", ev.ToolCall.RawInput)
		}
		if gotCWD, _ := ev.ToolCall.RawInput["cwd"].(string); gotCWD != root {
			t.Fatalf("expected exact cwd %q in RawInput, got %q", root, gotCWD)
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	case <-time.After(2 * time.Second):
		t.Fatal("expected confirmation prompt for terminal/create under default ask policy")
	}
	select {
	case r := <-replies:
		if r.Error == nil {
			t.Fatalf("expected RPC error when terminal/create rejected, got %+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for rejection reply")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("rejected terminal command must not execute")
	}

	// 2. allow_session: runs command AND skips prompt on subsequent create.
	sendCreate(2, "-c", "echo ok > "+marker)
	select {
	case ev := <-c.Events:
		if ev.Kind != EventPermission {
			t.Fatalf("expected EventPermission, got %v", ev.Kind)
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	case <-time.After(2 * time.Second):
		t.Fatal("expected confirmation prompt")
	}
	select {
	case r := <-replies:
		if r.Error != nil {
			t.Fatalf("expected success after allow_session, got %v", r.Error)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for reply 2")
	}

	// Third command must NOT prompt again in this session.
	sendCreate(3, "-c", "true")
	select {
	case ev := <-c.Events:
		if ev.Kind == EventPermission {
			t.Fatal("did not expect prompt after allow_session")
		}
	case r := <-replies:
		if r.Error != nil {
			t.Fatalf("expected success on 3rd create, got %v", r.Error)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for reply 3")
	}

	// 3. Reset to ask and verify allow_always calls OnTerminalPolicyAlways.
	c.SetTerminalPolicy("ask")
	sendCreate(4, "-c", "true")
	select {
	case ev := <-c.Events:
		if ev.Kind != EventPermission {
			t.Fatalf("expected EventPermission, got %v", ev.Kind)
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_always"}
	case <-time.After(2 * time.Second):
		t.Fatal("expected confirmation prompt for 4th create")
	}
	select {
	case r := <-replies:
		if r.Error != nil {
			t.Fatalf("expected success after allow_always, got %v", r.Error)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for reply 4")
	}
	if !alwaysCalled {
		t.Fatal("expected OnTerminalPolicyAlways callback to be invoked")
	}
	c.Stop()
}

func TestPhase2StopEscalatesToSIGKILLBeforeReturning(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	// Spawn a shell + background child that both ignore SIGTERM.
	cmd := "trap '' TERM; (trap '' TERM; echo $$ > " + pidFile + "; sleep 60) & wait"
	c := NewClient(dir, "stubborn", cmd, "")
	c.HandshakeTimeout = 10 * time.Second
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var childPID int
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n > 0 {
				childPID = n
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPID == 0 {
		c.Stop()
		t.Fatal("child process did not write PID file")
	}

	c.Stop()

	// By the time Stop() returns, the SIGTERM-ignoring child must already be dead.
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(childPID, 0); err == nil {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("expected child PID %d to be killed before Stop() returned", childPID)
	}
}
