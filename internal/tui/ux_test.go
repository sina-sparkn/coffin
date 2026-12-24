package tui

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

func TestResponsiveViewportMatrix(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	sizes := []struct{ w, h int }{
		{80, 24},
		{100, 30},
		{120, 40},
		{160, 50},
	}
	for _, sz := range sizes {
		m := New(Options{CWD: root})
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m = next.(Model)
		if m.dirs.open {
			t.Errorf("%dx%d: expected dirs hidden on launcher by default", sz.w, sz.h)
		}
		// In chat mode, dirs auto-open on wide terminals (>=100 cols) and stay collapsed below 100.
		m.mode = modeChat
		next, _ = m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m = next.(Model)
		if sz.w < 100 && m.dirs.open {
			t.Errorf("%dx%d: expected dirs auto-collapsed on narrow chat terminal", sz.w, sz.h)
		}
		if sz.w >= 100 && !m.dirs.open {
			t.Errorf("%dx%d: expected dirs open on wide chat terminal", sz.w, sz.h)
		}
		m.mode = modeLauncher
		m.dirs.open = false
		view := m.View().Content
		if view == "" {
			t.Fatalf("%dx%d: empty launcher view", sz.w, sz.h)
		}
		if got := lipgloss.Width(m.theme.RenderHeader(sz.w, "project/dir · main")); got > sz.w {
			t.Errorf("%dx%d: header width %d exceeded %d", sz.w, sz.h, got, sz.w)
		}
	}
}

func TestCommandPaletteAndDoctor(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	m.width = 100
	m.height = 30

	next, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.overlay != overlayPalette {
		t.Fatalf("expected ctrl+k to open command palette")
	}
	m.paletteFilter.SetValue("diag")
	m.filterPalette()
	if len(m.paletteMatches) != 1 || m.paletteMatches[0].id != "doctor" {
		t.Fatalf("unexpected palette filter results: %+v", m.paletteMatches)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.overlay != overlayDoctor {
		t.Fatalf("expected palette enter to open diagnostics modal")
	}
	view := m.View().Content
	if !strings.Contains(strings.ToUpper(view), "DIAGNOSTICS") || !strings.Contains(view, "ACP protocol") {
		t.Fatalf("unexpected diagnostics view:\n%s", view)
	}
}

func TestSessionsBrowserSearchRenameDelete(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	db, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, _ = db.CreateSession("Alpha Task", "Claude Code", "claude.com", "s1", "/tmp/a", "claude-agent-acp")
	_, _ = db.CreateSession("Beta Bug", "OpenCode", "opencode.ai", "s2", "/tmp/b", "opencode acp")

	m := New(Options{CWD: t.TempDir(), DB: db})
	m.width = 100
	m.height = 30

	next, _ := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.overlay != overlaySessions || len(m.savedSessions) != 2 {
		t.Fatalf("expected 2 sessions in overlay, got %d", len(m.savedSessions))
	}

	m.sessFilter.SetValue("beta")
	m.reloadSessionsList()
	if len(m.savedSessions) != 1 || m.savedSessions[0].Title != "Beta Bug" {
		t.Fatalf("unexpected filtered sessions: %+v", m.savedSessions)
	}

	// Rename with F2.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	m = next.(Model)
	if !m.sessRenaming {
		t.Fatal("expected F2 to enter rename mode")
	}
	m.sessRename.SetValue("Beta Fixed")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.savedSessions[0].Title != "Beta Fixed" {
		t.Fatalf("expected renamed session, got %+v", m.savedSessions)
	}

	// Two-step delete with ctrl+x.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m = next.(Model)
	if len(m.savedSessions) != 1 || m.sessConfirmID == 0 {
		t.Fatal("expected first ctrl+x to arm delete confirmation")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m = next.(Model)
	if len(m.savedSessions) != 0 {
		t.Fatalf("expected second ctrl+x to delete session, got %+v", m.savedSessions)
	}
}

func TestExportConfinedToProjectRoot(t *testing.T) {
	root := t.TempDir()
	m := New(Options{CWD: root})
	s := &session{
		id:    1,
		agent: agents.Agent{Name: "Test"},
		title: "Demo Chat",
		cwd:   root,
		blocks: []*block{
			{kind: blockUser, text: "hello"},
			{kind: blockAgent, text: "hi there"},
		},
		vp: viewport.New(viewport.WithWidth(60), viewport.WithHeight(10)),
	}
	m.sessions = []*session{s}

	// Traversal must be rejected.
	next, _ := m.exportConversation("../escape.md")
	m = next.(Model)
	if !strings.Contains(m.notice, "project root") {
		t.Fatalf("expected project root error notice, got %q", m.notice)
	}

	// Valid export inside root succeeds.
	next, _ = m.exportConversation("notes/chat.md")
	m = next.(Model)
	data, err := os.ReadFile(filepath.Join(root, "notes", "chat.md"))
	if err != nil {
		t.Fatalf("expected exported file: %v", err)
	}
	if !strings.Contains(string(data), "hello") || !strings.Contains(string(data), "hi there") {
		t.Fatalf("unexpected export content:\n%s", string(data))
	}
}

func TestPermissionModalShowsCWDAndDeterministicOrder(t *testing.T) {
	th := styles.Default()
	p := &permRequest{
		cwd: "/my/project",
		opts: []acp.PermissionOption{
			{OptionID: "aa", Name: "Always allow", Kind: "allow_always"},
		},
		toolCall: acp.ToolCall{
			Title:    "Run command",
			Kind:     "execute",
			RawInput: map[string]any{"zeta": 1, "alpha": 2, "mid": 3},
		},
	}
	out := renderPermissionModal(th, p, 1, 100, 30)
	if !strings.Contains(out, "/my/project") || !strings.Contains(out, "similar actions") {
		t.Fatalf("expected cwd and consequence note in permission modal:\n%s", out)
	}
	ai := strings.Index(out, "alpha:")
	mi := strings.Index(out, "mid:")
	zi := strings.Index(out, "zeta:")
	if !(ai < mi && mi < zi) {
		t.Fatalf("expected deterministic sorted RawInput keys, got:\n%s", out)
	}
}

func TestEndToEndConversationFlowWithPipeClient(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	db, err := store.Open(filepath.Join(t.TempDir(), "e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	c := acp.NewPipeClient(root, "MockAgent", clientR, clientW)

	go func() {
		defer serverW.Close()
		sc := bufio.NewScanner(serverR)
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = serverW.Write(append(b, '\n'))
		}
		for sc.Scan() {
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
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
					"result":  map[string]any{"sessionId": "e2e-session"},
				})
			case "session/prompt":
				send(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "e2e-session",
						"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "All done!"}},
					},
				})
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result":  map[string]any{"stopReason": "end_turn"},
				})
			}
		}
	}()

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	m := New(Options{CWD: root, DB: db})
	m.width = 100
	m.height = 30
	s := &session{
		id:           1,
		agent:        agents.Agent{Name: "MockAgent", ShortName: "mock", Identity: "mock.test"},
		client:       c,
		title:        "mock",
		cwd:          root,
		state:        stateConnecting,
		toolIndex:    make(map[string]uint64),
		terminals:    make(map[string]string),
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(15)),
	}
	m.sessions = []*session{s}
	m.mode = modeChat

	// Pump EventReady.
	select {
	case ev := <-c.Events:
		next, _ := m.handleACPEvent(1, ev)
		m = next.(Model)
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for EventReady")
	}
	if s.state != stateIdle || s.sessionPK == 0 {
		t.Fatalf("expected idle persisted session, got state=%d pk=%d", s.state, s.sessionPK)
	}

	// Submit prompt (auto-titles session).
	next, cmd := m.submitInput("Explain the architecture")
	m = next.(Model)
	if s.title != "Explain the architecture" {
		t.Fatalf("expected auto-title, got %q", s.title)
	}
	// Execute the prompt command goroutine (emulating Bubble Tea runtime).
	if cmd == nil {
		t.Fatal("expected prompt command")
	}
	doneMsgCh := make(chan tea.Msg, 1)
	go func() {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, sub := range batch {
				if sub == nil {
					continue
				}
				if msg := sub(); msg != nil {
					if _, isDone := msg.(promptDoneMsg); isDone {
						doneMsgCh <- msg
					}
				}
			}
		}
	}()

	// Drain agent chunk from client.
	select {
	case ev := <-c.Events:
		next, _ := m.handleACPEvent(1, ev)
		m = next.(Model)
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for agent chunk")
	}
	select {
	case msg := <-doneMsgCh:
		next, _ := m.handlePromptDone(msg.(promptDoneMsg))
		m = next.(Model)
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for promptDoneMsg")
	}
	plain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s.vp.View(), "")
	if !strings.Contains(plain, "All done!") {
		t.Fatalf("expected agent response rendered in viewport:\n%s", plain)
	}

	// Verify DB persisted the auto-title.
	list, err := db.ListSessions(10)
	if err != nil || len(list) != 1 || list[0].Title != "Explain the architecture" {
		t.Fatalf("unexpected DB sessions: %+v (err=%v)", list, err)
	}
}
