package acp

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestClassifyCommandNoFalseSafe(t *testing.T) {
	cases := []struct {
		cmd  string
		args []string
		want DangerLevel
	}{
		{"sh", []string{"-c", "echo hi && git push"}, DangerCaution},
		{"sh", []string{"-c", "find . -delete"}, DangerHigh},
		{"sh", []string{"-c", `find . "-delete"`}, DangerHigh},
		{"sh", []string{"-c", "env python3 evil.py"}, DangerCaution},
		{"sh", []string{"-c", "cat a > ~/.bashrc"}, DangerCaution},
		{"sh", []string{"-c", "ls; rm -rf /"}, DangerHigh},
		{"sh", []string{"-c", "echo $(whoami)"}, DangerCaution},
		{"sh", []string{"-c", "ls | grep go"}, DangerCaution},
		{"sh", []string{"-c", "echo `id`"}, DangerCaution},
		{"sh", []string{"-c", "echo hi || true"}, DangerCaution},
		{"sh", []string{"-c", "ls & reboot"}, DangerHigh},
		{"sh", []string{"-c", "sort -o out.txt in.txt"}, DangerCaution},
		{"sh", []string{"-c", "find . -exec sh -c id \\;"}, DangerHigh},
		{"rg", []string{"--pre", "./evil.sh", "x"}, DangerHigh},
		{"git", []string{"branch", "-D", "main"}, DangerHigh},
		{"git", []string{"diff", "--output=/tmp/x"}, DangerCaution},
		{"./ls", nil, DangerHigh},
		{"find", []string{".", "-name", "*.go"}, DangerCaution},
		{"sort", []string{"in.txt"}, DangerCaution},
		{"ls", []string{"-la"}, DangerCaution},
		{"git", []string{"status"}, DangerCaution},
	}
	for _, tc := range cases {
		got, reason := ClassifyCommand(tc.cmd, tc.args)
		if got == "safe" {
			t.Errorf("ClassifyCommand(%q, %v) must never return safe (reason=%q)", tc.cmd, tc.args, reason)
		}
		if got != tc.want {
			t.Errorf("ClassifyCommand(%q, %v) = %q (%s), want %q", tc.cmd, tc.args, got, reason, tc.want)
		}
	}
}

func TestTerminalAllowForSessionScopedToExactCommand(t *testing.T) {
	root := t.TempDir()
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	defer clientR.Close()
	defer serverW.Close()
	defer serverR.Close()
	defer clientW.Close()

	c := NewPipeClient(root, "scoped-policy", clientR, clientW)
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
					t.Fatalf("unexpected EventPermission while waiting for %s: %+v", label, ev.ToolCall)
				}
			case r := <-replies:
				return r
			case <-deadline:
				t.Fatalf("timeout waiting for %s", label)
			}
		}
	}

	sendCreate := func(id int, args ...string) {
		params, _ := json.Marshal(TerminalCreateParams{
			Command: "sh",
			Args:    args,
			CWD:     root,
		})
		rawID, _ := json.Marshal(id)
		go c.handleIncoming(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: "terminal/create", Params: params})
	}

	// 1. Allow "echo ok" for session; verify dialog does NOT offer allow_always.
	sendCreate(1, "-c", "echo ok")
	ev := waitPerm("prompt 1")
	for _, opt := range ev.PermOpts {
		if opt.OptionID == "allow_always" || opt.Kind == "allow_always" {
			t.Fatalf("terminal/create dialog must not offer global allow_always: %+v", ev.PermOpts)
		}
	}
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	if r := waitReply("reply 1"); r.Error != nil {
		t.Fatalf("expected reply 1 success, got %v", r.Error)
	}

	// 2. Exact same command runs without prompting (non-permission events like EventTerminal are drained).
	sendCreate(2, "-c", "echo ok")
	if r := waitReply("reply 2"); r.Error != nil {
		t.Fatalf("expected reply 2 success, got %v", r.Error)
	}

	// 3. Different command MUST STILL prompt!
	sendCreate(3, "-c", "echo different")
	ev = waitPerm("prompt 3")
	if cmdStr, _ := ev.ToolCall.RawInput["command"].(string); !strings.Contains(cmdStr, "echo different") {
		t.Fatalf("unexpected command in prompt: %v", ev.ToolCall.RawInput)
	}
	ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	if r := waitReply("reply 3"); r.Error == nil {
		t.Fatal("expected rejection error for reply 3")
	}
	c.Stop()
}
