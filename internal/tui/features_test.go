package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/styles"
)

var testANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripTestANSI(s string) string { return testANSI.ReplaceAllString(s, "") }

func TestScrollablePermissionDiffAndFullscreen(t *testing.T) {
	th := styles.Default()
	old := strings.Repeat("old line\n", 40)
	newTxt := strings.Repeat("new line\n", 45)
	p := &permRequest{
		shownAt: time.Now(),
		opts: []acp.PermissionOption{
			{OptionID: "a", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "r", Name: "Reject once", Kind: "reject_once"},
		},
		toolCall: acp.ToolCall{
			Title:   "Edit big.go",
			Kind:    "edit",
			Content: []acp.ToolCallContent{{Type: "diff", Path: "big.go", OldText: &old, NewText: newTxt}},
		},
		reply: make(chan acp.RequestPermissionOutcome, 1),
	}

	out := stripTestANSI(renderPermissionModal(th, p, 1, 80, 24))
	if !strings.Contains(out, "+45 −40") && !strings.Contains(out, "lines 1–") {
		t.Fatalf("expected +N −M summary and scroll range in permission modal:\n%s", out)
	}
	if !strings.Contains(out, "lines ") {
		t.Fatalf("expected scroll indicator for long diff:\n%s", out)
	}

	m := New(Options{CWD: t.TempDir()})
	m.width = 80
	m.height = 24
	m.permQueue = []*permRequest{p}
	m.overlay = overlayPermission

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	m = next.(Model)
	if p.scroll == 0 {
		t.Fatal("expected pgdown to scroll permission diff")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	m = next.(Model)
	if !p.fullscreen {
		t.Fatal("expected 'f' to toggle fullscreen permission diff")
	}
	full := stripTestANSI(m.View().Content)
	if !strings.Contains(full, "FULLSCREEN") {
		t.Fatalf("expected FULLSCREEN badge in fullscreen permission modal:\n%s", full)
	}
}

func TestPromptQueueEditAndDrop(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Queue", "Claude", root, stateBusy, 100, 30)
	s.busySince = time.Now()
	m.sessions = []*session{s}
	m.mode = modeChat

	next, _ := m.submitInput("first queued")
	m = next.(Model)
	next, _ = m.submitInput("second queued")
	m = next.(Model)
	if len(s.queue) != 2 {
		t.Fatalf("expected 2 queued prompts, got %v", s.queue)
	}
	view := stripTestANSI(m.View().Content)
	if !strings.Contains(view, "QUEUED 2") || !strings.Contains(view, "first queued") {
		t.Fatalf("expected queued prompt bar above composer:\n%s", view)
	}

	// alt+e loads last queued prompt back into composer for editing.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt})
	m = next.(Model)
	if m.input.Value() != "second queued" || len(s.queue) != 1 {
		t.Fatalf("expected alt+e to move last queued into composer, got input=%q queue=%v", m.input.Value(), s.queue)
	}

	// alt+d drops remaining queued prompt.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	m = next.(Model)
	if len(s.queue) != 0 {
		t.Fatalf("expected alt+d to remove queued prompt, got %v", s.queue)
	}
}

func TestChangesPanelSnapshotAndRevert(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "hello.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: root})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Changes", "Claude", root, stateIdle, 100, 30)
	s.changes = make(map[string]*fileChange)
	s.recordFileChange(&acp.FileWriteSnapshot{Path: "hello.txt", Existed: true, HasSnapshot: true, OldContent: "before\n", NewContent: "mid\n"})
	s.recordFileChange(&acp.FileWriteSnapshot{Path: "hello.txt", Existed: true, HasSnapshot: true, OldContent: "mid\n", NewContent: "after\nline2\n"})
	if err := os.WriteFile(target, []byte("after\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.sessions = []*session{s}
	m.mode = modeChat
	m.openChangesModal()

	view := stripTestANSI(m.View().Content)
	if !strings.Contains(strings.ToUpper(view), "CHANGES") || !strings.Contains(view, "hello.txt") {
		t.Fatalf("unexpected changes modal:\n%s", view)
	}

	// Revert twice confirms and restores ORIGINAL pre-session content ("before\n").
	next, _ := m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = next.(Model)
	got, _ := os.ReadFile(target)
	if string(got) != "before\n" {
		t.Fatalf("expected original content restored, got %q", string(got))
	}
}

func TestConversationSearchAndToolCardCollapse(t *testing.T) {
	th := styles.Default()
	doneTC := acp.ToolCall{
		Title:   "Read main.go",
		Kind:    "read",
		Status:  "completed",
		Content: []acp.ToolCallContent{{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "hidden body when collapsed"}}},
	}
	collapsed := stripTestANSI(renderToolCall(th, doneTC, 80, false))
	if strings.Contains(collapsed, "hidden body") {
		t.Fatalf("expected completed tool call collapsed to 1 line:\n%s", collapsed)
	}
	failTC := doneTC
	failTC.Status = "failed"
	expandedFail := stripTestANSI(renderToolCall(th, failTC, 80, false))
	if !strings.Contains(expandedFail, "hidden body") {
		t.Fatalf("expected failed tool call auto-expanded:\n%s", expandedFail)
	}

	// Search in conversation filters prompts / errors / tools.
	m := New(Options{CWD: t.TempDir()})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Search", "Claude", t.TempDir(), stateIdle, 100, 30)
	s.appendBlock(&block{kind: blockUser, text: "find needle here"})
	s.appendBlock(&block{kind: blockError, text: "fatal needle boom"})
	m.sessions = []*session{s}
	m.mode = modeChat
	m.openConvSearch()
	m.convSearchInput.SetValue("needle")
	m.updateConvSearch()
	if len(m.convSearchMatches) != 2 {
		t.Fatalf("expected 2 matches for 'needle', got %d", len(m.convSearchMatches))
	}
	m.convSearchFilter = "errors"
	m.updateConvSearch()
	if len(m.convSearchMatches) != 1 {
		t.Fatalf("expected 1 match with errors filter, got %d", len(m.convSearchMatches))
	}
}

func TestTabsUnreadAndOverflowAndHeaderDedup(t *testing.T) {
	m := New(Options{CWD: t.TempDir()})
	m.width = 80
	m.height = 24
	for i := 0; i < 8; i++ {
		s := &session{
			id:           i + 1,
			agent:        agents.Agent{Name: "Claude", ShortName: "claude"},
			title:        "LongTabTitle",
			cwd:          "/tmp/proj",
			state:        stateIdle,
			unread:       i == 1,
			toolIndex:    make(map[string]uint64),
			terminals:    make(map[string]string),
			followBottom: true,
			vp:           viewport.New(viewport.WithWidth(60), viewport.WithHeight(10)),
		}
		m.sessions = append(m.sessions, s)
	}
	m.mode = modeChat
	m.activeIdx = 0
	tabBar := stripTestANSI(m.viewTabBar())
	if !strings.Contains(tabBar, "•") || !strings.Contains(tabBar, "more ›") {
		t.Fatalf("expected unread marker and overflow badge in tab bar: %q", tabBar)
	}

	// When sidebar is open at 120 cols, header must NOT repeat directory/branch/mode/pct.
	m.width = 120
	m.height = 40
	m.dirs.open = false
	m.sidebarOpen = true
	m.branch = "feat-xyz"
	m.sessions[0].currentMode = "architect"
	m.sessions[0].usageSize = 100
	m.sessions[0].usageUsed = 55
	lines := strings.Split(stripTestANSI(m.View().Content), "\n")
	if strings.Contains(lines[0], "feat-xyz") || strings.Contains(lines[0], "architect") || strings.Contains(lines[0], "55%") {
		t.Fatalf("expected header not to repeat sidebar metadata, got header: %q", lines[0])
	}
}
