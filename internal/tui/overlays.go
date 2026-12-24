package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/store"
	"coffin/internal/styles"
)

type permRequest struct {
	shownAt    time.Time
	sessionIdx int
	opts       []acp.PermissionOption
	toolCall   acp.ToolCall
	reply      chan acp.RequestPermissionOutcome
	cursor     int
}

func modalBoxWidth(termW, desired int) int {
	if termW <= 4 {
		return max(16, termW)
	}
	return min(desired, max(20, termW-4))
}

func renderPermissionModal(t styles.Theme, p *permRequest, queueLen, width, height int) string {
	boxW := modalBoxWidth(width, 96)
	innerW := max(12, boxW-6)

	var lines []string
	heading := t.BadgeWarn.Render("PERMISSION REQUIRED")
	if queueLen > 1 {
		heading += " " + t.BadgeSubtle.Render(fmt.Sprintf("1/%d", queueLen))
	}
	title := p.toolCall.Title
	if title == "" {
		title = "Tool call"
	}
	lines = append(lines, heading)
	kindChip := ""
	if p.toolCall.Kind != "" {
		kindChip = " " + t.BadgeInfo.Render(strings.ToUpper(p.toolCall.Kind))
	}
	lines = append(lines, t.ToolTitle.Render(styles.Truncate(title, max(8, innerW-12)))+kindChip)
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
			lines = append(lines, limitLines(diff, max(4, height-15)))
		}
	}
	if !hasDiff && len(p.toolCall.RawInput) > 0 {
		var raw []string
		for k, v := range p.toolCall.RawInput {
			raw = append(raw, fmt.Sprintf("%s: %v", k, v))
		}
		lines = append(lines, t.Subtle.Render(limitLines(wrapText(strings.Join(raw, "\n"), innerW), max(4, height-15))))
	}

	lines = append(lines, "")
	for i, opt := range p.opts {
		shortcut := permissionShortcut(opt.Kind)
		prefix := "  "
		label := styles.Truncate(opt.Name, max(8, innerW-10))
		if shortcut != "" {
			label = "[" + shortcut + "] " + label
		}
		if i == p.cursor {
			btn := t.BadgePrimary
			if strings.HasPrefix(opt.Kind, "allow") {
				btn = t.BtnAllow
			} else if strings.HasPrefix(opt.Kind, "reject") {
				btn = t.BtnReject
			}
			lines = append(lines, t.Key.Render("▸ ")+btn.Render(label))
		} else {
			lines = append(lines, prefix+t.Subtle.Render(label))
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("enter confirm • a/A allow once/always • r/R reject once/always • esc cancel", innerW)))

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
	boxW := modalBoxWidth(width, 92)
	innerW := max(12, boxW-6)

	var lines []string
	head := t.DialogTitle.Render("Resume Session") + " " + t.BadgeSubtle.Render(fmt.Sprintf("%d saved", len(list)))
	lines = append(lines, head)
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
			ts := s.LastUsed
			if len(ts) >= 16 {
				ts = strings.Replace(ts[:16], "T", " ", 1)
			}
			titleW := max(10, innerW-36)
			titleText := fmt.Sprintf("%-*s", titleW, styles.Truncate(s.Title, titleW))
			agentText := fmt.Sprintf("%-14s", styles.Truncate(s.Agent, 14))
			if i == cursor {
				row := t.Key.Render("▸ ") + titleText + " " + t.ToolTitle.Render(agentText) + " " + t.Muted.Render(ts)
				lines = append(lines, t.RowSelected.Width(innerW).Render(row))
			} else {
				row := "  " + t.Subtle.Render(titleText) + " " + t.ToolTitle.Render(agentText) + " " + t.Muted.Render(ts)
				lines = append(lines, row)
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("↑/↓ move • enter resume • esc close", innerW)))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderHelpModal(t styles.Theme, width, height int) string {
	boxW := modalBoxWidth(width, 80)
	innerW := max(12, boxW-6)
	rows := []struct{ key, desc string }{
		{"f1 / ctrl+g", "Toggle this shortcut help overlay"},
		{"ctrl+b", "Toggle left directory finder panel"},
		{"shift+tab", "Switch focus to/from directory finder"},
		{"enter", "Send prompt / launch agent / open dir"},
		{"shift/alt+enter", "Insert newline in prompt (also ctrl+j)"},
		{"↑ / ↓", "Navigate list or recall prompt history"},
		{"esc", "Cancel active agent turn / close overlay"},
		{"ctrl+n", "Open Agent Store to launch a new session"},
		{"ctrl+r", "Resume a saved SQLite session"},
		{"ctrl+d", "Toggle right sidebar (plan, mode, usage)"},
		{"ctrl+[ / ctrl+]", "Previous / next session tab"},
		{"alt+1..9", "Jump directly to session tab 1..9"},
		{"ctrl+w", "Delete word (or close tab when empty)"},
		{"pgup / pgdn", "Scroll conversation"},
		{"@file", "Fuzzy-pick & embed project file in prompt"},
		{"/cmd", "Built-in or agent slash command menu"},
		{"!cmd / $cmd", "Run local shell command in project root"},
		{"ctrl+c", "Quit coffin"},
	}
	var lines []string
	lines = append(lines, t.BadgePrimary.Render("HELP")+" "+t.DialogTitle.Render("Coffin Keybindings"))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))
	for _, r := range rows {
		paddedKey := fmt.Sprintf("%-18s", r.key)
		lines = append(lines, t.Key.Render(paddedKey)+" "+t.Subtle.Render(styles.Truncate(r.desc, max(10, innerW-19))))
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("Dirs focus: type filter • enter open • backspace up • esc/tab back", innerW)))
	lines = append(lines, t.Muted.Render(styles.Truncate("Commands: /help /new /sessions /rename /mode /clear /thoughts /close /quit", innerW)))
	lines = append(lines, t.Muted.Render("esc / f1 / ctrl+g to close"))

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
