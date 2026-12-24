package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/bubbles/v2/viewport"
	"coffin/internal/agents"
	"coffin/internal/store"
)

func TestDatabaseErrorsPropagateInTUI(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	db, err := store.Open(filepath.Join(t.TempDir(), "fail.db"))
	if err != nil {
		t.Fatal(err)
	}
	pk, err := db.CreateSession("Original Title", "Claude Code", "claude.com", "s-1", "/tmp/proj", "claude-agent-acp")
	if err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: t.TempDir(), DB: db})
	m.width = 100
	m.height = 30
	s := &session{
		id:           1,
		agent:        agents.Agent{Name: "Claude Code", ShortName: "claude", Identity: "claude.com"},
		sessionPK:    pk,
		title:        "Original Title",
		cwd:          t.TempDir(),
		state:        stateIdle,
		autoTitled:   true,
		toolIndex:    make(map[string]uint64),
		terminals:    make(map[string]string),
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(15)),
	}
	m.sessions = []*session{s}
	m.mode = modeChat

	// Populate sessions modal, then close DB to force real SQLite failures on every mutation.
	m.openSessionsModal()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// 1. Failed rename in sessions modal must NOT report success or mutate title.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	m = next.(Model)
	m.sessRename.SetValue("Should Fail")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if !strings.Contains(m.notice, "rename failed") {
		t.Fatalf("expected rename failed notice, got %q", m.notice)
	}
	if s.title != "Original Title" || m.savedSessions[0].Title != "Original Title" {
		t.Fatalf("title mutated despite DB failure: session=%q saved=%q", s.title, m.savedSessions[0].Title)
	}

	// 2. Failed delete in sessions modal must NOT report success or drop row.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m = next.(Model)
	if !strings.Contains(m.notice, "delete failed") {
		t.Fatalf("expected delete failed notice, got %q", m.notice)
	}
	if len(m.savedSessions) != 1 {
		t.Fatalf("expected row preserved after failed delete, got %d", len(m.savedSessions))
	}

	// 3. Failed /rename slash command must NOT mutate active session title.
	m.overlay = overlayNone
	next, _ = m.submitInput("/rename Broken")
	m = next.(Model)
	if !strings.Contains(m.notice, "rename failed") || s.title != "Original Title" {
		t.Fatalf("expected /rename failure preserved title, got notice=%q title=%q", m.notice, s.title)
	}
}
