package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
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

	queueInfo := ""
	if queueLen > 1 {
		queueInfo = fmt.Sprintf("1/%d", queueLen)
	}
	lines = append(lines, t.DialogTitleBar("Permission Required", innerW, queueInfo))

	title := styles.EscapeControl(p.toolCall.Title, false)
	if title == "" {
		title = "Tool call"
	}
	kindChip := ""
	if p.toolCall.Kind != "" {
		kindChip = " " + t.BadgeInfo.Render(strings.ToUpper(styles.EscapeControl(p.toolCall.Kind, false)))
	}
	if totalAdd > 0 || totalDel > 0 {
		kindChip += " " + t.BadgeSubtle.Render(fmt.Sprintf("+%d −%d", totalAdd, totalDel))
	}
	if p.fullscreen {
		kindChip += " " + t.BadgeInfo.Render("FULLSCREEN")
	}
	// Audit #5: never render a green SAFE badge; show danger warnings only.
	if riskVal, ok := p.toolCall.RawInput["risk"].(string); ok && strings.HasPrefix(riskVal, "danger") {
		kindChip += " " + t.BadgeError.Render("DANGER")
	}
	lines = append(lines, t.ToolTitle.Render(styles.Truncate(title, max(8, innerW-lipgloss.Width(kindChip)-1)))+kindChip)
	if p.cwd != "" {
		lines = append(lines, t.Muted.Render("cwd: "+styles.Truncate(styles.EscapeControl(p.cwd, false), max(8, innerW-5))))
	}
	lines = append(lines, "")

	// Reserve space for header, consequence note, options, footer, and box chrome (border 2 + padding 2 = 4).
	noteText := ""
	if !p.fullscreen && len(p.opts) > p.cursor && p.cursor >= 0 {
		noteText = permissionConsequence(p.opts[p.cursor].Kind)
	}
	chrome := 4 // DialogBox border(2) + padding(2)
	extraNote := 0
	if noteText != "" {
		extraNote = 1
	}
	spacerLines := 1
	if height <= 24 {
		spacerLines = 0
	}
	reserved := chrome + len(lines) + spacerLines + len(p.opts) + extraNote + 2
	if p.fullscreen {
		reserved = chrome + len(lines) + 2
	}
	viewH := max(1, height-reserved-2) // leave 1-row margin top & bottom so borders never collide with composer

	var bodyLines []string
	if len(diffLines) > 0 {
		bodyLines = diffLines
	} else if len(p.toolCall.RawInput) > 0 {
		keys := make([]string, 0, len(p.toolCall.RawInput))
		for k := range p.toolCall.RawInput {
			// Avoid printing cwd twice when it already appears in the header right above.
			if k == "cwd" && p.cwd != "" {
				if fmt.Sprintf("%v", p.toolCall.RawInput[k]) == p.cwd {
					continue
				}
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var raw []string
		for _, k := range keys {
			val := styles.EscapeControl(fmt.Sprintf("%v", p.toolCall.RawInput[k]), false)
			raw = append(raw, fmt.Sprintf("%s: %s", styles.EscapeControl(k, false), val))
		}
		if len(raw) > 0 {
			bodyLines = strings.Split(wrapText(strings.Join(raw, "\n"), innerW), "\n")
		}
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
		shown := bodyLines[scroll:end]
		if bar := t.RenderScrollbar(len(bodyLines), viewH, scroll, len(shown)); bar != nil && innerW > 16 {
			shown = styles.AttachScrollbar(shown, bar, innerW-1)
		}
		lines = append(lines, shown...)
		if len(bodyLines) > viewH {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("lines %d–%d of %d (pgup/pgdn scroll · f full)", scroll+1, end, len(bodyLines))))
		}
	}

	if !p.fullscreen {
		if noteText != "" {
			lines = append(lines, t.Muted.Render(t.Truncate(noteText, innerW)))
		}
		if spacerLines > 0 {
			lines = append(lines, "")
		}
		for i, opt := range p.opts {
			shortcut := permissionShortcut(opt.Kind)
			prefix := "  "
			label := t.Truncate(opt.Name, max(8, innerW-10))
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
				lines = append(lines, t.Key.Render(t.Glyphs.Pointer+" ")+btn.Render(label))
			} else {
				lines = append(lines, prefix+t.Subtle.Render(label))
			}
		}
		lines = append(lines, t.Muted.Render(t.Truncate("enter confirm "+t.Glyphs.Sep+" pgup/pgdn scroll "+t.Glyphs.Sep+" f full "+t.Glyphs.Sep+" a/s/A r/R "+t.Glyphs.Sep+" esc cancel", innerW)))
	} else {
		lines = append(lines, t.Muted.Render(t.Truncate("pgup/pgdn scroll "+t.Glyphs.Sep+" f exit full "+t.Glyphs.Sep+" a/A allow "+t.Glyphs.Sep+" r/R reject "+t.Glyphs.Sep+" esc cancel", innerW)))
	}

	box := t.DialogBox
	if height <= 24 {
		box = box.Padding(0, 2)
	}
	return box.Width(boxW).Render(strings.Join(lines, "\n"))
}

func permissionShortcut(kind string) string {
	switch kind {
	case "allow_once":
		return "a"
	case "allow_session":
		return "s"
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
	case "allow_session":
		return "Note: allows only this exact command and cwd for the rest of this session."
	case "allow_always":
		return "Note: grants permission for similar actions permanently."
	case "reject_always":
		return "Note: denies similar actions for the rest of this session."
	default:
		return ""
	}
}

// listModalSpec describes the shared popup/picker modal component used by
// sessions, palette, model/mode/resume/unknown-cmd pickers, and transcript search.
type listModalSpec struct {
	badge      string
	extraBadge string
	subtitle   string
	filter     *textinput.Model
	hideFilter bool
	customBody []string // overrides list rendering (e.g. inline rename input)
	loading    bool
	errText    string
	emptyText  string
	total      int
	cursor     int
	maxRows    int
	rows       []string // pre-rendered rows for [start, end)
	note       string
	footer     string
	desiredW   int
}

func windowRange(cursor, total, maxRows int) (start, end int) {
	if total <= 0 || maxRows <= 0 {
		return 0, 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= maxRows {
		start = cursor - maxRows + 1
	}
	end = min(total, start+maxRows)
	return start, end
}

func renderListModal(t styles.Theme, spec listModalSpec, width, height int) string {
	desired := spec.desiredW
	if desired <= 0 {
		desired = 84
	}
	boxW := modalBoxWidth(width, desired)
	innerW := max(12, boxW-6)

	var lines []string
	title := spec.badge
	if spec.extraBadge != "" {
		title += " (" + spec.extraBadge + ")"
	}
	counter := ""
	if spec.total > 0 && !spec.loading && spec.errText == "" && len(spec.customBody) == 0 {
		counter = fmt.Sprintf("%d/%d", clampIndex(spec.cursor, spec.total)+1, spec.total)
	}
	lines = append(lines, t.DialogTitleBar(title, innerW, counter))
	if spec.subtitle != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate(spec.subtitle, innerW)))
	}

	if !spec.hideFilter && spec.filter != nil {
		spec.filter.SetWidth(max(10, innerW-4))
		lines = append(lines, "", spec.filter.View())
	}
	lines = append(lines, "")

	switch {
	case len(spec.customBody) > 0:
		lines = append(lines, spec.customBody...)
	case spec.loading:
		lines = append(lines, t.Muted.Render("Loading…"))
	case spec.errText != "":
		lines = append(lines, t.IconError.Render("Error: ")+lipgloss.NewStyle().Foreground(t.Error).Render(wrapText(spec.errText, max(12, innerW-8))))
	case spec.total == 0:
		empty := spec.emptyText
		if empty == "" {
			empty = "No matching items."
		}
		lines = append(lines, t.Muted.Render(empty))
	default:
		listRows := spec.rows
		start, _ := windowRange(spec.cursor, spec.total, spec.maxRows)
		if bar := t.RenderScrollbar(spec.total, spec.maxRows, start, len(listRows)); bar != nil && innerW > 16 {
			// Ensure a clean 1-cell gap before the scrollbar track so right-aligned text never gets sliced.
			rowW := innerW - 2
			spaced := make([]string, len(listRows))
			for i, r := range listRows {
				rw := lipgloss.Width(r)
				if rw > rowW {
					r = lipgloss.NewStyle().MaxWidth(rowW).Render(r)
					rw = lipgloss.Width(r)
				}
				if rw < rowW {
					r += strings.Repeat(" ", rowW-rw)
				}
				spaced[i] = r + " "
			}
			listRows = styles.AttachScrollbar(spaced, bar, innerW-1)
		}
		lines = append(lines, listRows...)
	}

	lines = append(lines, "")
	if spec.note != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate(spec.note, innerW)))
	}
	if spec.footer != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate(spec.footer, innerW)))
	}
	if len(spec.customBody) == 0 && height <= 24 && spec.maxRows > 0 {
		// Compact vertical padding on 24-row terminals so list modals float cleanly above the composer.
		box := t.DialogBox.Padding(0, 2).Width(boxW)
		return box.Render(strings.Join(lines, "\n"))
	}
	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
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

	extra := ""
	if showArchived {
		extra = "ALL"
	}
	spec := listModalSpec{
		badge:      "SESSIONS",
		extraBadge: extra,
		filter:     &filter,
		emptyText:  "No matching sessions.",
		total:      len(list),
		cursor:     cursor,
		maxRows:    max(4, min(12, height-13)),
		note:       "Local transcripts obey save_transcripts; agent restore uses session/resume or session/load.",
		footer:     "enter resume • f2 rename • ^x delete • ^a archive • esc close",
		desiredW:   96,
	}
	if renaming {
		rename.SetWidth(max(10, innerW-12))
		spec.customBody = []string{
			t.Key.Render("Rename: ") + rename.View(),
		}
		spec.footer = "enter save • esc cancel"
		spec.note = ""
		return renderListModal(t, spec, width, height)
	}
	start, end := windowRange(cursor, len(list), spec.maxRows)
	for i := start; i < end; i++ {
		s := list[i]
		ts := formatTimestamp(s.LastUsed)
		dir := ""
		if s.CWD != "" {
			dir = prettyDir(s.CWD)
		}
		tag := ""
		if s.Archived {
			tag = " [archived]"
		}
		if s.ID == confirmDeleteID {
			tag = " [press ^x again to delete]"
		}
		titleW := max(10, innerW-42)
		titleText := fmt.Sprintf("%-*s", titleW, styles.Truncate(s.Title+tag, titleW))
		agentText := fmt.Sprintf("%-12s", styles.Truncate(s.Agent, 12))
		metaText := fmt.Sprintf("%2dp %s", s.PromptCount, ts)
		if i == cursor {
			if s.ID == confirmDeleteID {
				spec.rows = append(spec.rows, t.DangerRow(innerW,
					styles.RowSeg{Text: titleText + " ", Bold: true},
					styles.RowSeg{Text: agentText + " ", Bold: true},
					styles.RowSeg{Text: metaText},
				))
			} else {
				spec.rows = append(spec.rows, t.SelectedRow(innerW,
					styles.RowSeg{Text: titleText + " ", FG: t.FgBase, Bold: true},
					styles.RowSeg{Text: agentText + " ", FG: t.Info, Bold: true},
					styles.RowSeg{Text: metaText, FG: t.FgMuted},
				))
			}
			if dir != "" {
				spec.rows = append(spec.rows, "    "+t.Muted.Render(styles.Truncate(dir, max(8, innerW-4))))
			}
		} else {
			spec.rows = append(spec.rows, "  "+t.Subtle.Render(titleText)+" "+t.ToolTitle.Render(agentText)+" "+t.Muted.Render(metaText))
		}
	}
	return renderListModal(t, spec, width, height)
}

func renderPaletteModal(t styles.Theme, filter textinput.Model, items []paletteAction, cursor, width, height int) string {
	desired := 92
	boxW := modalBoxWidth(width, desired)
	innerW := max(12, boxW-6)
	maxRows := max(4, min(12, height-14))
	if height <= 24 {
		maxRows = max(4, min(6, height-18))
	}
	spec := listModalSpec{
		badge:     "COMMAND PALETTE",
		filter:    &filter,
		emptyText: "No matching commands.",
		total:     len(items),
		cursor:    cursor,
		maxRows:   maxRows,
		footer:    "↑/↓ move " + t.Glyphs.Sep + " enter run " + t.Glyphs.Sep + " esc close",
		desiredW:  desired,
	}
	// Match renderListModal's scrollbar reserve (1 gap + 1 track cell) so right-aligned
	// keybindings never collide with or get clipped by the scrollbar.
	rowW := innerW
	if len(items) > maxRows && innerW > 16 {
		rowW = innerW - 2
	}

	start, end := windowRange(cursor, len(items), maxRows)
	keyCol := 0
	titleCol := 10
	for i := start; i < end; i++ {
		if kw := lipgloss.Width(items[i].key); kw > keyCol {
			keyCol = kw
		}
		if tw := lipgloss.Width(items[i].title); tw > titleCol {
			titleCol = tw
		}
	}
	showDesc := rowW >= 62 && rowW >= titleCol+keyCol+16
	if showDesc {
		titleCol = min(titleCol, max(12, rowW/3))
	} else {
		titleCol = min(titleCol, max(12, rowW-keyCol-4))
	}

	for i := start; i < end; i++ {
		it := items[i]
		keyStr := fmt.Sprintf("%*s", keyCol, it.key)
		titleStr := t.Truncate(it.title, titleCol)
		titlePad := strings.Repeat(" ", max(0, titleCol-lipgloss.Width(titleStr)))

		var descPart string
		if showDesc {
			descW := max(4, rowW-2-titleCol-2-keyCol-2)
			descStr := t.Truncate(it.desc, descW)
			descPad := strings.Repeat(" ", max(0, descW-lipgloss.Width(descStr)))
			descPart = descStr + descPad + "  "
		} else {
			titlePad = strings.Repeat(" ", max(1, rowW-2-lipgloss.Width(titleStr)-keyCol))
		}

		if i == cursor {
			segs := []styles.RowSeg{{Text: titleStr + titlePad, FG: t.FgBase, Bold: true}}
			if showDesc {
				segs = append(segs, styles.RowSeg{Text: "  " + descPart, FG: t.FgBase})
			}
			if keyCol > 0 {
				segs = append(segs, styles.RowSeg{Text: keyStr, FG: t.Primary, Bold: true})
			}
			spec.rows = append(spec.rows, t.SelectedRow(rowW, segs...))
		} else {
			line := "  " + lipgloss.NewStyle().Foreground(t.FgBase).Render(titleStr) + titlePad
			if showDesc {
				line += "  " + t.Muted.Render(descPart)
			}
			if keyCol > 0 {
				line += t.Key.Render(keyStr)
			}
			spec.rows = append(spec.rows, line)
		}
	}
	return renderListModal(t, spec, width, height)
}

func renderPickerModal(t styles.Theme, kind pickerKind, subtitle string, loading bool, errText string, filter textinput.Model, items []pickerOption, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)

	badge := "SELECT"
	defaultSub := "Choose an option"
	switch kind {
	case pickerModel:
		badge = "MODELS"
		defaultSub = "Switch active agent model"
	case pickerMode:
		badge = "MODES"
		defaultSub = "Switch active session mode"
	case pickerThinking:
		badge = "THINKING"
		defaultSub = "Switch thinking/effort level"
	case pickerRename:
		badge = "RENAME"
		defaultSub = "Rename current session"
	case pickerResume:
		badge = "RESUME"
		defaultSub = "Resume a previous session"
	case pickerTheme:
		badge = "THEMES"
		defaultSub = "Choose CLI/TUI color theme"
	case pickerUnknownCmd:
		badge = "UNKNOWN COMMAND"
		defaultSub = "Command is not advertised by the agent"
	}
	if subtitle == "" {
		subtitle = defaultSub
	}

	spec := listModalSpec{
		badge:      badge,
		subtitle:   subtitle,
		filter:     &filter,
		hideFilter: kind == pickerUnknownCmd,
		loading:    loading,
		errText:    errText,
		emptyText:  "No matching options.",
		total:      len(items),
		cursor:     cursor,
		maxRows:    max(4, min(14, height-12)),
		footer:     "↑/↓ move • enter select • esc close",
		desiredW:   84,
	}
	if kind == pickerTheme {
		spec.footer = "↑/↓ preview live • enter save • esc revert"
	}
	if kind == pickerRename {
		spec.customBody = []string{""}
		spec.footer = "enter save • esc cancel"
		return renderListModal(t, spec, width, height)
	}
	start, end := windowRange(cursor, len(items), spec.maxRows)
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
		if it.id != "" && it.id != name && kind != pickerUnknownCmd {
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
			spec.rows = append(spec.rows, t.SelectedRow(innerW, segs...))
		} else {
			dotR := dot
			if it.current {
				dotR = t.IconSuccess.Render(dot)
			}
			nameSt := t.Subtle
			if it.current {
				nameSt = lipgloss.NewStyle().Foreground(t.FgBase).Bold(true)
			}
			spec.rows = append(spec.rows, "  "+dotR+nameSt.Render(styles.Truncate(name+curTag, max(4, avail-lipgloss.Width(dot))))+t.Muted.Render(meta))
		}
	}
	return renderListModal(t, spec, width, height)
}

func renderDoctorModal(t styles.Theme, rows []string, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)
	var lines []string
	lines = append(lines, t.DialogTitleBar("Diagnostics", innerW))
	lines = append(lines, "")
	for _, r := range rows {
		lines = append(lines, styles.Truncate(r, innerW))
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("esc / enter exit"))
	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) handleNoticesKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q", "enter":
		m.overlay = overlayNone
		return m, nil
	case "up", "k":
		m.noticeScroll = max(0, m.noticeScroll-1)
		return m, nil
	case "down", "j":
		m.noticeScroll++
		return m, nil
	case "c":
		m.notices = nil
		m.noticeScroll = 0
		return m, nil
	}
	return m, nil
}

func renderNoticesModal(t styles.Theme, entries []noticeEntry, scroll, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)
	var lines []string
	count := fmt.Sprintf("%d", len(entries))
	lines = append(lines, t.DialogTitleBar("Message Log", innerW, count))
	lines = append(lines, "")
	if len(entries) == 0 {
		lines = append(lines, t.Muted.Render("No messages logged this session."))
	} else {
		rows := make([]string, 0, len(entries))
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			ts := e.at.Format("15:04:05")
			kindTag := "info"
			kindSt := t.Muted
			switch e.kind {
			case styles.BadgeKindError:
				kindTag = "err "
				kindSt = t.IconError
			case styles.BadgeKindWarn:
				kindTag = "warn"
				kindSt = lipgloss.NewStyle().Foreground(t.Warning)
			case styles.BadgeKindSuccess:
				kindTag = "ok  "
				kindSt = t.IconSuccess
			}
			line := t.Muted.Render(ts) + " " + kindSt.Render(kindTag) + " " + t.Subtle.Render(t.Truncate(e.text, max(8, innerW-15)))
			rows = append(rows, line)
		}
		viewH := max(3, min(14, height-10))
		maxScroll := max(0, len(rows)-viewH)
		if scroll > maxScroll {
			scroll = maxScroll
		}
		if scroll < 0 {
			scroll = 0
		}
		end := min(len(rows), scroll+viewH)
		shown := rows[scroll:end]
		if bar := t.RenderScrollbar(len(rows), viewH, scroll, len(shown)); bar != nil && innerW > 12 {
			shown = styles.AttachScrollbar(shown, bar, innerW-1)
		}
		lines = append(lines, shown...)
	}
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(t.Truncate("↑/↓ scroll "+t.Glyphs.Sep+" c clear "+t.Glyphs.Sep+" esc close", innerW)))
	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func renderTranscriptSearchModal(t styles.Theme, input textinput.Model, results []store.MessageSearchResult, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 96)
	innerW := max(12, boxW-6)
	spec := listModalSpec{
		badge:     "TRANSCRIPT SEARCH",
		filter:    &input,
		emptyText: "Type to search saved local transcripts…",
		total:     len(results),
		cursor:    cursor,
		maxRows:   max(3, min(10, height-12)),
		footer:    "↑/↓ move • enter resume session • esc close",
		desiredW:  96,
	}
	start, end := windowRange(cursor, len(results), spec.maxRows)
	for i := start; i < end; i++ {
		r := results[i]
		snippet := strings.ReplaceAll(strings.TrimSpace(r.Content), "\n", " ")
		head := styles.Truncate(r.SessionTitle+" ("+r.Role+")", max(10, innerW/3))
		body := styles.Truncate(snippet, max(10, innerW-lipgloss.Width(head)-6))
		if i == cursor {
			spec.rows = append(spec.rows, t.SelectedRow(innerW,
				styles.RowSeg{Text: head, FG: t.Primary, Bold: true},
				styles.RowSeg{Text: " · " + body, FG: t.FgBase},
			))
		} else {
			spec.rows = append(spec.rows, "  "+t.Subtle.Render(head+" · "+body))
		}
	}
	return renderListModal(t, spec, width, height)
}

func formatTimestamp(iso string) string {
	if iso == "" {
		return ""
	}
	if dt, err := time.Parse(time.RFC3339, iso); err == nil {
		d := time.Since(dt)
		switch {
		case d >= 0 && d < time.Minute:
			return "just now"
		case d >= time.Minute && d < time.Hour:
			return fmt.Sprintf("%dm ago", int(d.Minutes()))
		case d >= time.Hour && d < 24*time.Hour:
			return fmt.Sprintf("%dh ago", int(d.Hours()))
		}
		return dt.Local().Format("2006-01-02 15:04")
	}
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
