package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestPhase1CapabilitiesAndCommandsOrderings(t *testing.T) {
	t.Run("sessionCapabilities parsed camel and snake case", func(t *testing.T) {
		raw := `{
			"load_session": true,
			"session_capabilities": {"list": {}, "resume": {}, "load": {}}
		}`
		var caps AgentCapabilities
		if err := json.Unmarshal([]byte(raw), &caps); err != nil {
			t.Fatalf("unmarshal caps: %v", err)
		}
		if !caps.CanLoadSession() || !caps.CanListSessions() || !caps.CanResumeSession() {
			t.Fatalf("expected load/list/resume true, got %+v", caps)
		}
	})

	t.Run("availableCommands in session/new response before ready", func(t *testing.T) {
		c2aR, c2aW := io.Pipe()
		a2cR, a2cW := io.Pipe()
		defer c2aR.Close()
		defer c2aW.Close()
		defer a2cR.Close()
		defer a2cW.Close()

		c := NewPipeClient(t.TempDir(), "fake", a2cR, c2aW)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer c.Stop()

		go func() {
			sc := bufio.NewScanner(c2aR)
			for sc.Scan() {
				var req rpcMessage
				_ = json.Unmarshal(sc.Bytes(), &req)
				switch req.Method {
				case "initialize":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}`+"\n")
				case "session/new":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessionId":"s1","availableCommands":[{"name":"deploy","description":"Deploy app"}]}}`+"\n")
				}
			}
		}()

		var sawCmds bool
		var sawReady bool
		deadline := time.After(3 * time.Second)
		for !sawReady {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventCommands {
					if len(ev.Commands) == 1 && ev.Commands[0].Name == "deploy" {
						sawCmds = true
					}
				}
				if ev.Kind == EventReady {
					sawReady = true
				}
			case <-deadline:
				t.Fatal("timeout waiting for EventReady")
			}
		}
		if !sawCmds {
			t.Fatal("expected EventCommands from session/new availableCommands before EventReady")
		}
	})

	t.Run("available_commands_update before session/new response preserved", func(t *testing.T) {
		c2aR, c2aW := io.Pipe()
		a2cR, a2cW := io.Pipe()
		defer c2aR.Close()
		defer c2aW.Close()
		defer a2cR.Close()
		defer a2cW.Close()

		c := NewPipeClient(t.TempDir(), "fake", a2cR, c2aW)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer c.Stop()

		go func() {
			sc := bufio.NewScanner(c2aR)
			for sc.Scan() {
				var req rpcMessage
				_ = json.Unmarshal(sc.Bytes(), &req)
				switch req.Method {
				case "initialize":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}`+"\n")
				case "session/new":
					// Send update BEFORE the session/new response!
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s2","update":{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"fresh","description":"Fresh cmd"}]}}}`+"\n")
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessionId":"s2","availableCommands":[{"name":"stale","description":"Stale cmd"}]}}`+"\n")
				}
			}
		}()

		var lastCmds []AvailableCommand
		var sawReady bool
		deadline := time.After(3 * time.Second)
		for !sawReady {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventCommands {
					lastCmds = ev.Commands
				}
				if ev.Kind == EventReady {
					sawReady = true
				}
			case <-deadline:
				t.Fatal("timeout waiting for EventReady")
			}
		}
		if len(lastCmds) != 1 || lastCmds[0].Name != "fresh" {
			t.Fatalf("expected fresh commands from update before ready to be preserved, got %+v", lastCmds)
		}
	})

	t.Run("session/list pagination and prefers session/load over session/resume", func(t *testing.T) {
		c2aR, c2aW := io.Pipe()
		a2cR, a2cW := io.Pipe()
		defer c2aR.Close()
		defer c2aW.Close()
		defer a2cR.Close()
		defer a2cW.Close()

		root := t.TempDir()
		c := NewPipeClient(root, "fake", a2cR, c2aW)
		c.SessionID = "resume-123"
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer c.Stop()

		var sawLoad bool
		go func() {
			sc := bufio.NewScanner(c2aR)
			for sc.Scan() {
				var req rpcMessage
				_ = json.Unmarshal(sc.Bytes(), &req)
				switch req.Method {
				case "initialize":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"sessionCapabilities":{"list":{},"resume":{},"load":{}}}}}`+"\n")
				case "session/load":
					sawLoad = true
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{}}`+"\n")
				case "session/resume":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"error":{"code":-32000,"message":"should prefer session/load to replay history"}}`+"\n")
				case "session/list":
					var p ListSessionsParams
					_ = json.Unmarshal(req.Params, &p)
					if p.Cursor == "" {
						_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessions":[{"sessionId":"a","cwd":"`+strings.ReplaceAll(root, `\`, `\\`)+`","title":"First"}],"nextCursor":"page2"}}`+"\n")
					} else {
						_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessions":[{"sessionId":"b","cwd":"`+strings.ReplaceAll(root, `\`, `\\`)+`","title":"Second"}]}}`+"\n")
					}
				}
			}
		}()

		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventReady {
					goto ready
				}
				if ev.Kind == EventError {
					t.Fatalf("unexpected error: %v", ev.Err)
				}
			case <-deadline:
				t.Fatal("timeout waiting for EventReady")
			}
		}
	ready:
		if !sawLoad {
			t.Fatal("expected session/load to be preferred over session/resume when both are advertised")
		}
		if got := c.ResumedVia(); got != "load" {
			t.Fatalf("expected ResumedVia=load, got %q", got)
		}
		list, err := c.ListAllSessions(context.Background(), root, 10)
		if err != nil {
			t.Fatalf("ListAllSessions: %v", err)
		}
		if len(list) != 2 || list[0].SessionID != "a" || list[1].SessionID != "b" {
			t.Fatalf("expected 2 paginated sessions, got %+v", list)
		}
	})

	t.Run("falls back to session/resume when load is not advertised", func(t *testing.T) {
		c2aR, c2aW := io.Pipe()
		a2cR, a2cW := io.Pipe()
		defer c2aR.Close()
		defer c2aW.Close()
		defer a2cR.Close()
		defer a2cW.Close()

		c := NewPipeClient(t.TempDir(), "fake", a2cR, c2aW)
		c.SessionID = "resume-only-1"
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer c.Stop()

		var sawResume bool
		go func() {
			sc := bufio.NewScanner(c2aR)
			for sc.Scan() {
				var req rpcMessage
				_ = json.Unmarshal(sc.Bytes(), &req)
				switch req.Method {
				case "initialize":
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"resume":{}}}}}`+"\n")
				case "session/resume":
					sawResume = true
					_, _ = io.WriteString(a2cW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessionId":"resume-only-1"}}`+"\n")
				}
			}
		}()

		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Kind == EventReady {
					goto resumeReady
				}
				if ev.Kind == EventError {
					t.Fatalf("unexpected error: %v", ev.Err)
				}
			case <-deadline:
				t.Fatal("timeout waiting for EventReady")
			}
		}
	resumeReady:
		if !sawResume || c.ResumedVia() != "resume" {
			t.Fatalf("expected session/resume fallback, sawResume=%v via=%q", sawResume, c.ResumedVia())
		}
	})
}
