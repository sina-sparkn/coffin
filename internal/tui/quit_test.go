package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCtrlCDoubleCheckAndFarewellBanner(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 100, 30
	s := makeTestSession(1, "AGY", "Antigravity", root, stateIdle, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat

	// First ctrl+c opens confirmation modal instead of quitting immediately.
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.overlay != overlayQuit || m.quitting || cmd != nil {
		t.Fatalf("expected first ctrl+c to open quit modal without quitting, overlay=%d quitting=%v", m.overlay, m.quitting)
	}
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "Quit Coffin") || !strings.Contains(view, "1 active session will be stopped") {
		t.Fatalf("unexpected quit modal:\n%s", view)
	}

	// Esc cancels quit confirmation.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.overlay != overlayNone || m.quitting {
		t.Fatalf("expected esc to cancel quit modal, overlay=%d quitting=%v", m.overlay, m.quitting)
	}

	// ctrl+c followed by ctrl+c confirms exit and populates farewell banner.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if !m.quitting || cmd == nil {
		t.Fatal("expected second ctrl+c to confirm exit with tea.Quit")
	}
	banner := stripTestANSI(m.Farewell())
	if !strings.Contains(banner, "▄▀▀▀▀") || !strings.Contains(banner, "Thanks for using Coffin!") || !strings.Contains(banner, "╱╱╱") {
		t.Fatalf("unexpected farewell banner:\n%s", banner)
	}

	// Verify random selection actually varies across draws.
	seen := make(map[string]bool)
	for i := 0; i < 40; i++ {
		seen[PickFarewell()] = true
	}
	if len(seen) < 3 {
		t.Fatalf("expected random farewell variation, got only %d distinct message(s)", len(seen))
	}
}
