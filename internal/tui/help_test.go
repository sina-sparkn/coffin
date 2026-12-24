package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
)

func TestHelpModalTabsScrollAndBounds(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	s := makeTestSession(1, "AGY", "Antigravity", root, stateIdle, 80, 24)
	s.commands = []acp.AvailableCommand{
		{Name: "help", Description: "Agent help"},
		{Name: "compact", Description: "Compact conversation"},
	}
	m.sessions = []*session{s}
	m.mode = modeChat
	m.cfg.Keybindings.Palette = "ctrl+p"

	m.openHelpModal()
	for _, sz := range []struct{ w, h int }{{80, 24}, {120, 40}, {200, 50}} {
		m.width, m.height = sz.w, sz.h
		m.resizeViewports()
		for _, tab := range []helpTab{helpTabOverview, helpTabKeys, helpTabCommands, helpTabAgent} {
			m.helpTab = tab
			m.helpScroll = 0
			out := m.View().Content
			assertFitsTerminal(t, "help", out, sz.w, sz.h)
			plain := stripTestANSI(out)
			switch tab {
			case helpTabOverview:
				if !strings.Contains(plain, "ctrl+p") || !strings.Contains(plain, "/agent:cmd") {
					t.Fatalf("overview missing live keybinding or /agent:cmd:\n%s", plain)
				}
			case helpTabKeys:
				if !strings.Contains(plain, "GLOBAL") {
					t.Fatalf("keys tab missing GLOBAL section:\n%s", plain)
				}
			case helpTabCommands:
				if !strings.Contains(plain, "/resume") || !strings.Contains(plain, "/thinking") {
					t.Fatalf("commands tab missing registry commands:\n%s", plain)
				}
				if sz.h >= 40 && !strings.Contains(plain, "/settings") {
					t.Fatalf("commands tab at %dx%d missing /settings:\n%s", sz.w, sz.h, plain)
				}
			case helpTabAgent:
				if !strings.Contains(plain, "/compact") || !strings.Contains(plain, "builtin name") {
					t.Fatalf("agent tab missing commands or collision hint:\n%s", plain)
				}
			}
		}
	}

	// Tab key cycles tabs and down arrow scrolls.
	m.width, m.height = 80, 24
	m.helpTab = helpTabOverview
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if m.helpTab != helpTabKeys {
		t.Fatalf("expected tab to switch to Keys, got %d", m.helpTab)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.helpScroll != 1 {
		t.Fatalf("expected down to scroll help, got %d", m.helpScroll)
	}
	// Esc closes help.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.overlay != overlayNone {
		t.Fatalf("expected esc to close help, got %d", m.overlay)
	}
}
