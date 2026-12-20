package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/store"
	"coffin/internal/styles"
)

type permRequest struct {
	sessionIdx int
	opts       []acp.PermissionOption
	toolCall   acp.ToolCall
	reply      chan acp.RequestPermissionOutcome
	cursor     int
}

func renderPermissionModal(t styles.Theme, p *permRequest, width, height int) string {
	boxW := min(max(50, width-8), 100)
	innerW := boxW - 6

	var lines []string
	title := p.toolCall.Title
	if title == "" {
		title = "Permission Required"
	}
	lines = append(lines, t.DialogTitle.Render("Permission Required"))
	lines = append(lines, t.ToolTitle.Render(title)+" "+t.ToolParam.Render("["+p.toolCall.Kind+"]"))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	hasDiff := false
	for _, c := range p.toolCall.Content {
		if c.Type == "diff" {
			hasDiff = true
			old := ""
			if c.OldText != nil {
				old = *c.OldText
			}
			diff := t.RenderDiff(c.Path, old, c.NewText, innerW)
			lines = append(lines, limitLines(diff, max(6, height-14)))
		}
	}
	if !hasDiff && len(p.toolCall.RawInput) > 0 {
		var raw []string
		for k, v := range p.toolCall.RawInput {
			raw = append(raw, fmt.Sprintf("%s: %v", k, v))
		}
		lines = append(lines, t.Subtle.Render(limitLines(wrapText(strings.Join(raw, "\n"), innerW), max(5, height-14))))
	}

	lines = append(lines, "")
	for i, opt := range p.opts {
		prefix := "  "
		style := t.Subtle
		if i == p.cursor {
			prefix = t.Key.Render("▸ ")
			style = lipgloss.NewStyle().Foreground(t.FgBase).Bold(true)
		}
		shortcut := permissionShortcut(opt.Kind)
		if shortcut != "" {
			shortcut = t.Key.Render("["+shortcut+"]") + " "
		}
		lines = append(lines, prefix+shortcut+style.Render(opt.Name))
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("enter choose • a/A allow once/always • r/R reject once/always • esc cancel"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func permissionShortcut(kind string) string {
	switch kind {
	case "allow_once":
		return "a"
	case "allow_always":
		return "A"
	case "reject_once":
		return "r"
	case "reject_always":
		return "R"
	default:
		return ""
	}
}

func renderSessionsModal(t styles.Theme, list []store.Session, cursor, width, height int) string {
	boxW := min(max(56, width-8), 96)
	innerW := boxW - 6

	var lines []string
	lines = append(lines, t.DialogTitle.Render("Resume Session"))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))
	if len(list) == 0 {
		lines = append(lines, t.Muted.Render("No saved sessions yet."))
	} else {
		maxRows := max(5, min(14, height-10))
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(list), start+maxRows)
		for i := start; i < end; i++ {
			s := list[i]
			prefix := "  "
			nameStyle := t.Subtle
			if i == cursor {
				prefix = t.Key.Render("▸ ")
				nameStyle = lipgloss.NewStyle().Foreground(t.FgBase).Bold(true)
			}
			ts := s.LastUsed
			if len(ts) >= 16 {
				ts = strings.Replace(ts[:16], "T", " ", 1)
			}
			row := fmt.Sprintf("%s%s  %s  %s", prefix, nameStyle.Render(s.Title), t.ToolTitle.Render(s.Agent), t.Muted.Render(ts))
			lines = append(lines, row)
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("↑/↓ move • enter resume • esc close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderHelpModal(t styles.Theme, width, height int) string {
	boxW := min(max(54, width-8), 78)
	rows := []struct{ key, desc string }{
		{"enter", "Send prompt (or run !/$ shell command)"},
		{"alt+enter / ctrl+j", "Insert newline in prompt"},
		{"esc", "Cancel active agent turn / close overlay"},
		{"ctrl+n", "Open Agent Store to launch a new session"},
		{"ctrl+r", "Resume a saved SQLite session"},
		{"ctrl+d", "Toggle right sidebar (plan, mode, usage)"},
		{"ctrl+[ / ctrl+]", "Previous / next session tab"},
		{"alt+1..9", "Jump directly to session tab 1..9"},
		{"ctrl+w", "Close active session tab"},
		{"pgup / pgdn", "Scroll conversation"},
		{"@file", "Fuzzy-pick & embed project file in prompt"},
		{"/cmd", "Built-in or agent slash command menu"},
		{"!cmd / $cmd", "Run local shell command in project root"},
		{"ctrl+c", "Quit coffin"},
	}
	var lines []string
	lines = append(lines, t.DialogTitle.Render("Coffin Keybindings"))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, boxW-6)))
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("%-20s %s", t.Key.Render(r.key), t.Subtle.Render(r.desc)))
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("Built-in commands: /help /new /sessions /rename /mode /clear /thoughts /close /quit"))
	lines = append(lines, t.Muted.Render("esc / f1 to close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func limitLines(s string, maxN int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= maxN {
		return s
	}
	return strings.Join(lines[:maxN], "\n") + "\n" + fmt.Sprintf("… (%d more lines)", len(lines)-maxN)
}
