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

	waitPerm := func(label string) Event {
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventPermission {
					return ev
				}
			case <-deadline:
				t.Fatalf("timeout waiting for %s", label)
			}
		}
	}
	waitReply := func(label string) rpcMessage {
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventPermission {
					t.Fatalf("unexpected EventPermission while waiting for %s", label)
				}
			case r := <-replies:
				return r
			case <-deadline:
				t.Fatalf("timeout waiting for %s", label)
			}
		}
	}

	// 1. Default policy (ask): must emit EventPermission with exact command & cwd; reject blocks execution.
	sendCreate(1, "-c", "touch "+marker)
	ev := waitPerm("prompt 1")
	if gotCmd, _ := ev.ToolCall.RawInput["command"].(string); !strings.Contains(gotCmd, "touch "+marker) {
		t.Fatalf("expected exact command in RawInput, got %v", ev.ToolCall.RawInput)
	}
	if gotCWD, _ := ev.ToolCall.RawInput["cwd"].(string); gotCWD != root {
		t.Fatalf("expected exact cwd %q in RawInput, got %q", root, gotCWD)
	}
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitReply("reply 1"); r.Error == nil {
		t.Fatalf("expected RPC error when terminal/create rejected, got %+v", r)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("rejected terminal command must not execute")
	}

	// 2. allow_session: runs command AND skips prompt ONLY for the exact same command & cwd.
	sendCreate(2, "-c", "echo ok > "+marker)
	ev = waitPerm("prompt 2")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitReply("reply 2"); r.Error != nil {
		t.Fatalf("expected success after allow_session, got %v", r.Error)
	}

	// Exact same command must NOT prompt again in this session.
	sendCreate(3, "-c", "echo ok > "+marker)
	if r := waitReply("reply 3"); r.Error != nil {
		t.Fatalf("expected success on 3rd create, got %v", r.Error)
	}

	// Different command MUST still prompt.
	sendCreate(4, "-c", "true")
	ev = waitPerm("prompt 4")
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_once"}
	if r := waitReply("reply 4"); r.Error != nil {
		t.Fatalf("expected success after allow_once, got %v", r.Error)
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
