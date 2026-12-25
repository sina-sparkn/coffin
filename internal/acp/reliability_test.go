package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadTextFileSizeCap(t *testing.T) {
	root := t.TempDir()
	big := filepath.Join(root, "big.txt")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxReadFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	c := NewClient(root, "cap-test", "", "")
	if _, err := c.readTextFile(FSReadParams{Path: "big.txt"}); err == nil {
		t.Fatal("expected size limit error for oversized file")
	}

	// Even if a reader produces more bytes than an initial stat reported, readBounded stops at limit+1.
	over := strings.NewReader(strings.Repeat("x", 11))
	if _, err := readBounded(over, 10, "growing.txt"); err == nil {
		t.Fatal("expected readBounded error when stream exceeds limit")
	}
	exact := strings.NewReader(strings.Repeat("x", 10))
	got, err := readBounded(exact, 10, "exact.txt")
	if err != nil || len(got) != 10 {
		t.Fatalf("expected exact-limit read to succeed, got len=%d err=%v", len(got), err)
	}
}

func TestWriteTextFileAtomicAndPermissions(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "script.sh")
	if err := os.WriteFile(target, []byte("old"), 0o751); err != nil {
		t.Fatal(err)
	}
	c := NewClient(root, "atomic-test", "", "")
	if err := c.writeTextFile(FSWriteParams{Path: "script.sh", Content: "new content"}); err != nil {
		t.Fatalf("writeTextFile: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new content" {
		t.Fatalf("got %q, want %q", string(data), "new content")
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o751 {
		t.Fatalf("expected permissions 0751 preserved, got %o", info.Mode().Perm())
	}
	// Ensure no leftover temp files.
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("expected no leftover temp files, got %v", entries)
	}
}

func TestHandshakeTimeoutStopsSubprocess(t *testing.T) {
	c := NewClient(t.TempDir(), "silent-agent", "sleep 30", "")
	c.HandshakeTimeout = 150 * time.Millisecond
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	timeout := time.After(3 * time.Second)
	sawError := false
	for {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventError && ev.Err != nil && strings.Contains(ev.Err.Error(), "timed out") {
				sawError = true
			}
			if ev.Kind == EventExit {
				if !sawError {
					t.Fatal("expected timeout EventError before exit")
				}
				return
			}
		case <-timeout:
			t.Fatal("handshake timeout did not stop hanging agent")
		}
	}
}

func TestMalformedJSONDoesNotCrashReader(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(t.TempDir(), "malformed-test", clientR, clientW)

	go func() {
		defer serverW.Close()
		sc := bufio.NewScanner(serverR)
		send := func(line string) { _, _ = serverW.Write([]byte(line + "\n")) }
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				send(`{not valid json`)
				send(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"protocolVersion":1}}`)
			case "session/new":
				send(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"sessionId":"ok-1"}}`)
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	select {
	case ev := <-c.Events:
		if ev.Kind != EventReady || ev.SessionID != "ok-1" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for EventReady after malformed line")
	}
}

func TestLogDisabledViaEnv(t *testing.T) {
	t.Setenv("COFFIN_LOG", "off")
	c := NewClient(t.TempDir(), "nolog", "", "")
	if err := c.openLog(); err != nil {
		t.Fatalf("openLog: %v", err)
	}
	if c.logFile != nil {
		t.Fatal("expected logFile to remain nil when COFFIN_LOG=off")
	}
	status, _, err := CheckLogWritable()
	if err != nil || status != "disabled" {
		t.Fatalf("expected disabled log check, got status=%q err=%v", status, err)
	}
}

func TestCheckLogWritable(t *testing.T) {
	t.Setenv("COFFIN_LOG", "")
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	status, _, err := CheckLogWritable()
	if err != nil || status != "disabled" {
		t.Fatalf("expected opt-in disabled log when COFFIN_LOG is unset, got status=%q err=%v", status, err)
	}

	t.Setenv("COFFIN_LOG", "on")
	status, target, err := CheckLogWritable()
	if err != nil || status != "writable" || target == "" {
		t.Fatalf("expected writable log dir when COFFIN_LOG=on, got status=%q target=%q err=%v", status, target, err)
	}
	// Non-destructive check must not create nonexistent log directory.
	if _, statErr := os.Stat(filepath.Join(stateDir, "coffin", "logs")); statErr == nil {
		t.Fatal("expected CheckLogWritable not to create nonexistent log directory")
	}

	// Point COFFIN_LOG at a directory instead of a file.
	logDir := t.TempDir()
	t.Setenv("COFFIN_LOG", logDir)
	status, _, err = CheckLogWritable()
	if err == nil || status != "error" {
		t.Fatalf("expected error when COFFIN_LOG is a directory, got status=%q err=%v", status, err)
	}

	// Point COFFIN_LOG inside a regular file so directory lookup fails.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COFFIN_LOG", filepath.Join(blocker, "coffin.log"))
	status, _, err = CheckLogWritable()
	if err == nil || status != "error" {
		t.Fatalf("expected error for unwritable log path, got status=%q err=%v", status, err)
	}
}

func TestStopCancelsPendingPrompt(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(t.TempDir(), "cancel-test", clientR, clientW)

	go func() {
		defer serverW.Close()
		sc := bufio.NewScanner(serverR)
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				_, _ = serverW.Write([]byte(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"protocolVersion":1}}` + "\n"))
			case "session/new":
				_, _ = serverW.Write([]byte(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"sessionId":"s1"}}` + "\n"))
			case "session/prompt":
				// Never respond; simulate hung turn.
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-c.Events:
		if ev.Kind != EventReady {
			t.Fatalf("expected EventReady, got %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for EventReady")
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := c.SendPrompt(context.Background(), "hang forever")
		errCh <- err
	}()
	time.Sleep(50 * time.Millisecond)
	c.Stop()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected error from cancelled prompt")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SendPrompt did not unblock on Stop()")
	}
}

func TestTerminalConcurrentLimit(t *testing.T) {
	c := NewClient(t.TempDir(), "limit-test", "", "")
	defer c.Stop()

	const attempts = maxTerminals * 2
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount, errCount atomic.Int32
	ids := make(chan string, attempts)

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			id, err := c.terminalCreate(TerminalCreateParams{Command: "sleep", Args: []string{"10"}})
			if err != nil {
				errCount.Add(1)
				return
			}
			okCount.Add(1)
			ids <- id
		}()
	}
	close(start)
	wg.Wait()
	close(ids)

	if got := int(okCount.Load()); got != maxTerminals {
		t.Fatalf("expected exactly %d terminals created, got %d (errors=%d)", maxTerminals, got, errCount.Load())
	}
	if got := int(errCount.Load()); got != attempts-maxTerminals {
		t.Fatalf("expected %d limit errors, got %d", attempts-maxTerminals, got)
	}

	// Failed startup must release its reserved slot.
	firstID := <-ids
	c.terminalRelease(firstID)
	if _, err := c.terminalCreate(TerminalCreateParams{Command: "definitely-nonexistent-coffin-bin"}); err == nil {
		t.Fatal("expected start failure for nonexistent binary")
	}
	// Slot should still be available after the failed start.
	id, err := c.terminalCreate(TerminalCreateParams{Command: "sleep", Args: []string{"10"}})
	if err != nil {
		t.Fatalf("expected slot released after failed start: %v", err)
	}
	c.terminalRelease(id)
	for rem := range ids {
		c.terminalRelease(rem)
	}
}

func TestIncomingRequestConcurrencyLimit(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(t.TempDir(), "flood-test", clientR, clientW)

	rejected := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(serverR)
		for sc.Scan() {
			var msg rpcMessage
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			if msg.Error != nil && msg.Error.Code == -32001 {
				rejected <- normalizeID(msg.ID)
			}
		}
	}()

	// Directly route more blocking permission requests than maxConcurrentRequests.
	const total = maxConcurrentRequests + 6
	for i := 1; i <= total; i++ {
		params, _ := json.Marshal(RequestPermissionParams{
			SessionID: "s",
			ToolCall:  ToolCall{ToolCallID: "tc", Title: "Wait"},
			Options:   []PermissionOption{{OptionID: "ok", Name: "Allow", Kind: "allow_once"}},
		})
		idRaw, _ := json.Marshal(i)
		c.routeMessage(rpcMessage{
			JSONRPC: "2.0",
			ID:      idRaw,
			Method:  "session/request_permission",
			Params:  params,
		})
	}

	// Exactly total - maxConcurrentRequests must be rejected immediately with -32001.
	wantRejected := total - maxConcurrentRequests
	timeout := time.After(2 * time.Second)
	for i := 0; i < wantRejected; i++ {
		select {
		case <-rejected:
		case <-timeout:
			t.Fatalf("expected %d rejected requests, got %d", wantRejected, i)
		}
	}

	// session/update must still be processed in order even while all worker slots are occupied.
	updateParams, _ := json.Marshal(map[string]any{
		"sessionId": "s",
		"update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "ordered-ok"},
		},
	})
	c.routeMessage(rpcMessage{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  updateParams,
	})

	sawUpdate := false
	var replies []chan RequestPermissionOutcome
	for !sawUpdate || len(replies) < maxConcurrentRequests {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventAgentChunk && ev.Text == "ordered-ok" {
				sawUpdate = true
			} else if ev.Kind == EventPermission {
				replies = append(replies, ev.PermReply)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out draining events (sawUpdate=%v perms=%d)", sawUpdate, len(replies))
		}
	}

	// Unblock all held permission workers so slots are released cleanly.
	for _, ch := range replies {
		ch <- RequestPermissionOutcome{Outcome: "cancelled"}
	}
	// Wait briefly for workers to release reqSem and verify client closes cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for len(c.reqSem) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(c.reqSem) != 0 {
		t.Fatalf("expected all worker slots released, %d still held", len(c.reqSem))
	}
	_ = serverW.Close()
	c.Stop()
}

func TestShutdownDuringActiveToolRequest(t *testing.T) {
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := NewPipeClient(t.TempDir(), "shutdown-tool", clientR, clientW)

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
				send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"sessionId": "s-tool"}})
			case "session/prompt":
				send(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "s-tool",
						"update":    map[string]any{"sessionUpdate": "tool_call", "toolCallId": "tc-active", "title": "Running edit", "status": "in_progress"},
					},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      77,
					"method":  "session/request_permission",
					"params": map[string]any{
						"sessionId": "s-tool",
						"toolCall":  map[string]any{"toolCallId": "tc-active", "title": "Running edit", "kind": "edit"},
						"options":   []map[string]any{{"optionId": "ok", "name": "Allow", "kind": "allow_once"}},
					},
				})
				// Intentionally never respond to session/prompt to simulate mid-tool shutdown.
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-c.Events:
		if ev.Kind != EventReady {
			t.Fatalf("expected EventReady, got %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for EventReady")
	}

	promptErr := make(chan error, 1)
	go func() {
		_, err := c.SendPrompt(context.Background(), "modify files")
		promptErr <- err
	}()

	// Wait until the active tool call AND permission request arrive.
	sawTool, sawPerm := false, false
	deadline := time.After(3 * time.Second)
	for !sawTool || !sawPerm {
		select {
		case ev := <-c.Events:
			if ev.Kind == EventToolCall {
				sawTool = true
			}
			if ev.Kind == EventPermission {
				sawPerm = true
			}
		case <-deadline:
			t.Fatalf("timeout waiting for active tool/permission (tool=%v perm=%v)", sawTool, sawPerm)
		}
	}

	// Shut down client mid-tool without answering the permission prompt.
	c.Stop()

	select {
	case err := <-promptErr:
		if err == nil {
			t.Fatal("expected SendPrompt to fail on shutdown")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SendPrompt hung on shutdown during active tool request")
	}

	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.Wait(waitCtx); err != nil {
		t.Fatalf("client Wait failed: %v", err)
	}

	// Worker semaphore slot must be released once shutdown completes.
	waitSlots := time.Now().Add(2 * time.Second)
	for len(c.reqSem) != 0 && time.Now().Before(waitSlots) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(c.reqSem) != 0 {
		t.Fatalf("expected worker slots released after shutdown, got %d", len(c.reqSem))
	}
}

func TestRepeatedInitAndShutdown(t *testing.T) {
	for i := 0; i < 10; i++ {
		clientR, serverW := io.Pipe()
		serverR, clientW := io.Pipe()
		c := NewPipeClient(t.TempDir(), "repeat-test", clientR, clientW)

		go func() {
			defer serverW.Close()
			sc := bufio.NewScanner(serverR)
			for sc.Scan() {
				var msg rpcMessage
				if json.Unmarshal(sc.Bytes(), &msg) != nil {
					continue
				}
				switch msg.Method {
				case "initialize":
					_, _ = serverW.Write([]byte(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"protocolVersion":1}}` + "\n"))
				case "session/new":
					_, _ = serverW.Write([]byte(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"sessionId":"s"}}` + "\n"))
				}
			}
		}()

		if err := c.Start(); err != nil {
			t.Fatalf("cycle %d Start: %v", i, err)
		}
		select {
		case ev := <-c.Events:
			if ev.Kind != EventReady {
				t.Fatalf("cycle %d expected EventReady, got %+v", i, ev)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("cycle %d timeout waiting for EventReady", i)
		}
		c.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := c.Wait(waitCtx); err != nil {
			cancel()
			t.Fatalf("cycle %d Wait: %v", i, err)
		}
		cancel()
	}
}
