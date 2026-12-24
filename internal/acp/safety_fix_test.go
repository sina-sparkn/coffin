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
		cmd     string
		args    []string
		notSafe bool
		want    DangerLevel
	}{
		{"sh", []string{"-c", "echo hi && git push"}, true, DangerCaution},
		{"sh", []string{"-c", "find . -delete"}, true, DangerHigh},
		{"sh", []string{"-c", "env python3 evil.py"}, true, DangerCaution},
		{"sh", []string{"-c", "cat a > ~/.bashrc"}, true, DangerCaution},
		{"sh", []string{"-c", "ls; rm -rf /"}, true, DangerHigh},
		{"sh", []string{"-c", "echo $(whoami)"}, true, DangerCaution},
		{"sh", []string{"-c", "ls | grep go"}, true, DangerCaution},
		{"sh", []string{"-c", "echo `id`"}, true, DangerCaution},
		{"sh", []string{"-c", "echo hi || true"}, true, DangerCaution},
		{"sh", []string{"-c", "sort -o out.txt in.txt"}, true, DangerCaution},
		{"sh", []string{"-c", "find . -exec sh -c id \\;"}, true, DangerHigh},
		{"find", []string{".", "-name", "*.go"}, false, DangerSafe},
		{"sort", []string{"in.txt"}, false, DangerSafe},
		{"ls", []string{"-la"}, false, DangerSafe},
		{"git", []string{"status"}, false, DangerSafe},
	}
	for _, tc := range cases {
		got, reason := ClassifyCommand(tc.cmd, tc.args)
		if tc.notSafe && got == DangerSafe {
			t.Errorf("ClassifyCommand(%q, %v) falsely labelled safe (reason=%q)", tc.cmd, tc.args, reason)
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
	select {
	case ev := <-c.Events:
		if ev.Kind != EventPermission {
			t.Fatalf("expected EventPermission, got %v", ev.Kind)
		}
		for _, opt := range ev.PermOpts {
			if opt.OptionID == "allow_always" || opt.Kind == "allow_always" {
				t.Fatalf("terminal/create dialog must not offer global allow_always: %+v", ev.PermOpts)
			}
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "allow_session"}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for prompt 1")
	}
	if r := <-replies; r.Error != nil {
		t.Fatalf("expected reply 1 success, got %v", r.Error)
	}

	// 2. Exact same command runs without prompting.
	sendCreate(2, "-c", "echo ok")
	select {
	case ev := <-c.Events:
		if ev.Kind == EventPermission {
			t.Fatal("did not expect prompt for exact same allowed command")
		}
	case r := <-replies:
		if r.Error != nil {
			t.Fatalf("expected reply 2 success, got %v", r.Error)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for reply 2")
	}

	// 3. Different command MUST STILL prompt!
	sendCreate(3, "-c", "echo different")
	select {
	case ev := <-c.Events:
		if ev.Kind != EventPermission {
			t.Fatalf("expected EventPermission for different command, got %v", ev.Kind)
		}
		if cmdStr, _ := ev.ToolCall.RawInput["command"].(string); !strings.Contains(cmdStr, "echo different") {
			t.Fatalf("unexpected command in prompt: %v", ev.ToolCall.RawInput)
		}
		ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "reject_once"}
	case <-time.After(2 * time.Second):
		t.Fatal("different command was silently permitted by session allow")
	}
	if r := <-replies; r.Error == nil {
		t.Fatal("expected rejection error for reply 3")
	}
	c.Stop()
}
