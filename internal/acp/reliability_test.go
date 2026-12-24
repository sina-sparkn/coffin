package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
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
