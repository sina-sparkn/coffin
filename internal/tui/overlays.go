package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/store"
	"coffin/internal/styles"
)

type permRequest struct {
	shownAt    time.Time
	sessionIdx int
	cwd        string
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
	lines = append(lines, heading)

	title := p.toolCall.Title
	if title == "" {
		title = "Tool call"
	}
	kindChip := ""
	if p.toolCall.Kind != "" {
		kindChip = " " + t.BadgeInfo.Render(strings.ToUpper(p.toolCall.Kind))
	}
	lines = append(lines, t.ToolTitle.Render(styles.Truncate(title, max(8, innerW-12)))+kindChip)
	if p.cwd != "" {
		lines = append(lines, t.Muted.Render("cwd: "+styles.Truncate(p.cwd, max(8, innerW-5))))
	}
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
			lines = append(lines, limitLines(diff, max(4, height-16)))
		}
	}
	if !hasDiff && len(p.toolCall.RawInput) > 0 {
		// Sort keys deterministically so the dialog never flickers or reorders.
		keys := make([]string, 0, len(p.toolCall.RawInput))
		for k := range p.toolCall.RawInput {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var raw []string
		for _, k := range keys {
			raw = append(raw, fmt.Sprintf("%s: %v", k, p.toolCall.RawInput[k]))
		}
		lines = append(lines, t.Subtle.Render(limitLines(wrapText(strings.Join(raw, "\n"), innerW), max(4, height-16))))
	}

	if len(p.opts) > p.cursor && p.cursor >= 0 {
		if note := permissionConsequence(p.opts[p.cursor].Kind); note != "" {
			lines = append(lines, "")
			lines = append(lines, t.Muted.Render(styles.Truncate(note, innerW)))
		}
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
			lines = append(lines, t.Key.Render(styles.Pointer+" ")+btn.Render(label))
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

func permissionConsequence(kind string) string {
	switch kind {
	case "allow_always":
		return "Note: grants permission for similar actions in this session."
	case "reject_always":
		return "Note: denies similar actions for the rest of this session."
	default:
		return ""
	}
}

func renderSessionsModal(
	t styles.Theme,
	list []store.Session,
	cursor int,
	filter textinput.Model,
	rename textinput.Model,
	renaming bool,
	confirmDeleteID int64,
	showArchived bool,
	width, height int,
) string {
	boxW := modalBoxWidth(width, 96)
	innerW := max(12, boxW-6)

	var lines []string
	head := t.DialogTitle.Render("Sessions") + " " + t.BadgeSubtle.Render(fmt.Sprintf("%d", len(list)))
	if showArchived {
		head += " " + t.BadgeInfo.Render("INCLUDING ARCHIVED")
	}
	lines = append(lines, head)

	filter.SetWidth(max(10, innerW-4))
	lines = append(lines, t.FilterBox.Width(innerW).Render(filter.View()))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	if renaming {
		rename.SetWidth(max(10, innerW-12))
		lines = append(lines, t.Key.Render("Rename: ")+rename.View())
		lines = append(lines, t.Muted.Render("enter save • esc cancel"))
	} else if len(list) == 0 {
		lines = append(lines, t.Muted.Render("No matching sessions."))
	} else {
		maxRows := max(4, min(12, height-13))
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(list), start+maxRows)
		for i := start; i < end; i++ {
			s := list[i]
			ts := formatTimestamp(s.LastUsed)
			dir := ""
			if s.CWD != "" {
				dir = prettyDir(s.CWD)
			}
			extra := ""
			if s.Archived {
				extra = " [archived]"
			}
			if s.ID == confirmDeleteID {
				extra = " [press delete/ctrl+x again to delete]"
			}
			titleW := max(10, innerW-42)
			titleText := fmt.Sprintf("%-*s", titleW, styles.Truncate(s.Title+extra, titleW))
			agentText := fmt.Sprintf("%-12s", styles.Truncate(s.Agent, 12))
			metaText := fmt.Sprintf("%2dp %s", s.PromptCount, ts)
			if i == cursor {
				row := t.Key.Render(styles.Pointer+" ") + titleText + " " + t.ToolTitle.Render(agentText) + " " + t.Muted.Render(metaText)
				if s.ID == confirmDeleteID {
					lines = append(lines, t.BadgeError.Width(innerW).Render(styles.Truncate(row, innerW)))
				} else {
					lines = append(lines, t.RowSelected.Width(innerW).Render(row))
				}
				if dir != "" {
					lines = append(lines, "    "+t.Muted.Render(styles.Truncate(dir, max(8, innerW-4))))
				}
			} else {
				row := "  " + t.Subtle.Render(titleText) + " " + t.ToolTitle.Render(agentText) + " " + t.Muted.Render(metaText)
				lines = append(lines, row)
			}
		}
	}

	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("Note: SQLite stores metadata only; transcript restore requires agent loadSession.", innerW)))
	lines = append(lines, t.Muted.Render(styles.Truncate("enter resume • f2 rename • ctrl+x delete • ctrl+a archive • esc close", innerW)))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderPaletteModal(t styles.Theme, filter textinput.Model, items []paletteAction, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 76)
	innerW := max(12, boxW-6)

	var lines []string
	lines = append(lines, t.BadgePrimary.Render("COMMAND PALETTE")+" "+t.Muted.Render("Jump anywhere"))
	filter.SetWidth(max(10, innerW-4))
	lines = append(lines, t.FilterBox.Width(innerW).Render(filter.View()))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	if len(items) == 0 {
		lines = append(lines, t.Muted.Render("No matching commands."))
	} else {
		maxRows := max(4, min(12, height-12))
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(items), start+maxRows)
		for i := start; i < end; i++ {
			it := items[i]
			keyBadge := ""
			if it.key != "" {
				keyBadge = t.Muted.Render(it.key)
			}
			keyW := lipgloss.Width(keyBadge)
			titleW := max(10, innerW-keyW-6)
			label := styles.Truncate(it.title+" — "+it.desc, titleW)
			pad := max(1, innerW-lipgloss.Width(label)-keyW-2)
			if i == cursor {
				row := t.Key.Render(styles.Pointer+" ") + label + strings.Repeat(" ", pad) + keyBadge
				lines = append(lines, t.RowSelected.Width(innerW).Render(row))
			} else {
				row := "  " + t.Subtle.Render(label) + strings.Repeat(" ", pad) + keyBadge
				lines = append(lines, row)
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("↑/↓ move • enter run • esc close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderDoctorModal(t styles.Theme, rows []string, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)
	var lines []string
	lines = append(lines, t.BadgeInfo.Render("DIAGNOSTICS")+" "+t.DialogTitle.Render("Coffin Environment"))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))
	for _, r := range rows {
		lines = append(lines, styles.Truncate(r, innerW))
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("esc / enter to close"))
	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderHelpModal(t styles.Theme, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)
	rows := []struct{ key, desc string }{
		{"ctrl+k", "Open command palette"},
		{"f1 / ctrl+g", "Toggle this shortcut help overlay"},
		{"ctrl+b", "Toggle left directory finder panel"},
		{"shift+tab", "Switch focus to/from directory finder"},
		{"enter", "Send prompt / launch agent / open dir"},
		{"shift/alt+enter", "Insert newline in prompt (also ctrl+j)"},
		{"↑ / ↓", "Navigate list or recall prompt history"},
		{"esc", "Cancel active/connecting turn or close overlay"},
		{"ctrl+n", "Open Agent Store to launch a new session"},
		{"ctrl+r", "Search, rename, archive, or resume sessions"},
		{"ctrl+d", "Toggle right sidebar (plan, mode, usage)"},
		{"ctrl+o", "Expand / collapse tool output & diffs"},
		{"ctrl+[ / ctrl+]", "Previous / next session tab"},
		{"alt+1..9", "Jump directly to session tab 1..9"},
		{"ctrl+w", "Delete word (or close tab when empty)"},
		{"pgup / pgdn", "Scroll conversation (also mouse wheel)"},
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
	lines = append(lines, t.Muted.Render(styles.Truncate("Commands: /help /palette /new /sessions /rename /mode /tools /thoughts /copy /export /doctor /clear /close /quit", innerW)))
	lines = append(lines, t.Muted.Render("esc / f1 / ctrl+g to close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func formatTimestamp(iso string) string {
	if len(iso) >= 16 {
		return strings.Replace(iso[:16], "T", " ", 1)
	}
	return iso
}

func limitLines(s string, maxN int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= maxN {
		return s
	}
	return strings.Join(lines[:maxN], "\n") + "\n" + fmt.Sprintf("… (%d more lines)", len(lines)-maxN)
}
