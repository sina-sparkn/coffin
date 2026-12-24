package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/config"
)

func TestFuzzyRankingAndRelativeTime(t *testing.T) {
	items := []string{"internal/styles/tokens.go", "internal/tui/chat.go", "cmd/chat/main.go", "README.md"}
	got := rankFuzzy(items, "tchat", func(s string) string { return s })
	if len(got) == 0 || got[0] != "internal/tui/chat.go" {
		t.Fatalf("expected internal/tui/chat.go ranked first for 'tchat', got %v", got)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if r := formatTimestamp(now); r != "just now" {
		t.Fatalf("expected 'just now', got %q", r)
	}
	fiveMin := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	if r := formatTimestamp(fiveMin); r != "5m ago" {
		t.Fatalf("expected '5m ago', got %q", r)
	}
}

func TestThinkingSettingsAndSideBySideDiff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 120, 40
	s := makeTestSession(1, "AGY", "Antigravity", root, stateIdle, 120, 40)
	s.thoughtLevels = &acp.SessionThoughtState{
		CurrentLevelID: "high",
		AvailableLevels: []acp.ConfigOptionValue{
			{Value: "low", Name: "Low"},
			{Value: "high", Name: "High"},
			{Value: "xhigh", Name: "Extra"},
		},
	}
	s.currentThoughtLevel = "high"
	s.changes = make(map[string]*fileChange)
	s.recordFileChange(&acp.FileWriteSnapshot{Path: "a.go", Existed: true, OldContent: "old\n", NewContent: "new\n"})
	m.sessions = []*session{s}
	m.mode = modeChat

	// /thinking opens thinking picker.
	next, _ := m.submitInput("/thinking")
	m = next.(Model)
	if m.overlay != overlayPicker || m.pickerKind != pickerThinking {
		t.Fatalf("expected thinking picker, got overlay=%d kind=%d", m.overlay, m.pickerKind)
	}
	if !strings.Contains(stripTestANSI(m.View().Content), "THINKING") {
		t.Fatal("expected THINKING badge in picker")
	}

	// /settings opens settings modal and toggles theme live + persists config.
	next, _ = m.submitInput("/settings")
	m = next.(Model)
	if m.overlay != overlaySettings {
		t.Fatalf("expected settings overlay, got %d", m.overlay)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.cfg.Theme != "dark" {
		t.Fatalf("expected theme cycled auto->dark, got %q", m.cfg.Theme)
	}
	loaded, err := config.Load(filepath.Join(config.Path()))
	if err != nil || loaded.Theme != "dark" {
		t.Fatalf("expected persisted theme=dark, got %+v err=%v", loaded, err)
	}

	// Side-by-side diff toggle in /changes.
	m.openChangesModal()
	next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	m = next.(Model)
	if !m.changesSideBySide {
		t.Fatal("expected 'd' to toggle side-by-side diff")
	}
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "before: a.go") || !strings.Contains(view, "after: a.go") {
		t.Fatalf("expected side-by-side diff columns:\n%s", view)
	}
}
