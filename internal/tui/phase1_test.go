package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
)

func TestPhase1SlashPopupResetRankAndCollisions(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 120
	m.height = 40
	s := makeTestSession(1, "Cmds", "Antigravity", root, stateIdle, 120, 40)
	s.commands = []acp.AvailableCommand{
		{Name: "help", Description: "Agent help command"},
		{Name: "myplan", Description: "Contains plan substring"},
		{Name: "plan", Description: "Agent planning mode"},
		{Name: "planner", Description: "Prefix match for plan"},
	}
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	// 1. Popup resets cursor to 0 on query change.
	m.input.SetValue("/")
	m.updateCompletions()
	m.slCursor = 5
	m.slOffset = 2
	m.input.SetValue("/plan")
	m.updateCompletions()
	if m.slCursor != 0 || m.slOffset != 0 {
		t.Fatalf("expected cursor/offset reset to 0 on query change, got cursor=%d offset=%d", m.slCursor, m.slOffset)
	}

	// 2. Ranking: exact ("plan") > prefix ("planner") > substring ("myplan").
	names := make([]string, len(m.slMatches))
	for i, item := range m.slMatches {
		names[i] = item.name
	}
	if len(m.slMatches) < 3 || m.slMatches[0].name != "plan" || m.slMatches[1].name != "planner" || m.slMatches[2].name != "myplan" {
		t.Fatalf("expected ranking [plan, planner, myplan], got %v", names)
	}

	// 3. Collisions: built-in /help does NOT hide agent /help.
	m.input.SetValue("/help")
	m.updateCompletions()
	var sawBuiltin, sawAgent bool
	for _, item := range m.slMatches {
		if item.name == "help" && item.builtin {
			sawBuiltin = true
		}
		if item.name == "help" && !item.builtin {
			sawAgent = true
		}
	}
	if !sawBuiltin || !sawAgent {
		t.Fatalf("expected both builtin and agent /help on collision, got %+v", m.slMatches)
	}
}

func TestPhase1ResumeBuiltinAndUnknownCommandAndConnectingEnter(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 120
	m.height = 40
	s := makeTestSession(1, "Test", "Antigravity", root, stateIdle, 120, 40)
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	// 1. /resume exists as built-in and never gets sent as prompt text.
	var hasResume bool
	for _, bc := range builtinCommands {
		if bc.name == "resume" {
			hasResume = true
			break
		}
	}
	if !hasResume {
		t.Fatal("expected built-in /resume command")
	}

	next, _ := m.submitInput("/resume")
	m = next.(Model)
	if s.state == stateBusy {
		t.Fatal("/resume must never be sent to agent as prompt text")
	}

	// 2. Unknown /command must not be sent silently to agent.
	next, _ = m.submitInput("/definitelynotacommand")
	m = next.(Model)
	if s.state == stateBusy {
		t.Fatal("unknown /command must not be sent silently to agent")
	}
	if m.overlay != overlayPicker {
		t.Fatalf("expected unknown command confirmation picker, got overlay=%d notice=%q", m.overlay, m.notice)
	}
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(strings.ToLower(view), "send as text") {
		t.Fatalf("expected 'send as text' option for unknown command:\n%s", view)
	}
	// Cancel it.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)

	// 3. Enter while connecting must not drop the prompt text.
	s.state = stateConnecting
	m.input.SetValue("hello while connecting")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.input.Value() == "" && len(s.queue) == 0 {
		t.Fatal("Enter while connecting cleared input without queuing it")
	}
}

func TestPhase1AllBuiltinsMatrix(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	states := []struct {
		name  string
		state sessState
	}{
		{"idle", stateIdle},
		{"busy", stateBusy},
		{"connecting", stateConnecting},
		{"exited", stateExited},
	}

	makeModel := func(t *testing.T, st sessState) (Model, *session, string) {
		root := t.TempDir()
		m := New(Options{CWD: root})
		m.width = 120
		m.height = 40
		m.dirs.open = false
		s := makeTestSession(1, "Matrix", "Antigravity", root, st, 120, 40)
		s.models = &acp.SessionModelState{
			CurrentModelID:  "m1",
			AvailableModels: []acp.ModelInfo{{ModelID: "m1", Name: "Model 1"}},
		}
		s.currentModel = "m1"
		s.modes = &acp.SessionModeState{
			CurrentModeID:  "default",
			AvailableModes: []acp.Mode{{ID: "default", Name: "Default"}},
		}
		s.currentMode = "default"
		s.blocks = []*block{{kind: blockAgent, text: "hello world"}}
		s.queue = []string{"pending"}
		m.sessions = []*session{s}
		m.mode = modeChat
		m.resizeViewports()
		return m, s, root
	}

	for _, bc := range builtinCommands {
		if bc.name == "quit" || bc.name == "close" {
			continue
		}
		for _, st := range states {
			// Skip testing submit-with-arg /model /mode against nil client — they handle nil client cleanly.
			t.Run(bc.name+"_"+st.name+"_enter_no_arg", func(t *testing.T) {
				m, _, _ := makeModel(t, st.state)
				m.input.SetValue("/" + bc.name)
				m.updateCompletions()
				if !m.slActive || len(m.slMatches) == 0 || m.slMatches[0].name != bc.name {
					t.Fatalf("expected /%s ranked first, got %+v", bc.name, m.slMatches)
				}
				next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
				m = next.(Model)
				if m.overlay == overlayPicker && m.pickerKind == pickerUnknownCmd {
					t.Fatalf("built-in /%s unexpectedly treated as unknown", bc.name)
				}
			})

			t.Run(bc.name+"_"+st.name+"_tab", func(t *testing.T) {
				m, _, _ := makeModel(t, st.state)
				m.input.SetValue("/" + bc.name)
				m.updateCompletions()
				next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
				m = next.(Model)
				if got, want := m.input.Value(), "/"+bc.name+" "; got != want {
					t.Fatalf("Tab on /%s: got %q, want %q", bc.name, got, want)
				}
			})

			t.Run(bc.name+"_"+st.name+"_mouse", func(t *testing.T) {
				m, _, _ := makeModel(t, st.state)
				m.input.SetValue("/" + bc.name)
				m.updateCompletions()
				popH := m.popupLines()
				bottomH := 1 + (m.composerInputHeight() + 2) + 1 // +1 queue bar
				popTop := (m.height - bottomH - 1) - popH + 1
				next, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 4, Y: popTop + 3})
				m = next.(Model)
				if m.overlay == overlayPicker && m.pickerKind == pickerUnknownCmd {
					t.Fatalf("mouse click on /%s treated as unknown", bc.name)
				}
			})

			t.Run(bc.name+"_"+st.name+"_typed_with_arg", func(t *testing.T) {
				m, _, _ := makeModel(t, st.state)
				arg := "sample"
				if bc.name == "queue" {
					arg = "clear"
				} else if bc.name == "export" {
					arg = "out.md"
				}
				next, _ := m.submitInput("/" + bc.name + " " + arg)
				m = next.(Model)
				if m.overlay == overlayPicker && m.pickerKind == pickerUnknownCmd {
					t.Fatalf("built-in /%s with arg treated as unknown", bc.name)
				}
			})
		}
	}

	// Colliding /agent:help bypasses built-in /help.
	t.Run("agent_prefix_bypasses_builtin", func(t *testing.T) {
		m, s, _ := makeModel(t, stateIdle)
		s.commands = []acp.AvailableCommand{{Name: "help", Description: "Agent help"}}
		m.input.SetValue("/help")
		m.updateCompletions()
		if len(m.slMatches) < 2 || !m.slMatches[0].builtin || m.slMatches[1].builtin {
			t.Fatalf("expected builtin then agent /help, got %+v", m.slMatches)
		}
		// Tab on agent row inserts /agent:help .
		m.slCursor = 1
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = next.(Model)
		if got := m.input.Value(); got != "/agent:help " {
			t.Fatalf("expected /agent:help on Tab for colliding agent cmd, got %q", got)
		}
	})

	// Tab switches focus to FILES even when prompt text is already typed (and no completion popup is active).
	t.Run("tab_switches_to_files_with_text", func(t *testing.T) {
		m, _, _ := makeModel(t, stateIdle)
		m.input.SetValue("check this file ")
		m.updateCompletions()
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = next.(Model)
		if !m.dirs.open || !m.dirs.focused {
			t.Fatalf("expected Tab with draft text to open and focus FILES, got open=%v focused=%v", m.dirs.open, m.dirs.focused)
		}
		if got := m.input.Value(); got != "check this file " {
			t.Fatalf("expected draft text preserved, got %q", got)
		}
	})
}
