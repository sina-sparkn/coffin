package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"coffin/internal/acp"
)

func TestRenderAllScreens(t *testing.T) {
	captureDir := os.Getenv("COFFIN_CAPTURE_DIR")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sizes := []struct{ w, h int }{
		{60, 24},
		{80, 24},
		{120, 40},
		{200, 50},
	}

	writeCap := func(name, content string, w, h int) {
		assertFitsTerminal(t, fmt.Sprintf("%s %dx%d", name, w, h), content, w, h)
		if captureDir == "" {
			return
		}
		if err := os.MkdirAll(captureDir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(captureDir, fmt.Sprintf("%s_%dx%d.txt", name, w, h))
		if err := os.WriteFile(p, []byte(stripTestANSI(content)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	old := "package main\n\nfunc main() {\n\tprintln(\"old\")\n}\n"
	newTxt := "package main\n\nfunc main() {\n\tprintln(\"new\")\n}\n"

	for _, sz := range sizes {
		// 1. Launcher
		m := New(Options{CWD: root})
		m.width, m.height = sz.w, sz.h
		m.dirs.open = sz.w >= 100
		m.showMissingAgents = true
		writeCap("launcher", m.View().Content, sz.w, sz.h)

		// Helper for chat sessions
		newChat := func(st sessState) (Model, *session) {
			mc := New(Options{CWD: root})
			mc.width, mc.height = sz.w, sz.h
			mc.dirs.open = sz.w >= 100
			mc.sidebarOpen = sz.w >= 120
			s := makeTestSession(1, "Polish", "Antigravity", root, st, sz.w, sz.h)
			s.models = &acp.SessionModelState{
				CurrentModelID: "gemini-helium-high",
				AvailableModels: []acp.ModelInfo{
					{ModelID: "gemini-helium-high", Name: "Gemini Helium (High)"},
					{ModelID: "gemini-hydrogen-low", Name: "Gemini Hydrogen (Low)"},
				},
			}
			s.currentModel = "gemini-helium-high"
			s.modes = &acp.SessionModeState{
				CurrentModeID: "default",
				AvailableModes: []acp.Mode{
					{ID: "default", Name: "Default", Description: "Ask before edits"},
					{ID: "auto", Name: "Auto", Description: "Approve safe edits"},
				},
			}
			s.currentMode = "default"
			s.usageUsed = 12400
			s.usageSize = 1048576
			mc.sessions = []*session{s}
			mc.mode = modeChat
			mc.resizeViewports()
			return mc, s
		}

		// 2. Empty chat
		mc, _ := newChat(stateIdle)
		writeCap("empty_chat", mc.View().Content, sz.w, sz.h)

		// 3. Streaming
		mc, s := newChat(stateBusy)
		s.busySince = time.Now().Add(-12 * time.Second)
		s.appendBlock(&block{kind: blockUser, text: "Refactor the slash command popup."})
		s.appendBlock(&block{kind: blockAgent, text: "Sure! Let me inspect `internal/tui/chat.go` and align the columns cleanly."})
		mc.spinFrame = 5
		mc.refreshViewport(s)
		writeCap("streaming", mc.View().Content, sz.w, sz.h)

		// 4. Tool cards (success collapsed, failure expanded)
		mc, s = newChat(stateIdle)
		s.appendBlock(&block{kind: blockUser, text: "Run tests and check output."})
		s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{
			ToolCallID: "t1", Title: "Read internal/tui/chat.go", Kind: "read", Status: "completed",
			Content: []acp.ToolCallContent{{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "line1\nline2\nline3"}}},
		}})
		s.appendBlock(&block{kind: blockTool, toolCall: acp.ToolCall{
			ToolCallID: "t2", Title: "go test ./...", Kind: "execute", Status: "failed",
			Content: []acp.ToolCallContent{{Type: "content", Content: &acp.ContentBlock{Type: "text", Text: "FAIL internal/tui: expected 0 got 2"}}},
		}})
		mc.refreshViewport(s)
		writeCap("tool_cards", mc.View().Content, sz.w, sz.h)

		// 5. Diff (/changes)
		mc, s = newChat(stateIdle)
		s.changes = make(map[string]*fileChange)
		s.recordFileChange(&acp.FileWriteSnapshot{Path: "main.go", Existed: true, OldContent: old, NewContent: newTxt})
		mc.openChangesModal()
		writeCap("diff", mc.View().Content, sz.w, sz.h)

		// 6. Permission modal
		mc, s = newChat(stateAsking)
		mc.permQueue = []*permRequest{{
			shownAt: time.Now(),
			cwd:     root,
			opts: []acp.PermissionOption{
				{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
				{OptionID: "allow_session", Name: "Allow for session", Kind: "allow_session"},
				{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
			},
			toolCall: acp.ToolCall{
				ToolCallID: "term-1",
				Title:      "Run terminal command: go test ./...",
				Kind:       "execute",
				RawInput:   map[string]any{"command": "go test ./...", "cwd": root},
			},
		}}
		mc.overlay = overlayPermission
		writeCap("permission", mc.View().Content, sz.w, sz.h)

		// 7. Pickers (command popup + model picker)
		mc, s = newChat(stateIdle)
		s.commands = []acp.AvailableCommand{
			{Name: "help", Description: "Agent help command"},
			{Name: "compact", Description: "Compact conversation history"},
			{Name: "plan", Description: "Plan carefully before acting"},
		}
		mc.input.SetValue("/")
		mc.updateCompletions()
		mc.slCursor = 2
		writeCap("picker_cmd_popup", mc.View().Content, sz.w, sz.h)
		mc.openModelPicker(s)
		writeCap("picker_model", mc.View().Content, sz.w, sz.h)

		// 7b. ^k Command Palette
		mc.openPalette()
		mc.paletteCursor = 2
		writeCap("palette", mc.View().Content, sz.w, sz.h)

		// 8. Errors
		mc, s = newChat(stateExited)
		s.appendBlock(&block{kind: blockError, text: "agent exited unexpectedly: signal killed"})
		mc.refreshViewport(s)
		mc.notice = "agent exited — prompt kept"
		writeCap("errors", mc.View().Content, sz.w, sz.h)
	}
}
