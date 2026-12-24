package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTabBarSpacingShortcutClickAndAltArrows(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 100, 30
	s1 := makeTestSession(1, "agy", "Antigravity", root, stateIdle, 100, 30)
	s2 := makeTestSession(2, "codex", "Codex", root, stateIdle, 100, 30)
	m.sessions = []*session{s1, s2}
	m.activeIdx = 0
	m.mode = modeChat
	m.resizeViewports()

	view := stripTestANSI(m.View().Content)
	lines := strings.Split(view, "\n")
	if len(lines) != m.height {
		t.Fatalf("expected height %d, got %d", m.height, len(lines))
	}
	// Row 1 must be blank spacer between header (row 0) and tab bar (row 2).
	if strings.TrimSpace(lines[1]) != "" {
		t.Fatalf("expected blank spacer above tab bar, got %q", lines[1])
	}
	if !strings.Contains(lines[2], "1:agy") || !strings.Contains(lines[2], "2:codex") {
		t.Fatalf("expected tabs on row 2, got %q", lines[2])
	}
	if strings.Contains(lines[2], "alt+") {
		t.Fatalf("expected no shortcut hints on tab bar row, got %q", lines[2])
	}
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, "alt+1..2") {
		t.Fatalf("expected tab shortcut hint in bottom bar, got %q", footer)
	}

	// Clicking tab 2 switches activeIdx to 1.
	_, spans := m.tabBarLayout()
	if len(spans) != 2 {
		t.Fatalf("expected 2 tab spans, got %+v", spans)
	}
	next, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: spans[1].startX + 1, Y: 2})
	m = next.(Model)
	if m.activeIdx != 1 {
		t.Fatalf("expected clicking tab 2 to select index 1, got %d", m.activeIdx)
	}

	// Mouse wheel up on tab bar row cycles back to tab 1.
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp, X: 2, Y: 2})
	m = next.(Model)
	if m.activeIdx != 0 {
		t.Fatalf("expected wheel up on tab bar to select index 0, got %d", m.activeIdx)
	}

	// alt+right / alt+left switch tabs.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	m = next.(Model)
	if m.activeIdx != 1 {
		t.Fatalf("expected alt+right to select index 1, got %d", m.activeIdx)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	m = next.(Model)
	if m.activeIdx != 0 {
		t.Fatalf("expected alt+left to select index 0, got %d", m.activeIdx)
	}
}
