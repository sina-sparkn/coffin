package tui

import (
	"strings"
	"testing"

	"coffin/internal/acp"
	"coffin/internal/styles"
)

func TestLauncherAndStyles(t *testing.T) {
	m := New(Options{CWD: t.TempDir()})
	m.width = 100
	m.height = 30
	view := m.View().Content
	if !strings.Contains(view, "Claude Code") || !strings.Contains(view, "OpenCode") {
		t.Fatalf("launcher view missing expected agents:\n%s", view)
	}

	m.launcherFilter.SetValue("gemini")
	m.filterCatalog()
	if len(m.filteredAgents) != 1 || m.filteredAgents[0].ShortName != "gemini" {
		t.Fatalf("unexpected filter result: %+v", m.filteredAgents)
	}

	th := styles.Default()
	diff := th.RenderDiff("main.go", "a\nb\n", "a\nc\n", 80)
	if !strings.Contains(diff, "-b") || !strings.Contains(diff, "+c") {
		t.Fatalf("unexpected diff output:\n%s", diff)
	}
}

func TestPermissionModalRender(t *testing.T) {
	th := styles.Default()
	old := "fmt.Println(1)"
	p := &permRequest{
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
	}
	out := renderPermissionModal(th, p, 100, 30)
	if !strings.Contains(out, "Permission Required") || !strings.Contains(out, "Allow once") || !strings.Contains(out, "[a]") {
		t.Fatalf("unexpected permission modal:\n%s", out)
	}
}
