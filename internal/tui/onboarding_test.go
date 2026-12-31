package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/config"
	"coffin/internal/styles"
)

func TestOnboardingFullFlowAndPersistence(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	m := New(Options{CWD: t.TempDir(), Onboarding: true})
	m.width, m.height = 80, 24
	if m.mode != modeOnboarding || m.onboard.step != stepTheme {
		t.Fatalf("expected onboarding stepTheme, got mode=%d step=%d", m.mode, m.onboard.step)
	}

	// Capture rendered steps when COFFIN_CAPTURE_DIR is set.
	capDir := os.Getenv("COFFIN_CAPTURE_DIR")
	capStep := func(name string, w, h int) {
		m.width, m.height = w, h
		out := m.View().Content
		assertFitsTerminal(t, fmt.Sprintf("onboarding-%s %dx%d", name, w, h), out, w, h)
		if capDir != "" {
			_ = os.MkdirAll(capDir, 0o755)
			_ = os.WriteFile(filepath.Join(capDir, fmt.Sprintf("onboard_%s_%dx%d.txt", name, w, h)), []byte(stripTestANSI(out)), 0o644)
		}
	}

	// Check every step fits 60x24, 80x24, and 120x40.
	for _, sz := range []struct{ w, h int }{{60, 24}, {80, 24}, {120, 40}} {
		m.onboard.step = stepTheme
		capStep("1_theme", sz.w, sz.h)
		m.onboard.step = stepAgents
		capStep("2_agents", sz.w, sz.h)
		m.onboard.step = stepGuide
		capStep("3_guide", sz.w, sz.h)
		m.onboard.step = stepReady
		capStep("4_ready", sz.w, sz.h)
	}

	// Reset to step 1 and walk the full interactive flow.
	m.width, m.height = 80, 24
	m.onboard.step = stepTheme
	m.onboard.themeCursor = 0
	m.applyOnboardingTheme()

	// Move down to "ocean" and verify live theme preview updates immediately.
	oceanIdx := -1
	for i, info := range styles.ThemeCatalog() {
		if info.Name == "ocean" {
			oceanIdx = i
			break
		}
	}
	for i := 0; i < oceanIdx; i++ {
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
	}
	if m.cfg.Theme != "ocean" || m.theme.Name != "ocean" {
		t.Fatalf("expected live preview ocean, got cfg=%q theme=%q", m.cfg.Theme, m.theme.Name)
	}

	// Step 1 -> 2 -> 3 -> back to 2 -> 3 -> 4 -> finish.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.onboard.step != stepAgents {
		t.Fatalf("expected stepAgents, got %d", m.onboard.step)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.onboard.step != stepGuide {
		t.Fatalf("expected stepGuide, got %d", m.onboard.step)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	m = next.(Model)
	if m.onboard.step != stepAgents {
		t.Fatalf("expected b to step back to stepAgents, got %d", m.onboard.step)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.onboard.step != stepReady {
		t.Fatalf("expected stepReady, got %d", m.onboard.step)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.mode != modeLauncher || !m.cfg.Onboarded {
		t.Fatalf("expected finished onboarding in launcher with Onboarded=true, got mode=%d onboarded=%v", m.mode, m.cfg.Onboarded)
	}
	saved, err := config.Load(filepath.Join(cfgHome, "coffin", "config.json"))
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	if !saved.Onboarded || saved.Theme != "ocean" {
		t.Fatalf("expected saved onboarded=true theme=ocean, got %+v", saved)
	}
}

func TestOnboardingEscSkipsAndRevertsThemePreview(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	cfg := config.Default()
	cfg.Theme = "dark"
	m := New(Options{CWD: t.TempDir(), Config: &cfg, Onboarding: true})
	m.width, m.height = 80, 24

	// Preview a different theme, then Esc to skip.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.mode != modeLauncher || !m.cfg.Onboarded || m.cfg.Theme != "dark" {
		t.Fatalf("expected esc to skip, mark onboarded, and revert theme to dark, got mode=%d onboarded=%v theme=%q",
			m.mode, m.cfg.Onboarded, m.cfg.Theme)
	}

	// ASCII + NO_COLOR renders cleanly with no leaked color escapes.
	t.Setenv("NO_COLOR", "1")
	mASCII := New(Options{CWD: t.TempDir(), ASCII: true, Onboarding: true})
	mASCII.width, mASCII.height = 60, 24
	out := mASCII.View().Content
	assertFitsTerminal(t, "onboarding-ascii-nocolor 60x24", out, 60, 24)
	if strings.Contains(out, "\x1b[38;") || strings.Contains(out, "\x1b[48;") {
		t.Fatalf("expected no color escapes in NO_COLOR mode:\n%q", out)
	}
}
