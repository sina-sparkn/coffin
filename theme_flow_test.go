package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

func TestThemeFlowNavigationSaveAndCancel(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")

	m := newThemeFlow("dark", false, "unicode")
	m.width = 60
	if m.items[m.cursor].Name != "dark" {
		t.Fatalf("expected initial cursor on dark, got %q", m.items[m.cursor].Name)
	}

	// Render fits inside 60 columns and includes live preview.
	for _, line := range strings.Split(m.View().Content, "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Errorf("themeFlow line width %d exceeded 60: %q", w, line)
		}
	}

	// Down moves to next theme and Enter commits it.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m = next.(themeFlow)
	want := styles.ThemeCatalog()[2].Name
	if m.items[m.cursor].Name != want {
		t.Fatalf("expected cursor on %q, got %q", want, m.items[m.cursor].Name)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(themeFlow)
	if !m.done || m.cancelled || m.chosen != want || cmd == nil {
		t.Fatalf("expected enter to choose %q and quit, got %+v", want, m)
	}
	if m.View().Content != "" {
		t.Fatalf("expected transient picker cleared on finish, got %q", m.View().Content)
	}

	// Esc cancels cleanly without choosing.
	m2 := newThemeFlow("dark", false, "unicode")
	next, cmd = m2.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m2 = next.(themeFlow)
	if !m2.done || !m2.cancelled || m2.chosen != "" || cmd == nil {
		t.Fatalf("expected esc to cancel cleanly, got %+v", m2)
	}
}
