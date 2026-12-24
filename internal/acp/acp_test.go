package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtractPaths(t *testing.T) {
	prompt := `check @main.go and @"dir/my file.go" ignore email@example.com and @dir/ and @main.go`
	got := ExtractPaths(prompt)
	want := []string{"main.go", "dir/my file.go"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d]=%q, want %q", i, got[i], want[i])
		}
	}
}

func TestResolveWithinRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "escape.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	if _, err := ResolveWithinRoot(root, "../secret.txt"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := ResolveWithinRoot(root, secret); err == nil {
		t.Fatal("expected outside absolute path error")
	}
	if _, err := ResolveWithinRoot(root, "escape.txt"); err == nil {
		t.Fatal("expected symlink escape error")
	}
	okPath, err := ResolveWithinRoot(root, "sub/newfile.go")
	if err != nil {
		t.Fatalf("expected valid path inside root, got %v", err)
	}
	if !strings.HasPrefix(okPath, root) {
		t.Fatalf("resolved path %q not under %q", okPath, root)
	}
}

func TestBuildPrompt(t *testing.T) {
	root := t.TempDir()
	txtFile := filepath.Join(root, "hello.txt")
	_ = os.WriteFile(txtFile, []byte("hi coffin"), 0o644)
	binFile := filepath.Join(root, "data.bin")
	_ = os.WriteFile(binFile, []byte{0x00, 0x01, 0xff}, 0o644)

	blocks := BuildPrompt(root, "read @hello.txt and @data.bin and @../etc/passwd")
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks (text + 2 safe resources), got %d: %+v", len(blocks), blocks)
	}
	if blocks[1].Resource == nil || blocks[1].Resource.Text != "hi coffin" {
		t.Fatalf("unexpected text resource: %+v", blocks[1])
	}
	if blocks[2].Resource == nil || blocks[2].Resource.Blob == "" {
		t.Fatalf("expected base64 blob for binary file: %+v", blocks[2])
	}
}

func TestClientHandshakeUpdatesFSAndPermission(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("line1\nline2\nline3\n"), 0o644)

	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(root, "fake-agent", clientR, clientW)

	// Fake ACP agent server goroutine.
	go func() {
		defer serverW.Close()
		sc := bufio.NewScanner(serverR)
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = serverW.Write(append(b, '\n'))
		}
		for sc.Scan() {
			var msg rpcMessage
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result": map[string]any{
						"protocolVersion":   1,
						"agentCapabilities": map[string]any{"loadSession": true},
					},
				})
			case "session/new":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result": map[string]any{
						"sessionId": "sess-42",
						"modes": map[string]any{
							"currentModeId":  "code",
							"availableModes": []map[string]any{{"id": "code", "name": "Code"}},
						},
					},
				})
			case "session/prompt":
				// Stream text chunk, tool call + update, permission request, and FS read.
				send(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "sess-42",
						"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "hello "}},
					},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "sess-42",
						"update":    map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "tc-1", "status": "completed", "title": "Read a.txt"},
					},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      99,
					"method":  "fs/read_text_file",
					"params":  map[string]any{"sessionId": "sess-42", "path": "a.txt", "line": 2, "limit": 1},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      100,
					"method":  "session/request_permission",
					"params": map[string]any{
						"sessionId": "sess-42",
						"toolCall":  map[string]any{"toolCallId": "tc-2", "title": "Edit", "kind": "edit"},
						"options":   []map[string]any{{"optionId": "ok", "name": "Allow", "kind": "allow_once"}},
					},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result":  map[string]any{"stopReason": "end_turn"},
				})
			}
			// Verify fs/read_text_file reply from client.
			if string(msg.ID) == "99" {
				if !strings.Contains(string(msg.Result), "line2") {
					t.Errorf("unexpected fs/read_text_file result: %s", string(msg.Result))
				}
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	// Wait for EventReady.
	waitFor := func(want EventKind) Event {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Kind == want {
					return ev
				}
				if ev.Kind == EventPermission && want != EventPermission {
					ev.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "ok"}
				}
			case <-timeout:
				t.Fatalf("timed out waiting for event %d", want)
			}
		}
	}

	ready := waitFor(EventReady)
	if ready.SessionID != "sess-42" {
		t.Fatalf("unexpected session id: %q", ready.SessionID)
	}

	done := make(chan error, 1)
	go func() {
		_, err := c.SendPrompt(context.Background(), "go")
		done <- err
	}()

	tc := waitFor(EventToolCallUpdate)
	if tc.ToolCall.Title != "Read a.txt" || tc.ToolCall.Status != "completed" {
		t.Fatalf("unexpected merged tool call: %+v", tc.ToolCall)
	}
	perm := waitFor(EventPermission)
	perm.PermReply <- RequestPermissionOutcome{Outcome: "selected", OptionID: "ok"}

	if err := <-done; err != nil {
		t.Fatalf("SendPrompt failed: %v", err)
	}
}

func TestReplayLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "wire.log")
	content := strings.Join([]string{
		`[client] {"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`[agent] {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"replayed"}}}}`,
	}, "\n")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := ReplayLog(p, func(ev Event) { got += ev.Text }); err != nil {
		t.Fatal(err)
	}
	if got != "replayed" {
		t.Fatalf("got %q, want %q", got, "replayed")
	}
}

func TestOrderedStreamingUpdates(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(t.TempDir(), "order-test", clientR, clientW)

	const count = 60
	go func() {
		defer serverW.Close()
		sc := bufio.NewScanner(serverR)
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = serverW.Write(append(b, '\n'))
		}
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"protocolVersion": 1}})
			case "session/new":
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "s"}})
			case "session/prompt":
				for i := 0; i < count; i++ {
					send(map[string]any{
						"jsonrpc": "2.0",
						"method":  "session/update",
						"params": map[string]any{
							"sessionId": "s",
							"update": map[string]any{
								"sessionUpdate": "agent_message_chunk",
								"content":       map[string]any{"type": "text", "text": fmt.Sprintf("%d,", i)},
							},
						},
					})
				}
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"stopReason": "end_turn"}})
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventReady {
				goto ready
			}
		case <-timeout:
			t.Fatal("timeout waiting for EventReady")
		}
	}
ready:
	go func() { _, _ = c.SendPrompt(context.Background(), "stream") }()

	var got strings.Builder
	chunks := 0
	for chunks < count {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventAgentChunk {
				got.WriteString(ev.Text)
				chunks++
			}
		case <-timeout:
			t.Fatalf("timeout after %d chunks", chunks)
		}
	}
	var want strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&want, "%d,", i)
	}
	if got.String() != want.String() {
		t.Fatalf("chunks arrived out of order:\ngot:  %s\nwant: %s", got.String(), want.String())
	}
}

func TestMergeToolCallPreservesContentOnEmptySlice(t *testing.T) {
	c := NewClient(t.TempDir(), "test", "", "")
	old := "a"
	c.mergeToolCall(ToolCall{
		ToolCallID: "t1",
		Title:      "Edit file",
		Status:     "in_progress",
		Content:    []ToolCallContent{{Type: "diff", Path: "a.go", OldText: &old, NewText: "b"}},
	})
	merged := c.mergeToolCall(ToolCall{
		ToolCallID: "t1",
		Status:     "completed",
		Content:    []ToolCallContent{}, // non-nil empty slice must not wipe diff
	})
	if merged.Status != "completed" || len(merged.Content) != 1 || merged.Content[0].NewText != "b" {
		t.Fatalf("mergeToolCall wiped content: %+v", merged)
	}
}

func TestStderrFloodDoesNotDeadlock(t *testing.T) {
	// Write 200 KB to stderr before sending initialize response on stdout.
	script := `head -c 204800 /dev/zero | tr '\0' 'E' >&2; read line; echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}'; read line; echo '{"jsonrpc":"2.0","id":2,"result":{"sessionId":"ok"}}'; sleep 0.2`
	c := NewClient(t.TempDir(), "noisy", script, "")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventReady && ev.SessionID == "ok" {
				return
			}
			if ev.Kind == EventError || ev.Kind == EventExit {
				t.Fatalf("unexpected event before ready: %+v", ev)
			}
		case <-timeout:
			t.Fatal("deadlocked on stderr flood")
		}
	}
}

func TestTerminalLifecycle(t *testing.T) {
	c := NewClient(t.TempDir(), "term-test", "", "")
	defer c.Stop()

	id, err := c.terminalCreate(TerminalCreateParams{Command: "sh", Args: []string{"-c", "echo coffin-term"}})
	if err != nil {
		t.Fatalf("terminalCreate: %v", err)
	}
	status, err := c.terminalWait(id)
	if err != nil {
		t.Fatalf("terminalWait: %v", err)
	}
	if status.ExitCode == nil || *status.ExitCode != 0 {
		t.Fatalf("unexpected exit status: %+v", status)
	}
	out, err := c.terminalOutput(id)
	if err != nil {
		t.Fatalf("terminalOutput: %v", err)
	}
	if !strings.Contains(out.Output, "coffin-term") {
		t.Fatalf("unexpected terminal output: %q", out.Output)
	}
	c.terminalRelease(id)
	if _, err := c.terminalOutput(id); err == nil {
		t.Fatal("expected error after terminalRelease")
	}
}

func TestModelStateAndConfigOptionsParsing(t *testing.T) {
	ev, ok := ParseSessionUpdate(json.RawMessage(`{"sessionUpdate":"current_model_update","currentModelId":"claude-sonnet-4"}`))
	if !ok || ev.Kind != EventModel || ev.ModelID != "claude-sonnet-4" {
		t.Fatalf("unexpected current_model_update event: ok=%v ev=%+v", ok, ev)
	}

	ev, ok = ParseSessionUpdate(json.RawMessage(`{
		"sessionUpdate":"config_option_update",
		"configOptions":[
			{"id":"model","category":"model","type":"select","currentValue":"gemini-2.5-pro","options":[
				{"value":"gemini-2.5-pro","name":"Gemini 2.5 Pro"},
				{"value":"gemini-2.5-flash","name":"Gemini 2.5 Flash"}
			]}
		]
	}`))
	if !ok || ev.Kind != EventModels || ev.ModelID != "gemini-2.5-pro" || ev.ConfigID != "model" {
		t.Fatalf("unexpected config_option_update event: ok=%v ev=%+v", ok, ev)
	}
	if got := ev.Models.ModelDisplayName("gemini-2.5-pro"); got != "Gemini 2.5 Pro" {
		t.Fatalf("expected human-readable model name, got %q", got)
	}
	if got := ev.Models.ModelDisplayName("unknown-id"); got != "unknown-id" {
		t.Fatalf("expected fallback to model id, got %q", got)
	}

	// Grouped options + boolean config option must decode without error.
	var resp NewSessionResponse
	raw := []byte(`{
		"sessionId": "s-grp",
		"configOptions": [
			{"id":"thinking","type":"boolean","currentValue":true},
			{"id":"mode","category":"mode","type":"select","currentValue":"code","options":[
				{"value":"code","name":"Code"},{"value":"plan","name":"Plan"}
			]},
			{"id":"model","category":"model","type":"select","currentValue":"opus-4","options":[
				{"group":"anthropic","name":"Anthropic","options":[
					{"value":"opus-4","name":"Claude Opus 4"},
					{"value":"sonnet-4","name":"Claude Sonnet 4"}
				]}
			]}
		]
	}`)
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("failed to decode mixed boolean+grouped configOptions: %v", err)
	}
	ms, mCfg := modelStateFromConfigOptions(resp.ConfigOptions)
	if ms == nil || mCfg != "model" || len(ms.AvailableModels) != 2 || ms.ModelDisplayName("opus-4") != "Claude Opus 4" {
		t.Fatalf("unexpected grouped model state: ms=%+v cfg=%q", ms, mCfg)
	}
	modes, modeCfg := modeStateFromConfigOptions(resp.ConfigOptions)
	if modes == nil || modeCfg != "mode" || len(modes.AvailableModes) != 2 || modes.CurrentModeID != "code" {
		t.Fatalf("unexpected configOptions mode state: modes=%+v cfg=%q", modes, modeCfg)
	}
}
