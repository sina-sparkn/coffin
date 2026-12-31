package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/store"
	"coffin/internal/styles"
)

func TestTooSmallStateAndQuit(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	m = next.(Model)

	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "too small") || !strings.Contains(view, "50x14") {
		t.Fatalf("expected truthful too-small state naming 50x14:\n%s", view)
	}
	// q exits cleanly from too-small state.
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = next.(Model)
	if !m.quitting || cmd == nil {
		t.Fatal("expected q to quit from too-small state")
	}
}

func TestFloor60x24AndFooterHelpAnchor(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()

	for _, sz := range []struct{ w, h int }{{60, 24}, {80, 24}, {120, 40}} {
		m := New(Options{CWD: root})
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
		m = next.(Model)

		lv := m.View().Content
		assertFitsTerminal(t, "launcher", lv, sz.w, sz.h)
		lLines := strings.Split(stripTestANSI(lv), "\n")
		if last := lLines[len(lLines)-1]; !strings.Contains(last, "^g help") {
			t.Errorf("launcher %dx%d footer dropped help anchor: %q", sz.w, sz.h, last)
		}

		s := makeTestSession(1, "Floor", "Antigravity", root, stateIdle, sz.w, sz.h)
		s.blocks = []*block{
			{kind: blockUser, text: "Test narrow floor"},
			{kind: blockAgent, text: "Everything stays legible and anchored."},
		}
		m.sessions = []*session{s}
		m.mode = modeChat
		m.resizeViewports()

		cv := m.View().Content
		assertFitsTerminal(t, "chat", cv, sz.w, sz.h)
		cLines := strings.Split(stripTestANSI(cv), "\n")
		if last := cLines[len(cLines)-1]; !strings.Contains(last, "^g help") {
			t.Errorf("chat %dx%d footer dropped help anchor: %q", sz.w, sz.h, last)
		}
	}
}

func TestBackgroundColorAndKeyboardEnhancementsAndProgramStatus(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	m.width, m.height = 100, 30

	// Real cursor should be present on focused launcher filter.
	if m.View().Cursor == nil {
		t.Fatal("expected real terminal cursor on focused launcher filter")
	}

	// Default auto theme updates when BackgroundColorMsg reports light.
	next, _ := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#FFFFFF")})
	m = next.(Model)
	if m.theme.Name != "light" {
		t.Fatalf("expected auto theme to switch to light on light BackgroundColorMsg, got %q", m.theme.Name)
	}

	// Keyboard enhancements toggle shift+enter hint in help modal.
	m.openHelpModal()
	m.helpTab = helpTabKeys
	noDisambig := stripTestANSI(m.viewHelpModal())
	if strings.Contains(noDisambig, "shift+enter") {
		t.Fatalf("should not advertise shift+enter before key disambiguation is reported:\n%s", noDisambig)
	}
	next, _ = m.Update(tea.KeyboardEnhancementsMsg{Flags: 1})
	m = next.(Model)
	withDisambig := stripTestANSI(m.viewHelpModal())
	if !strings.Contains(withDisambig, "shift+enter") {
		t.Fatalf("expected shift+enter advertised once key disambiguation is supported:\n%s", withDisambig)
	}

	// ProgramStatus reports blocked on permission overlay and working when busy.
	m.overlay = overlayPermission
	m.permQueue = []*permRequest{{shownAt: time.Now(), toolCall: acp.ToolCall{Title: "cmd"}}}
	ps := m.View().ProgramStatus
	if ps == nil || ps.State != tea.ProgramStateBlocked {
		t.Fatalf("expected ProgramStateBlocked on permission overlay, got %+v", ps)
	}
	m.overlay = overlayNone
	m.permQueue = nil
	s := makeTestSession(1, "Work", "Antigravity", t.TempDir(), stateBusy, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat
	ps = m.View().ProgramStatus
	if ps == nil || ps.State != tea.ProgramStateWorking {
		t.Fatalf("expected ProgramStateWorking when session is busy, got %+v", ps)
	}
	if m.View().Cursor == nil {
		t.Fatal("expected real terminal cursor on focused chat composer")
	}
}

func TestCtrlCIdleExitsImmediately(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	m.width, m.height = 80, 24
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if !m.quitting || cmd == nil {
		t.Fatal("expected idle launcher ctrl+c to exit immediately without confirmation modal")
	}
}

func TestErrorNoticePersistsAndLogsInNoticesModal(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m := New(Options{CWD: t.TempDir()})
	m.width, m.height = 80, 24

	// Error notices do not auto-clear (return nil tick cmd).
	cmd := m.setNoticeKind(styles.BadgeKindError, "connection lost")
	if cmd != nil {
		t.Fatal("expected error notice to stay persistent (no auto-clear tick)")
	}
	_ = m.setNoticeKind(styles.BadgeKindInfo, "saved settings")
	if len(m.notices) != 2 {
		t.Fatalf("expected 2 logged notices, got %d", len(m.notices))
	}
	m.overlay = overlayNotices
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "Message Log") || !strings.Contains(view, "connection lost") || !strings.Contains(view, "saved settings") {
		t.Fatalf("unexpected notices modal:\n%s", view)
	}
}

func TestPermissionModalNoDuplicateCWDAndNoBorderCollision(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 80, 24
	s := makeTestSession(1, "Perm", "Antigravity", root, stateAsking, 80, 24)
	m.sessions = []*session{s}
	m.mode = modeChat
	m.permQueue = []*permRequest{{
		shownAt: time.Now(),
		cwd:     root,
		opts: []acp.PermissionOption{
			{OptionID: "a", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "s", Name: "Allow for session", Kind: "allow_session"},
			{OptionID: "r", Name: "Reject", Kind: "reject_once"},
		},
		toolCall: acp.ToolCall{
			Title:    "Run command",
			Kind:     "execute",
			RawInput: map[string]any{"command": "go test ./...", "cwd": root},
		},
	}}
	m.overlay = overlayPermission
	modal := stripTestANSI(renderPermissionModal(m.theme, m.permQueue[0], 1, 80, 24))
	if strings.Count(modal, "cwd:") != 1 {
		t.Fatalf("expected cwd: label printed once (not duplicated from RawInput):\n%s", modal)
	}
	if mh := lipgloss.Height(modal); mh > 20 {
		t.Fatalf("expected permission modal height <= 20 on 80x24 so it clears composer, got %d:\n%s", mh, modal)
	}
	full := stripTestANSI(m.View().Content)
	if strings.Contains(full, "╭─╰") || strings.Contains(full, "╯─╮") {
		t.Fatalf("permission modal collided with composer border:\n%s", full)
	}
}

func TestMarkdownRendererResizesWithAutoOpenedFiles(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 120, 40
	m.sidebarOpen = true
	m.dirs.open = true
	s := makeTestSession(1, "Wrap", "Antigravity", root, stateIdle, 120, 40)
	s.appendBlock(&block{
		kind: blockAgent,
		text: "Sure! Let me inspect `internal/tui/chat.go` and align the columns cleanly without clipping the right edge.",
	})
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	if m.mdWidth != m.chatWidth() {
		t.Fatalf("expected markdown renderer width %d to match chatWidth %d", m.mdWidth, m.chatWidth())
	}
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "without clipping the right") || !strings.Contains(view, "edge.") {
		t.Fatalf("expected full assistant sentence wrapped without right-edge clipping:\n%s", view)
	}
}

func TestThemePickerLivePreviewRevertAndSave(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	m := New(Options{CWD: t.TempDir()})
	m.width, m.height = 100, 30
	m.cfg.Theme = "dark"
	m.rebuildTheme()
	s := makeTestSession(1, "Theme", "Antigravity", t.TempDir(), stateIdle, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat

	next, _ := m.submitInput("/theme")
	m = next.(Model)
	if m.overlay != overlayPicker || m.pickerKind != pickerTheme {
		t.Fatalf("expected /theme to open theme picker, got overlay=%d kind=%d", m.overlay, m.pickerKind)
	}
	// Move down to preview the next theme live.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.cfg.Theme == "dark" {
		t.Fatalf("expected moving cursor in /theme picker to preview another theme live, still %q", m.cfg.Theme)
	}
	// Esc reverts back to previous theme.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.cfg.Theme != "dark" || m.theme.Name != "dark" {
		t.Fatalf("expected esc to revert theme to dark, got cfg=%q theme=%q", m.cfg.Theme, m.theme.Name)
	}
	// Direct /theme ocean switches and persists.
	next, _ = m.submitInput("/theme ocean")
	m = next.(Model)
	if m.cfg.Theme != "ocean" || m.theme.Name != "ocean" {
		t.Fatalf("expected /theme ocean applied, got cfg=%q theme=%q", m.cfg.Theme, m.theme.Name)
	}
}

func TestCtrlOActivityFoldingAndExpand(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 100, 30
	s := makeTestSession(1, "Activity", "Antigravity", root, stateIdle, 100, 30)
	// Previous turn with interleaved assistant narration between tool calls.
	s.appendBlock(&block{kind: blockUser, text: "First prompt"})
	s.appendBlock(&block{kind: blockThought, text: "Thinking about turn one"})
	s.appendBlock(&block{kind: blockAgent, text: "Let me inspect file A first."})
	s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{ToolCallID: "t0", Title: "Read a.go", Kind: "read", Status: "completed"}})
	s.appendBlock(&block{kind: blockAgent, text: "Turn one final answer."})
	// Second turn with thought + 3 tools (1 failed).
	s.appendBlock(&block{kind: blockUser, text: "Fix the parser bug"})
	s.appendBlock(&block{kind: blockThought, text: "Let me trace lexer tokens first."})
	s.appendBlock(&block{kind: blockAgent, text: "Checking lexer before editing parser."})
	s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{ToolCallID: "t1", Title: "Read lexer.go", Kind: "read", Status: "completed"}})
	s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{ToolCallID: "t2", Title: "Edit parser.go", Kind: "edit", Status: "completed"}})
	s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{ToolCallID: "t3", Title: "go test ./...", Kind: "execute", Status: "failed",
		Content: []acp.ToolCallContent{{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "FAIL TestParse"}}}}})
	s.appendBlock(&block{kind: blockAgent, text: "Fixed the parser bug."})
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	folded := stripTestANSI(m.View().Content)
	for _, want := range []string{"First prompt", "Turn one final answer.", "Fix the parser bug", "Fixed the parser bug.", "1 thought", "3 tools", "1 failed", "1 note", "^o expand"} {
		if !strings.Contains(folded, want) {
			t.Fatalf("folded view missing %q:\n%s", want, folded)
		}
	}
	for _, hidden := range []string{"Thinking about turn one", "Let me inspect file A first.", "Read a.go", "Let me trace lexer tokens", "Checking lexer before editing parser.", "FAIL TestParse"} {
		if strings.Contains(folded, hidden) {
			t.Fatalf("expected %q folded in BOTH previous and current turns:\n%s", hidden, folded)
		}
	}

	// Press ^o to expand everything across ALL turns inline.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = next.(Model)
	expanded := stripTestANSI(s.renderedBody)
	for _, want := range []string{"Thinking about turn one", "Let me inspect file A first.", "Read a.go", "Let me trace lexer tokens", "Checking lexer before editing parser.", "FAIL TestParse"} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("expected ^o to expand %q across previous and current turns:\n%s", want, expanded)
		}
	}

	// Press ^o again (even while FILES is focused!) to fold cleanly back.
	m.dirs.open = true
	m.dirs.focused = true
	next, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = next.(Model)
	refolded := stripTestANSI(m.View().Content)
	if !strings.Contains(refolded, "1 thought") || strings.Contains(refolded, "Let me trace lexer tokens") || strings.Contains(refolded, "Let me inspect file A first.") {
		t.Fatalf("expected second ^o (even with FILES focused) to fold all turns back:\n%s", refolded)
	}
}

func TestCtrlOWorksOnResumedAndPreviousChats(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	db, err := store.Open(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	pk, err := db.CreateSession("Previous Chat", "Antigravity", "antigravity.google", "agent-sess-1", root, "agy acp")
	if err != nil {
		t.Fatal(err)
	}
	m := New(Options{CWD: root, DB: db})
	m.width, m.height = 100, 30

	orig := makeTestSession(1, "Previous Chat", "Antigravity", root, stateIdle, 100, 30)
	orig.sessionPK = pk
	m.persistBlock(orig, orig.appendBlock(&block{kind: blockUser, text: "Check build"}))
	m.persistBlock(orig, orig.appendBlock(&block{kind: blockThought, text: "Checking build logs first"}))
	m.persistBlock(orig, orig.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{
		ToolCallID: "t-fail",
		Title:      "go build ./...",
		Kind:       "execute",
		Status:     "failed",
		Content:    []acp.ToolCallContent{{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "undefined: boom"}}},
	}}))
	m.persistBlock(orig, orig.appendBlock(&block{kind: blockAgent, text: "Found a compile error."}))

	// Load back through blockFromStoredMessage (same path as launchSession resume).
	msgs, err := db.LoadMessages(pk, 100)
	if err != nil {
		t.Fatal(err)
	}
	resumed := makeTestSession(2, "Previous Chat", "Antigravity", root, stateIdle, 100, 30)
	resumed.sessionPK = pk
	for _, msg := range msgs {
		b := blockFromStoredMessage(msg)
		b.id = msg.BlockID
		resumed.blocks = append(resumed.blocks, b)
	}

	// Second open tab verifies toggling ^o also updates inactive/previous tabs.
	other := makeTestSession(3, "Current Tab", "Antigravity", root, stateIdle, 100, 30)
	other.appendBlock(&block{kind: blockUser, text: "Hi"})
	m.sessions = []*session{resumed, other}
	m.activeIdx = 1 // viewing "Current Tab"
	m.mode = modeChat
	m.resizeViewports()
	m.refreshViewport(resumed)
	resumed.dirty = false

	// Toggle ^o while on "Current Tab", then switch back to resumed tab.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = next.(Model)
	if !resumed.dirty {
		t.Fatal("expected inactive resumed tab marked dirty on ^o toggle")
	}
	m.switchTab(-1)
	expanded := stripTestANSI(m.View().Content)
	if !strings.Contains(expanded, "Checking build logs first") || !strings.Contains(expanded, "undefined: boom") || !strings.Contains(expanded, "× go build") {
		t.Fatalf("expected resumed chat to preserve and expand thought + failed tool details:\n%s", expanded)
	}

	// Press ^o again on resumed chat to fold back to 1 summary line.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = next.(Model)
	folded := stripTestANSI(m.View().Content)
	if !strings.Contains(folded, "1 thought") || !strings.Contains(folded, "1 failed") || strings.Contains(folded, "undefined: boom") {
		t.Fatalf("expected ^o to fold resumed chat back cleanly:\n%s", folded)
	}
}

func TestChatBottomAlignsWithFilesBorder(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width, m.height = 120, 30
	m.dirs.open = true
	m.dirs.reload()
	s := makeTestSession(1, "Align", "Antigravity", root, stateIdle, m.chatWidth(), m.chatHeight())
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, "- line filler")
	}
	lines = append(lines, "- final reply line")
	s.appendBlock(&block{kind: blockAgent, text: strings.Join(lines, "\n")})
	s.followBottom = true
	m.sessions = []*session{s}
	m.mode = modeChat
	m.resizeViewports()

	view := stripTestANSI(m.View().Content)
	rows := strings.Split(view, "\n")
	borderRow := -1
	for i, r := range rows {
		if strings.HasPrefix(r, "╰") && strings.Contains(r, "╯") && i < len(rows)-6 {
			borderRow = i
			break
		}
	}
	if borderRow < 0 {
		t.Fatalf("expected FILES bottom border row in view:\n%s", view)
	}
	afterBorder := strings.TrimSpace(rows[borderRow][strings.Index(rows[borderRow], "╯")+len("╯"):])
	if afterBorder != "" {
		t.Fatalf("expected chat text and scrollbar to stop above FILES bottom border, got %q on row %d", afterBorder, borderRow)
	}
	if !strings.Contains(rows[borderRow-1], "final reply line") {
		t.Fatalf("expected final chat line directly above FILES bottom border, got row %d=%q", borderRow-1, rows[borderRow-1])
	}
}

func TestUnicodeAndCJKTruncation(t *testing.T) {
	th := styles.Default()
	got := th.Truncate("こんにちは世界", 7)
	if w := lipgloss.Width(got); w > 7 {
		t.Fatalf("CJK truncation width %d exceeded 7: %q", w, got)
	}
	thASCII := styles.ResolveWithOptions("dark", styles.ThemeOptions{ASCII: true})
	gotASCII := thASCII.Truncate("hello world example", 10)
	if !strings.HasSuffix(gotASCII, "...") || lipgloss.Width(gotASCII) > 10 {
		t.Fatalf("expected ASCII ellipsis within width 10, got %q", gotASCII)
	}
}
