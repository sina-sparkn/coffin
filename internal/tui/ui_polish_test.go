package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
)

func TestSlashMenuScrollingAndHeight(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Slash", "Claude Code", root, stateIdle, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	m.input.SetValue("/")
	m.updateCompletions()
	if !m.slActive || len(m.slMatches) <= completionPopupMaxRows {
		t.Fatalf("expected active slash menu with >%d commands, got %d", completionPopupMaxRows, len(m.slMatches))
	}

	// Popup height must match popupLines() accounting.
	popup := m.viewCompletionPopup(m.chatWidth())
	if got, want := lipgloss.Height(popup), m.popupLines(); got != want {
		t.Fatalf("slash popup height %d != popupLines() %d:\n%s", got, want, stripTestANSI(popup))
	}

	// Scrolling past item 8 must reveal later commands (like /quit).
	lastIdx := len(m.slMatches) - 1
	for i := 0; i < lastIdx; i++ {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
	}
	if m.slCursor != lastIdx {
		t.Fatalf("expected slCursor=%d, got %d", lastIdx, m.slCursor)
	}
	scrolled := stripTestANSI(m.viewCompletionPopup(m.chatWidth()))
	if !strings.Contains(scrolled, "/"+m.slMatches[lastIdx].name) {
		t.Fatalf("expected last command /%s visible after scrolling:\n%s", m.slMatches[lastIdx].name, scrolled)
	}

	// Mouse wheel up scrolls slash menu instead of leaving cursor pinned.
	next, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m = next.(Model)
	if m.slCursor != lastIdx-1 {
		t.Fatalf("expected mouse wheel up to move slCursor to %d, got %d", lastIdx-1, m.slCursor)
	}
}

func TestModelNameDisplayedInChat(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 120
	m.height = 40
	m.dirs.open = false
	m.sidebarOpen = true

	s := makeTestSession(1, "Models", "Claude Code", root, stateIdle, 120, 40)
	s.models = &acp.SessionModelState{
		CurrentModelID: "claude-sonnet-4",
		AvailableModels: []acp.ModelInfo{
			{ModelID: "claude-sonnet-4", Name: "Claude Sonnet 4"},
			{ModelID: "claude-opus-4", Name: "Claude Opus 4"},
		},
	}
	s.currentModel = "claude-sonnet-4"
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	view := stripTestANSI(m.View().Content)
	lines := strings.Split(view, "\n")
	if !strings.Contains(view, "Claude Sonnet 4") {
		t.Fatalf("expected model name in sidebar/footer:\n%s", view)
	}
	// Sidebar open: header must not duplicate model name.
	if strings.Contains(lines[0], "Claude Sonnet 4") {
		t.Fatalf("expected header not to repeat model when sidebar open, got: %q", lines[0])
	}

	// Sidebar closed: header includes model name.
	m.sidebarOpen = false
	m.resizeViewports()
	linesClosed := strings.Split(stripTestANSI(m.View().Content), "\n")
	if !strings.Contains(linesClosed[0], "Claude Sonnet 4") {
		t.Fatalf("expected model name in header when sidebar closed, got: %q", linesClosed[0])
	}
}

func TestLauncherToadGridSectionsAndNavigation(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	m.width = 120
	m.height = 40
	m.dirs.open = false
	m.showMissingAgents = true

	view := stripTestANSI(m.View().Content)
	for _, want := range []string{"RECOMMENDED", "CODING AGENTS", "▄▀▀▀▀"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected Toad-style launcher section/logo %q:\n%s", want, view)
		}
	}
	assertFitsTerminal(t, "toad-launcher 120x40", m.View().Content, 120, 40)

	// Right arrow moves linearly to card 1; down arrow jumps by row (3 cols at 120w).
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = next.(Model)
	if m.launcherCursor != 1 {
		t.Fatalf("expected right arrow cursor=1, got %d", m.launcherCursor)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.launcherCursor != 4 {
		t.Fatalf("expected down arrow in 3-col grid to move cursor 1->4, got %d", m.launcherCursor)
	}

	// Scrolling to the end reveals the Chat & Assistants section.
	_, _, ordered, _ := m.launcherGridSections()
	m.launcherCursor = len(ordered) - 1
	scrolled := stripTestANSI(m.View().Content)
	if !strings.Contains(scrolled, "CHAT & ASSISTANTS") {
		t.Fatalf("expected Chat & Assistants visible when scrolled to bottom:\n%s", scrolled)
	}
}

func TestSlashModelEnterAndClickOpenPicker(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 120
	m.height = 40
	m.dirs.open = false
	s := makeTestSession(1, "Models", "Claude Code", root, stateIdle, 120, 40)
	s.models = &acp.SessionModelState{
		CurrentModelID: "sonnet-4",
		AvailableModels: []acp.ModelInfo{
			{ModelID: "opus-4", Name: "Claude Opus 4", Description: "Anthropic"},
			{ModelID: "sonnet-4", Name: "Claude Sonnet 4", Description: "Anthropic"},
		},
	}
	s.currentModel = "sonnet-4"
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	// Typing /model and pressing Enter must IMMEDIATELY open the model picker modal.
	m.input.SetValue("/model")
	m.updateCompletions()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.overlay != overlayPicker || m.pickerKind != pickerModel {
		t.Fatalf("expected Enter on /model to open model picker overlay, got overlay=%d kind=%d input=%q", m.overlay, m.pickerKind, m.input.Value())
	}
	modal := stripTestANSI(m.View().Content)
	if !strings.Contains(modal, "MODELS") || !strings.Contains(modal, "Claude Opus 4") || !strings.Contains(modal, "Claude Sonnet 4") {
		t.Fatalf("unexpected model picker modal:\n%s", modal)
	}
	assertFitsTerminal(t, "model-picker 120x40", m.View().Content, 120, 40)

	// Close modal and verify mouse-clicking the /model row in popup also opens it.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	m.input.SetValue("/model")
	m.updateCompletions()
	popH := m.popupLines()
	bottomH := 1 + (m.composerInputHeight() + 2)
	popTop := (m.height - bottomH - 1) - popH + 1
	// Click row 0 inside popup (border top + header + blank spacer = +3).
	next, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 4, Y: popTop + 3})
	m = next.(Model)
	if m.overlay != overlayPicker || m.pickerKind != pickerModel {
		t.Fatalf("expected clicking /model in popup to open model picker overlay, got overlay=%d kind=%d", m.overlay, m.pickerKind)
	}
}

func TestAgentSlashModelForwardedWhenNoACPModels(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Forward", "CustomAgent", root, stateIdle, 100, 30)
	s.commands = []acp.AvailableCommand{{Name: "model", Description: "Agent model switcher"}}
	m.sessions = []*session{s}
	m.mode = modeChat

	m.input.SetValue("/model")
	m.updateCompletions()
	if len(m.slMatches) != 2 || !m.slMatches[0].builtin || m.slMatches[1].builtin {
		t.Fatalf("expected both builtin and agent /model entries on collision, got %+v", m.slMatches)
	}
}

func TestAllBuiltinSlashCommandsExecuteOnFirstEnter(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, bc := range builtinCommands {
		if bc.name == "quit" || bc.name == "close" {
			continue // verified separately because they exit / remove the session
		}
		t.Run(bc.name, func(t *testing.T) {
			root := t.TempDir()
			m := New(Options{CWD: root})
			m.width = 120
			m.height = 40
			m.dirs.open = false
			s := makeTestSession(1, "AllCmds", "Claude Code", root, stateIdle, 120, 40)
			s.models = &acp.SessionModelState{
				CurrentModelID:  "sonnet-4",
				AvailableModels: []acp.ModelInfo{{ModelID: "sonnet-4", Name: "Sonnet 4"}},
			}
			s.currentModel = "sonnet-4"
			s.modes = &acp.SessionModeState{
				CurrentModeID:  "code",
				AvailableModes: []acp.Mode{{ID: "code", Name: "Code"}},
			}
			s.currentMode = "code"
			s.queue = []string{"queued prompt"}
			s.blocks = []*block{{kind: blockAgent, text: "assistant reply"}}
			m.sessions = []*session{s}
			m.mode = modeChat
			m.resizeViewports()

			m.input.SetValue("/" + bc.name)
			m.updateCompletions()
			if !m.slActive {
				t.Fatalf("expected slash menu active for /%s", bc.name)
			}
			// Select exact command match in case another command shares the prefix.
			found := -1
			for i, it := range m.slMatches {
				if it.name == bc.name {
					found = i
					break
				}
			}
			if found < 0 {
				t.Fatalf("command /%s missing from slash menu: %+v", bc.name, m.slMatches)
			}
			m.slCursor = found

			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = next.(Model)
			if m.input.Value() != "" {
				t.Fatalf("command /%s did not execute on Enter; left input=%q", bc.name, m.input.Value())
			}

			switch bc.name {
			case "help":
				if m.overlay != overlayHelp {
					t.Fatalf("expected help overlay")
				}
			case "palette":
				if m.overlay != overlayPalette {
					t.Fatalf("expected palette overlay")
				}
			case "new":
				if m.mode != modeLauncher {
					t.Fatalf("expected launcher mode")
				}
			case "sessions":
				if m.overlay != overlaySessions && m.notice == "" {
					t.Fatalf("expected sessions overlay or DB notice")
				}
			case "search":
				if m.overlay != overlayTranscriptSearch && m.notice == "" {
					t.Fatalf("expected transcript search overlay or DB notice")
				}
			case "changes":
				if m.overlay != overlayChanges {
					t.Fatalf("expected changes overlay")
				}
			case "find":
				if !m.convSearchActive {
					t.Fatalf("expected conversation search bar active")
				}
			case "rename":
				if m.overlay != overlayPicker || m.pickerKind != pickerRename {
					t.Fatalf("expected rename picker overlay, got overlay=%d kind=%d", m.overlay, m.pickerKind)
				}
			case "mode":
				if m.overlay != overlayPicker || m.pickerKind != pickerMode {
					t.Fatalf("expected mode picker overlay")
				}
			case "model":
				if m.overlay != overlayPicker || m.pickerKind != pickerModel {
					t.Fatalf("expected model picker overlay")
				}
			case "doctor":
				if m.overlay != overlayDoctor {
					t.Fatalf("expected doctor overlay")
				}
			case "clear":
				if len(s.blocks) != 0 {
					t.Fatalf("expected blocks cleared")
				}
			case "tools":
				if !m.expandTools {
					t.Fatalf("expected expandTools toggled on")
				}
			case "thoughts":
				if m.showThoughts {
					t.Fatalf("expected showThoughts toggled off")
				}
			case "queue", "copy", "export":
				if m.notice == "" {
					t.Fatalf("expected status notice for /%s", bc.name)
				}
			}
		})
	}

	// Verify /rename modal actually renames the session on Enter.
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Old Title", "Claude", root, stateIdle, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat
	m.openRenamePicker(s)
	m.pickerFilter.SetValue("New Shiny Title")
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if s.title != "New Shiny Title" || m.overlay != overlayNone {
		t.Fatalf("expected session renamed to 'New Shiny Title', got title=%q overlay=%d", s.title, m.overlay)
	}
}

func TestPerAgentSlashCommandsSwitchAndNormalize(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 120
	m.height = 40
	m.dirs.open = false

	s1 := makeTestSession(1, "Claude", "Claude Code", root, stateIdle, 120, 40)
	s1.agent.ShortName = "claude"
	s1.commands = normalizeAgentCommands([]acp.AvailableCommand{
		{Name: "/compact", Description: "Compact context"},
		{Name: "compact", Description: "Duplicate"},
		{Name: "review", Description: "Review changes"},
	})
	s2 := makeTestSession(2, "Gemini", "Gemini CLI", root, stateIdle, 120, 40)
	s2.agent.ShortName = "gemini"
	s2.commands = normalizeAgentCommands([]acp.AvailableCommand{
		{Name: "memory", Description: "Show memory"},
	})
	m.sessions = []*session{s1, s2}
	m.mode = modeChat
	m.activeIdx = 0

	hasMatch := func(name string) bool {
		for _, c := range m.slMatches {
			if c.name == name {
				return true
			}
		}
		return false
	}

	m.input.SetValue("/")
	m.updateCompletions()
	pop1 := stripTestANSI(m.viewCompletionPopup(m.chatWidth()))
	if !hasMatch("compact") || hasMatch("/compact") || strings.Contains(pop1, "//compact") || !strings.Contains(pop1, "claude") {
		t.Fatalf("unexpected claude slash menu: matches=%+v popup=\n%s", m.slMatches, pop1)
	}
	if len(s1.commands) != 2 {
		t.Fatalf("expected duplicate /compact deduplicated, got %+v", s1.commands)
	}

	// Switching tabs refreshes slash menu to the active agent's commands.
	m.switchTab(1)
	pop2 := stripTestANSI(m.viewCompletionPopup(m.chatWidth()))
	if hasMatch("compact") || !hasMatch("memory") || !strings.Contains(pop2, "gemini") {
		t.Fatalf("expected slash menu refreshed for gemini after tab switch: matches=%+v popup=\n%s", m.slMatches, pop2)
	}

	// Live available_commands_update refreshes an already-open popup.
	next, _ := m.handleACPEvent(2, acp.Event{
		Kind: acp.EventCommands,
		Commands: []acp.AvailableCommand{
			{Name: "/stats", Description: "Show token stats"},
		},
	})
	m = next.(Model)
	if !hasMatch("stats") || hasMatch("/stats") || hasMatch("memory") {
		t.Fatalf("expected live slash menu update for gemini: matches=%+v", m.slMatches)
	}
}
