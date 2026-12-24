package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
)

func assertFitsTerminal(t *testing.T, label, content string, w, h int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) > h {
		t.Errorf("%s: rendered height %d exceeded terminal height %d", label, len(lines), h)
	}
	for i, line := range lines {
		if lw := lipgloss.Width(line); lw > w {
			t.Errorf("%s: line %d width %d exceeded terminal width %d: %q", label, i+1, lw, w, line)
		}
	}
}

func makeTestSession(id int, title, agentName, cwd string, state sessState, w, h int) *session {
	return &session{
		id:          id,
		agent:       agents.Agent{Name: agentName, ShortName: agentName, Identity: fmt.Sprintf("test-%d", id)},
		title:       title,
		cwd:         cwd,
		state:       state,
		currentMode: "code",
		usageUsed:   42000,
		usageSize:   100000,
		toolIndex:   make(map[string]uint64),
		terminals:   map[string]string{"terminal-1": "go test ./... (running)"},
		plan: []acp.PlanEntry{
			{Content: "Audit codebase and verify ACP lifecycle", Status: "completed"},
			{Content: "Add strict responsive dimension assertions", Status: "in_progress"},
			{Content: "Verify cross-platform builds", Status: "pending"},
		},
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(max(32, w-2)), viewport.WithHeight(max(4, h-8))),
	}
}

func TestFullRenderedDimensionsLauncherAndChat(t *testing.T) {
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
		assertFitsTerminal(t, fmt.Sprintf("launcher %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)

		s := makeTestSession(1, "Refactor", "Claude Code", root, stateIdle, sz.w, sz.h)
		s.blocks = []*block{
			{kind: blockUser, text: "Check responsive bounds across terminal sizes"},
			{kind: blockAgent, text: "Everything renders cleanly using Lipgloss v2."},
		}
		m.sessions = []*session{s}
		m.mode = modeChat
		m.resizeViewports()
		assertFitsTerminal(t, fmt.Sprintf("chat %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)
	}
}

func TestSimultaneousFilesPanelAndSidebar(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	for _, sz := range []struct{ w, h int }{{80, 24}, {100, 30}, {120, 40}, {160, 50}} {
		m := New(Options{CWD: root})
		m.userToggledDirs = true
		m.dirs.open = true
		m.sidebarOpen = true
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m = next.(Model)

		s := makeTestSession(1, "Both Panels", "OpenCode", root, stateIdle, sz.w, sz.h)
		s.blocks = []*block{{kind: blockUser, text: "hi"}, {kind: blockAgent, text: "hello"}}
		m.sessions = []*session{s}
		m.mode = modeChat
		m.resizeViewports()

		if sz.w >= 116 && (m.dirWidth() == 0 || m.sidebarWidth() == 0) {
			t.Errorf("%dx%d: expected both dirs and sidebar visible (dirW=%d sideW=%d)", sz.w, sz.h, m.dirWidth(), m.sidebarWidth())
		}
		assertFitsTerminal(t, fmt.Sprintf("dual-panel %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)
	}
}

func TestPermissionDialogFits80x24(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	oldLines := strings.Repeat("old line content for diff overflow verification\n", 30)
	newLines := strings.Repeat("new line content with extra characters for wrapping\n", 30)

	m := New(Options{CWD: root})
	m.width = 80
	m.height = 24
	m.permQueue = []*permRequest{{
		shownAt:    time.Now(),
		sessionIdx: 1,
		cwd:        "/very/long/project/directory/path/that/exceeds/standard/terminal/width/easily",
		opts: []acp.PermissionOption{
			{OptionID: "a1", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "aa", Name: "Allow always for this session", Kind: "allow_always"},
			{OptionID: "r1", Name: "Reject once", Kind: "reject_once"},
			{OptionID: "ra", Name: "Reject always", Kind: "reject_always"},
		},
		toolCall: acp.ToolCall{
			ToolCallID: "tc-big",
			Title:      "Apply massive refactoring diff across deeply nested packages in repository",
			Kind:       "edit",
			Content:    []acp.ToolCallContent{{Type: "diff", Path: "internal/very/deep/file.go", OldText: &oldLines, NewText: newLines}},
		},
		reply: make(chan acp.RequestPermissionOutcome, 1),
	}}
	m.overlay = overlayPermission
	assertFitsTerminal(t, "permission-dialog 80x24", m.View().Content, 80, 24)
}

func TestLongToolOutputAndDiffs(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 80
	m.height = 24
	m.dirs.open = false

	longText := strings.Repeat("0123456789abcdef_very_long_token_without_spaces\n", 200)
	oldText := strings.Repeat("before line\n", 60)
	newText := strings.Repeat("after line with much longer replacement text\n", 60)
	s := makeTestSession(1, "Tools", "Claude Code", root, stateIdle, 80, 24)
	s.blocks = []*block{
		{
			kind: blockTool,
			toolCall: acp.ToolCall{
				ToolCallID: "t-long",
				Title:      "Execute verbose build command and inspect full diff output",
				Kind:       "edit",
				Status:     "completed",
				Locations:  []acp.ToolCallLocation{{Path: "internal/acp/client.go"}},
				Content: []acp.ToolCallContent{
					{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: longText}},
					{Type: "diff", Path: "internal/acp/client.go", OldText: &oldText, NewText: newText},
				},
			},
		},
	}
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	assertFitsTerminal(t, "long-tool compact 80x24", m.View().Content, 80, 24)

	m.expandTools = true
	m.refreshViewport(s)
	assertFitsTerminal(t, "long-tool expanded 80x24", m.View().Content, 80, 24)
}

func TestVeryLongAgentNamesAndSessionTitles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	longAgent := strings.Repeat("SuperLongAgentName-", 8)
	longTitle := strings.Repeat("SessionTitleThatNeverEnds-", 6)

	m := New(Options{CWD: root})
	m.width = 80
	m.height = 24
	m.dirs.open = false
	m.sidebarOpen = true

	m.catalog = []agents.Agent{{
		Identity:    "long.test",
		Name:        longAgent,
		ShortName:   longAgent,
		Type:        "coding",
		Description: strings.Repeat("Very long description text ", 10),
		Command:     strings.Repeat("very-long-binary-name ", 5),
		InstallHint: strings.Repeat("install command hint ", 5),
	}}
	m.agentAvail = map[string]bool{"long.test": false}
	m.filterCatalog()
	assertFitsTerminal(t, "long-agent launcher 80x24", m.View().Content, 80, 24)

	s := makeTestSession(1, longTitle, longAgent, root, stateIdle, 80, 24)
	s.blocks = []*block{{kind: blockUser, text: "test"}, {kind: blockAgent, text: "ok"}}
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()
	assertFitsTerminal(t, "long-title chat 80x24", m.View().Content, 80, 24)

	m.savedSessions = []store.Session{{
		ID: 1, Agent: longAgent, Title: longTitle, CWD: strings.Repeat("/nested", 20),
		PromptCount: 99, LastUsed: "2026-12-24T20:00:00Z",
	}}
	m.overlay = overlaySessions
	assertFitsTerminal(t, "long-title sessions 80x24", m.View().Content, 80, 24)
}

func TestRapidSessionSwitching(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30

	s1 := makeTestSession(1, "Alpha", "Claude", root, stateIdle, 100, 30)
	s1.dirty = true
	s2 := makeTestSession(2, "Beta", "OpenCode", root, stateBusy, 100, 30)
	s2.busySince = time.Now()
	s2.dirty = true
	s3 := makeTestSession(3, "Gamma", "Gemini", root, stateExited, 100, 30)
	s3.dirty = true

	m.sessions = []*session{s1, s2, s3}
	m.mode = modeChat
	m.activeIdx = 0

	keys := []tea.KeyPressMsg{
		{Code: ']', Mod: tea.ModCtrl},
		{Code: ']', Mod: tea.ModCtrl},
		{Code: '[', Mod: tea.ModCtrl},
		{Code: '1', Mod: tea.ModAlt},
		{Code: '3', Mod: tea.ModAlt},
		{Code: '2', Mod: tea.ModAlt},
		{Code: ']', Mod: tea.ModCtrl},
		{Code: ']', Mod: tea.ModCtrl},
	}
	for i, k := range keys {
		next, _ := m.Update(k)
		m = next.(Model)
		if m.activeSession() == nil {
			t.Fatalf("step %d: activeSession became nil", i)
		}
		assertFitsTerminal(t, fmt.Sprintf("rapid-switch-%d", i), m.View().Content, 100, 30)
	}
	if m.activeIdx != 0 {
		t.Fatalf("expected final activeIdx=0, got %d", m.activeIdx)
	}
}

func TestOverlaysAndStatesFitAllSizes(t *testing.T) {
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
		s := makeTestSession(1, "States", "Claude Code", root, stateIdle, sz.w, sz.h)
		m.sessions = []*session{s}
		m.mode = modeChat
		m.resizeViewports()

		// Empty state.
		assertFitsTerminal(t, fmt.Sprintf("empty %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)

		// Loading state.
		s.state = stateBusy
		s.busySince = time.Now().Add(-3 * time.Second)
		m.refreshViewport(s)
		assertFitsTerminal(t, fmt.Sprintf("loading %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)

		// Error state.
		s.state = stateIdle
		s.appendBlock(&block{kind: blockError, text: strings.Repeat("fatal connection error details ", 12)})
		m.refreshViewport(s)
		assertFitsTerminal(t, fmt.Sprintf("error %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)

		// Command palette overlay.
		m.openPalette()
		assertFitsTerminal(t, fmt.Sprintf("palette %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)

		// Diagnostics overlay.
		m.overlay = overlayDoctor
		assertFitsTerminal(t, fmt.Sprintf("doctor %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)
	}
}

func TestResizeWhileTypingPreservesInput(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	s := makeTestSession(1, "Resize", "Claude Code", root, stateIdle, 120, 40)
	m.sessions = []*session{s}
	m.mode = modeChat

	m.input.SetValue("line one\nline two\nline three\nline four")
	m.syncComposerHeight()
	for _, sz := range []struct{ w, h int }{{120, 40}, {80, 24}, {160, 50}, {100, 30}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m = next.(Model)
		if m.input.Value() != "line one\nline two\nline three\nline four" {
			t.Fatalf("resize %dx%d mutated composer text: %q", sz.w, sz.h, m.input.Value())
		}
		if m.chatHeight() < 4 {
			t.Fatalf("resize %dx%d produced invalid chatHeight %d", sz.w, sz.h, m.chatHeight())
		}
		assertFitsTerminal(t, fmt.Sprintf("resize-typing %dx%d", sz.w, sz.h), m.View().Content, sz.w, sz.h)
	}
}
