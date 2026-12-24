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
	scroll     int
	fullscreen bool
}

func modalBoxWidth(termW, desired int) int {
	if termW <= 4 {
		return max(16, termW)
	}
	return min(desired, max(20, termW-4))
}

func renderPermissionModal(t styles.Theme, p *permRequest, queueLen, width, height int) string {
	desired := 96
	if p.fullscreen {
		desired = max(20, width-2)
	}
	boxW := modalBoxWidth(width, desired)
	innerW := max(12, boxW-6)

	var lines []string
	heading := t.BadgeWarn.Render("PERMISSION REQUIRED")
	if queueLen > 1 {
		heading += " " + t.BadgeSubtle.Render(fmt.Sprintf("1/%d", queueLen))
	}

	// Compute total +added −removed summary across all diffs in the request.
	totalAdd, totalDel := 0, 0
	var diffLines []string
	for _, c := range p.toolCall.Content {
		if c.Type == "diff" {
			old := ""
			if c.OldText != nil {
				old = *c.OldText
			}
			a, d := diffStats(c.Path, old, c.NewText)
			totalAdd += a
			totalDel += d
			diff := t.RenderDiff(c.Path, old, c.NewText, innerW)
			diffLines = append(diffLines, strings.Split(diff, "\n")...)
		}
	}
	if totalAdd > 0 || totalDel > 0 {
		heading += " " + t.BadgeSubtle.Render(fmt.Sprintf("+%d −%d", totalAdd, totalDel))
	}
	if p.fullscreen {
		heading += " " + t.BadgeInfo.Render("FULLSCREEN")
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

	// Reserve space for header, consequence note, options, footer, and box chrome.
	reserved := len(lines) + len(p.opts) + 8
	if p.fullscreen {
		reserved = len(lines) + 5
	}
	viewH := max(3, height-reserved)

	var bodyLines []string
	if len(diffLines) > 0 {
		bodyLines = diffLines
	} else if len(p.toolCall.RawInput) > 0 {
		keys := make([]string, 0, len(p.toolCall.RawInput))
		for k := range p.toolCall.RawInput {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var raw []string
		for _, k := range keys {
			raw = append(raw, fmt.Sprintf("%s: %v", k, p.toolCall.RawInput[k]))
		}
		bodyLines = strings.Split(wrapText(strings.Join(raw, "\n"), innerW), "\n")
	}

	scroll := p.scroll
	maxScroll := max(0, len(bodyLines)-viewH)
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	if len(bodyLines) > 0 {
		end := min(len(bodyLines), scroll+viewH)
		lines = append(lines, bodyLines[scroll:end]...)
		if len(bodyLines) > viewH {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("lines %d–%d of %d (pgup/pgdn scroll · f full)", scroll+1, end, len(bodyLines))))
		}
	}

	if !p.fullscreen {
		if len(p.opts) > p.cursor && p.cursor >= 0 {
			if note := permissionConsequence(p.opts[p.cursor].Kind); note != "" {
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
		lines = append(lines, t.Muted.Render(styles.Truncate("enter confirm • pgup/pgdn scroll • f full • a/A r/R • esc cancel", innerW)))
	} else {
		lines = append(lines, t.Muted.Render(styles.Truncate("pgup/pgdn scroll • f exit full • a/A allow • r/R reject • esc cancel", innerW)))
	}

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
	lines = append(lines, t.FilterBoxFocus.Width(innerW).Render(filter.View()))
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
				if s.ID == confirmDeleteID {
					lines = append(lines, t.DangerRow(innerW,
						styles.RowSeg{Text: titleText + " ", Bold: true},
						styles.RowSeg{Text: agentText + " ", Bold: true},
						styles.RowSeg{Text: metaText},
					))
				} else {
					lines = append(lines, t.SelectedRow(innerW,
						styles.RowSeg{Text: titleText + " ", FG: t.FgBase, Bold: true},
						styles.RowSeg{Text: agentText + " ", FG: t.Info, Bold: true},
						styles.RowSeg{Text: metaText, FG: t.FgMuted},
					))
				}
				if dir != "" {
					lines = append(lines, "    "+t.Muted.Render(styles.Truncate(dir, max(8, innerW-4))))
				}
			} else {
				row := "  " + t.Subtle.Render(titleText) + " " + t.ToolTitle.Render(agentText) + " " + t.Muted.Render(metaText)
				lines = append(lines, row)
			}
		}
		if len(list) > maxRows {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("showing %d–%d of %d", start+1, end, len(list))))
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
	lines = append(lines, t.FilterBoxFocus.Width(innerW).Render(filter.View()))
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
			keyW := lipgloss.Width(it.key)
			titleW := max(10, innerW-keyW-6)
			label := styles.Truncate(it.title+" — "+it.desc, titleW)
			pad := max(1, innerW-lipgloss.Width(label)-keyW-2)
			if i == cursor {
				segs := []styles.RowSeg{
					{Text: label + strings.Repeat(" ", pad), FG: t.FgBase, Bold: true},
				}
				if it.key != "" {
					segs = append(segs, styles.RowSeg{Text: it.key, FG: t.Accent, Bold: true})
				}
				lines = append(lines, t.SelectedRow(innerW, segs...))
			} else {
				keyBadge := ""
				if it.key != "" {
					keyBadge = t.Muted.Render(it.key)
				}
				row := "  " + t.Subtle.Render(label) + strings.Repeat(" ", pad) + keyBadge
				lines = append(lines, row)
			}
		}
		if len(items) > maxRows {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("showing %d–%d of %d", start+1, end, len(items))))
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("↑/↓ move • enter run • esc close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderPickerModal(t styles.Theme, kind pickerKind, filter textinput.Model, items []pickerOption, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 80)
	innerW := max(12, boxW-6)

	badge := "SELECT"
	subtitle := "Choose an option"
	switch kind {
	case pickerModel:
		badge = "MODELS"
		subtitle = "Switch active agent model"
	case pickerMode:
		badge = "MODES"
		subtitle = "Switch active session mode"
	case pickerRename:
		badge = "RENAME"
		subtitle = "Rename current session"
	}

	var lines []string
	lines = append(lines, t.BadgePrimary.Render(badge)+" "+t.Muted.Render(subtitle))
	filter.SetWidth(max(10, innerW-4))
	lines = append(lines, t.FilterBoxFocus.Width(innerW).Render(filter.View()))
	if kind == pickerRename {
		lines = append(lines, "")
		lines = append(lines, t.Muted.Render("enter save • esc cancel"))
		box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
	}
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	if len(items) == 0 {
		lines = append(lines, t.Muted.Render("No matching options."))
	} else {
		maxRows := max(4, min(14, height-12))
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(items), start+maxRows)
		for i := start; i < end; i++ {
			it := items[i]
			dot := "  "
			if it.current {
				dot = styles.DotReady + " "
			}
			curTag := ""
			if it.current {
				curTag = " [current]"
			}
			name := it.name
			if name == "" {
				name = it.id
			}
			idPart := ""
			if it.id != "" && it.id != name {
				idPart = "  " + it.id
			}
			descPart := ""
			if it.desc != "" {
				descPart = "  " + it.desc
			}
			avail := max(10, innerW-3)
			head := styles.Truncate(dot+name+curTag, avail)
			rem := max(0, avail-lipgloss.Width(head))
			meta := ""
			if rem > 4 {
				meta = styles.Truncate(idPart+descPart, rem)
			}
			if i == cursor {
				segs := []styles.RowSeg{
					{Text: dot, FG: t.Success, Bold: true},
					{Text: styles.Truncate(name+curTag, max(4, avail-lipgloss.Width(dot))), FG: t.FgBase, Bold: true},
				}
				if meta != "" {
					segs = append(segs, styles.RowSeg{Text: meta, FG: t.FgMuted})
				}
				lines = append(lines, t.SelectedRow(innerW, segs...))
			} else {
				dotR := dot
				if it.current {
					dotR = t.IconSuccess.Render(dot)
				}
				nameSt := t.Subtle
				if it.current {
					nameSt = lipgloss.NewStyle().Foreground(t.FgBase).Bold(true)
				}
				lines = append(lines, "  "+dotR+nameSt.Render(styles.Truncate(name+curTag, max(4, avail-lipgloss.Width(dot))))+t.Muted.Render(meta))
			}
		}
		if len(items) > maxRows {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("showing %d–%d of %d", start+1, end, len(items))))
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("↑/↓ move • enter select • esc close"))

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
	lines = append(lines, t.Muted.Render(styles.Truncate("Commands: /help /palette /new /sessions /rename /mode /model /tools /thoughts /copy /export /doctor /clear /close /quit", innerW)))
	lines = append(lines, t.Muted.Render("esc / f1 / ctrl+g to close"))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func renderTranscriptSearchModal(t styles.Theme, input textinput.Model, results []store.MessageSearchResult, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 96)
	innerW := max(12, boxW-6)

	var lines []string
	lines = append(lines, t.BadgePrimary.Render("TRANSCRIPT SEARCH")+" "+t.BadgeSubtle.Render(fmt.Sprintf("%d matches", len(results))))
	input.SetWidth(max(10, innerW-4))
	lines = append(lines, t.FilterBox.Width(innerW).Render(input.View()))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	if len(results) == 0 {
		lines = append(lines, t.Muted.Render("Type to search saved local transcripts…"))
	} else {
		maxRows := max(3, min(10, height-12))
		start := 0
		if cursor >= maxRows {
			start = cursor - maxRows + 1
		}
		end := min(len(results), start+maxRows)
		for i := start; i < end; i++ {
			r := results[i]
			snippet := strings.ReplaceAll(strings.TrimSpace(r.Content), "\n", " ")
			head := styles.Truncate(r.SessionTitle+" ("+r.Role+")", max(10, innerW/3))
			body := styles.Truncate(snippet, max(10, innerW-lipgloss.Width(head)-6))
			line := head + " · " + body
			if i == cursor {
				lines = append(lines, t.SelectedRow(innerW,
					styles.RowSeg{Text: head, FG: t.Secondary, Bold: true},
					styles.RowSeg{Text: " · " + body, FG: t.FgBase},
				))
			} else {
				lines = append(lines, "  "+t.Subtle.Render(line))
			}
		}
		if len(results) > maxRows {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("showing %d–%d of %d", start+1, end, len(results))))
		}
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("↑/↓ move • enter resume session • esc close"))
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
