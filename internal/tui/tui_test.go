package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/styles"
)

func TestLauncherAndStyles(t *testing.T) {
	m := New(Options{CWD: t.TempDir()})
	m.width = 100
	m.height = 30
	view := m.View().Content
	if !strings.Contains(view, "Not installed") && !strings.Contains(view, "Claude Code") {
		t.Fatalf("launcher view missing agents / collapsed section:\n%s", view)
	}
	// Expanding missing agents reveals uninstalled entries like Claude Code & OpenCode.
	m.showMissingAgents = true
	expanded := m.View().Content
	if !strings.Contains(expanded, "Claude Code") || !strings.Contains(expanded, "OpenCode") {
		t.Fatalf("expanded launcher view missing expected agents:\n%s", expanded)
	}

	m.launcherFilter.SetValue("gemini")
	m.filterCatalog()
	if len(m.filteredAgents) != 1 || m.filteredAgents[0].ShortName != "gemini" {
		t.Fatalf("unexpected filter result: %+v", m.filteredAgents)
	}

	th := styles.Default()
	diff := th.RenderDiff("main.go", "a\nسلام دنیا\n", "a\nسلام جهان\n", 14)
	if !utf8.ValidString(diff) {
		t.Fatalf("RenderDiff produced invalid UTF-8: %q", diff)
	}
}

func TestPermissionModalRenderAndDropOnClose(t *testing.T) {
	th := styles.Default()
	old := "fmt.Println(1)"
	p := &permRequest{
		sessionIdx: 1,
		opts: []acp.PermissionOption{
			{OptionID: "allow", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "deny", Name: "Reject", Kind: "reject_once"},
		},
		toolCall: acp.ToolCall{
			ToolCallID: "t1",
			Title:      "Edit main.go",
			Kind:       "edit",
			Content:    []acp.ToolCallContent{{Type: "diff", Path: "main.go", OldText: &old, NewText: "fmt.Println(2)"}},
		},
		reply: make(chan acp.RequestPermissionOutcome, 1),
	}
	out := renderPermissionModal(th, p, 2, 100, 30)
	if !strings.Contains(strings.ToUpper(out), "PERMISSION REQUIRED") || !strings.Contains(out, "1/2") || !strings.Contains(out, "Allow once") || !strings.Contains(out, "[a]") {
		t.Fatalf("unexpected permission modal:\n%s", out)
	}

	m := New(Options{CWD: t.TempDir()})
	m.permQueue = []*permRequest{p}
	m.overlay = overlayPermission
	m.dropPermissionsForSession(1)
	if m.overlay != overlayNone || len(m.permQueue) != 0 {
		t.Fatalf("expected permission overlay cleared on session drop")
	}
	outcome := <-p.reply
	if outcome.Outcome != "cancelled" {
		t.Fatalf("expected cancelled outcome, got %+v", outcome)
	}
}

func TestNarrowHeaderAndWrapText(t *testing.T) {
	th := styles.Default()
	header := th.RenderHeader(36, "very/long/project/dir • feature/branch • mode • 99% • ctrl+d open")
	if w := lipgloss.Width(header); w > 36 {
		t.Fatalf("header width %d exceeded terminal width 36: %q", w, header)
	}

	wrapped := wrapText("    indented line with spaces\nhttps://example.com/averylongsegmentwithoutanyspaces", 20)
	if !strings.HasPrefix(wrapped, "    indented") {
		t.Fatalf("wrapText destroyed leading indentation: %q", wrapped)
	}
	if !strings.Contains(wrapped, "\n") {
		t.Fatalf("wrapText failed to break long token: %q", wrapped)
	}
}

func TestLauncherCtrlNAndHistoryRecall(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	next, _ := m.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	m2 := next.(Model)
	if m2.launcherCursor != 1 {
		t.Fatalf("expected ctrl+n in launcher to move cursor to 1, got %d", m2.launcherCursor)
	}

	m2.promptHist.Append("first prompt")
	m2.promptHist.Append("second prompt")
	m2.input.SetValue("draft")
	m2.recallHistory(-1)
	if got := m2.input.Value(); got != "second prompt" {
		t.Fatalf("expected 'second prompt', got %q", got)
	}
	m2.recallHistory(-1)
	if got := m2.input.Value(); got != "first prompt" {
		t.Fatalf("expected 'first prompt', got %q", got)
	}
	m2.recallHistory(1)
	m2.recallHistory(1)
	if got := m2.input.Value(); got != "draft" {
		t.Fatalf("expected draft restored, got %q", got)
	}
}

func TestDirFinderNavigationAndHelpShortcut(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	if err := os.Mkdir(alpha, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(beta, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Mkdir(filepath.Join(root, ".git"), 0o755) // must stay hidden
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: root})
	m.width = 110
	m.height = 30
	// Folder viewfinder is hidden on the launcher until explicitly opened with tab / ctrl+b.
	if strings.Contains(m.View().Content, "FILES") {
		t.Fatalf("expected FILES panel hidden by default on launcher:\n%s", m.View().Content)
	}

	// Focus & open dir finder with tab.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if !m.dirs.open || !m.dirs.focused {
		t.Fatal("expected tab to open and focus directory finder")
	}
	view := m.View().Content
	if !strings.Contains(view, "FILES") || !strings.Contains(view, "alpha") || !strings.Contains(view, "beta") || !strings.Contains(view, "main.go") {
		t.Fatalf("expected left file & directory finder in launcher view:\n%s", view)
	}
	// Default unicode mode avoids Nerd Font PUA glyphs (no tofu boxes).
	if strings.Contains(view, defaultDirGlyph) || strings.Contains(view, fileExtIcons[".go"].glyph) {
		t.Fatalf("expected Nerd Font glyphs opt-in, not enabled by default:\n%s", view)
	}
	// Opt-in nerd mode renders devblackops glyphs.
	nerdCfg := m.cfg
	nerdCfg.Icons = "nerd"
	mNerd := New(Options{CWD: root, Config: &nerdCfg})
	mNerd.width = 110
	mNerd.height = 30
	mNerd.dirs.open = true
	nerdView := mNerd.View().Content
	if !strings.Contains(nerdView, defaultDirGlyph) || !strings.Contains(nerdView, fileExtIcons[".go"].glyph) {
		t.Fatalf("expected opt-in nerd icon mode to render folder and Go glyphs:\n%s", nerdView)
	}
	if strings.Contains(view, ".git") {
		t.Fatalf("expected .git hidden from directory finder")
	}

	// Filter to beta, enter to switch cwd.
	m.dirs.filter.SetValue("bet")
	m.dirs.applyFilter()
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.cwd != beta {
		t.Fatalf("expected cwd switched to %q, got %q", beta, m.cwd)
	}

	// Backspace on empty filter goes back up to root.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = next.(Model)
	if m.cwd != root {
		t.Fatalf("expected backspace to go up to %q, got %q", root, m.cwd)
	}

	// ctrl+g opens shortcut help overlay and includes directory shortcuts.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.overlay != overlayHelp {
		t.Fatalf("expected ctrl+g to open help overlay")
	}
	help := m.View().Content
	if !strings.Contains(help, "ctrl+b") || !strings.Contains(help, "shift+tab") {
		t.Fatalf("help overlay missing directory finder shortcuts:\n%s", help)
	}

	// Close help, toggle dir finder off with ctrl+b.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.dirs.open || m.dirWidth() != 0 {
		t.Fatalf("expected ctrl+b to collapse directory finder")
	}

	// Pressing tab at 80 cols must auto-open and focus DIRS.
	m.width = 80
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if !m.dirs.open || !m.dirs.focused || m.dirWidth() == 0 {
		t.Fatalf("expected tab at 80 cols to auto-open and focus DIRS (open=%v focused=%v w=%d)", m.dirs.open, m.dirs.focused, m.dirWidth())
	}

	// On a tiny terminal (<64 cols), tab gives a visible notice instead of silence.
	m.width = 50
	m.dirs.focused = false
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if !strings.Contains(m.notice, "too narrow") {
		t.Fatalf("expected narrow-terminal notice, got %q", m.notice)
	}
}

func TestLoadingBarAndShimmer(t *testing.T) {
	m := New(Options{CWD: t.TempDir()})
	m.width = 90
	m.height = 30
	s := &session{
		id:           1,
		state:        stateBusy,
		busySince:    time.Now().Add(-1500 * time.Millisecond),
		thinking:     true,
		followBottom: true,
		vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(10)),
	}
	m.spinFrame = 25
	bar := m.viewLoadingBar(s, m.width)
	plain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(bar, "")
	if len(plain) < 18 || !strings.HasPrefix(plain, "  ") || !strings.Contains(plain, "1s") || strings.Contains(plain, "\n") {
		t.Fatalf("expected inline Crush 15-cell anim line aligned to col 2 with elapsed timer, got:\n%q", plain)
	}
	s.renderedBody = "  hello"
	m.applyViewportContent(s)
	vpPlain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s.vp.View(), "")
	vpLines := strings.Split(vpPlain, "\n")
	if len(vpLines) < 3 || strings.TrimRight(vpLines[0], " ") != "  hello" || strings.TrimSpace(vpLines[1]) != "" || !strings.HasPrefix(vpLines[2], "  ") || !strings.Contains(vpLines[2], "1s") {
		t.Fatalf("expected loading anim inline right below user message, got:\n%q", vpPlain)
	}
	if w := lipgloss.Width(bar); w > m.width {
		t.Fatalf("loading bar width %d exceeded terminal width %d", w, m.width)
	}
	if got := m.viewLoadingBar(&session{state: stateIdle}, m.width); got != "" {
		t.Fatalf("expected empty loading bar when idle, got %q", got)
	}
}

func TestCancellingNoticeClears(t *testing.T) {
	m := New(Options{CWD: t.TempDir()})
	s := &session{id: 1, state: stateBusy, vp: viewport.New(viewport.WithWidth(60), viewport.WithHeight(10))}
	m.sessions = []*session{s}
	m.setNotice("cancelling turn…")

	// Prompt done must clear "cancelling turn…" immediately.
	next, _ := m.handlePromptDone(promptDoneMsg{sessionID: 1, stop: "cancelled"})
	m = next.(Model)
	if m.notice != "" {
		t.Fatalf("expected cancelling notice cleared on prompt done, got %q", m.notice)
	}

	// Auto-clear ignores stale sequence numbers and clears the active one.
	m.setNotice("temp")
	staleSeq := m.noticeSeq - 1
	next, _ = m.Update(clearNoticeMsg{seq: staleSeq})
	m = next.(Model)
	if m.notice != "temp" {
		t.Fatalf("stale clearNoticeMsg cleared active notice: %q", m.notice)
	}
	next, _ = m.Update(clearNoticeMsg{seq: m.noticeSeq})
	m = next.(Model)
	if m.notice != "" {
		t.Fatalf("expected active notice cleared, got %q", m.notice)
	}
}
