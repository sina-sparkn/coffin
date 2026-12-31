package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

func (m Model) viewChat() string {
	t := m.theme
	s := m.activeSession()
	if s == nil {
		return m.viewLauncher()
	}

	// When the sidebar is open, avoid repeating directory, branch, model, mode, and ctx%.
	// When closed, prioritize model/mode/ctx% ahead of long directory paths so 80-col
	// headers never truncate operational state.
	headerMeta := ""
	if m.sidebarWidth() == 0 {
		sep := " " + t.Glyphs.Sep + " "
		var meta []string
		if model := s.modelDisplayName(); model != "" {
			meta = append(meta, model)
		}
		if s.currentMode != "" {
			meta = append(meta, s.currentMode)
		}
		if s.usageSize > 0 {
			pct := float64(s.usageUsed) / float64(s.usageSize) * 100
			meta = append(meta, fmt.Sprintf("%.0f%%", pct))
		}
		if m.width >= 96 {
			if m.branch != "" {
				meta = append(meta, m.branch)
			}
			meta = append(meta, prettyDir(s.cwd))
		} else {
			meta = append(meta, prettyDir(s.cwd))
		}
		headerMeta = strings.Join(meta, sep)
	}
	header := t.RenderHeader(m.width, headerMeta)

	tabBar := m.viewTabBar()

	cw := m.chatWidth()
	ch := m.chatHeight()
	vpH := m.chatViewportHeight()
	centerRaw := s.vp.View()
	if bar := t.RenderScrollbar(s.vp.TotalLineCount(), s.vp.Height(), s.vp.YOffset(), vpH); bar != nil && cw > 12 {
		centerLines := strings.Split(centerRaw, "\n")
		centerRaw = strings.Join(styles.AttachScrollbar(centerLines, bar, cw-1), "\n")
	}
	if m.overlay == overlayNone {
		if popup := m.viewCompletionPopup(cw); popup != "" {
			centerRaw = overlayBottom(centerRaw, popup, cw, vpH)
		}
	}
	centerPane := lipgloss.NewStyle().Width(cw).Height(ch).Render(centerRaw)
	mainPane := centerPane
	if dw := m.dirWidth(); dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, s.cwd, dw, ch), " ", mainPane)
	}
	if sw := m.sidebarWidth(); sw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, mainPane, " ", m.viewSidebar(s, sw, ch))
	}

	queueBar := m.viewPromptQueue(s, m.width)
	attachBar := m.viewAttachments(s, m.width)
	searchBar := ""
	if m.convSearchActive {
		searchBar = m.viewConvSearchBar(m.width)
	}

	val := m.input.Value()
	isShell := strings.HasPrefix(val, "!") || strings.HasPrefix(val, "$")
	compH := m.composerInputHeight()
	dots := strings.Repeat("\n"+t.PromptNormalDots.Render(), max(0, compH-1))
	gutter := t.PromptNormalIcon.Render() + dots
	composer := t.ComposerBox
	if m.dirs.focused {
		composer = t.ComposerBlur
	} else if isShell {
		sDots := strings.Repeat("\n"+t.PromptShellDots.Render(), max(0, compH-1))
		gutter = t.PromptShellIcon.Render() + sDots
		composer = t.ComposerShl
	}
	m.input.SetWidth(max(12, m.width-8))
	promptRow := composer.Width(max(20, m.width)).Render(lipgloss.JoinHorizontal(lipgloss.Top, gutter, m.input.View()))

	dot := t.StatusDot("idle")
	switch s.state {
	case stateConnecting, stateBusy:
		dot = t.StatusDot("busy")
	case stateAsking:
		dot = t.StatusDot("asking")
	case stateExited:
		dot = t.StatusDot("exited")
	}
	statusText := s.agent.ShortName
	if !s.followBottom && !m.convSearchActive && m.width >= 60 {
		statusText += " " + t.Glyphs.Sep + " paused"
	}
	footerLeft := " " + dot + " " + t.Muted.Render(t.Truncate(statusText, max(12, m.width/2)))
	rightMax := max(8, m.width-lipgloss.Width(footerLeft)-2)

	// Single consolidated list of shortcuts in the bottom footer bar.
	// Lower-priority hints drop from the right, while ^g help ALWAYS stays anchored.
	var footerRight string
	if m.notice != "" {
		kind := m.noticeKind
		if kind == "" {
			kind = styles.BadgeKindWarn
		}
		footerRight = t.Toast(kind, m.notice, rightMax)
	} else {
		hints := []string{}
		switch {
		case m.convSearchActive:
			hints = append(hints, t.KeyHint("enter", "next"), t.KeyHint("esc", "close"))
		case s.state == stateBusy || s.state == stateConnecting:
			hints = append(hints, t.KeyHint("esc", "stop"))
		}
		if !s.followBottom && !m.convSearchActive {
			hints = append(hints, t.KeyHint("end", "bottom"))
		}
		if len(s.queue) > 0 {
			hints = append(hints, t.KeyHint("alt+e/d", "queue"))
		}
		hints = append(hints,
			t.KeyHint("^k", "cmds"),
			t.KeyHint("tab", "files"),
			t.KeyHint("^r", "sessions"),
			t.KeyHint("^n", "new"),
		)
		if len(s.changeOrder) > 0 {
			hints = append(hints, t.KeyHint("^y", fmt.Sprintf("changes(%d)", len(s.changeOrder))))
		} else {
			hints = append(hints, t.KeyHint("^y", "changes"))
		}
		if len(m.sessions) > 1 {
			hints = append(hints, t.KeyHint(fmt.Sprintf("alt+1..%d", min(9, len(m.sessions))), "tabs"))
		}
		toolsLabel := "expand"
		if m.expandTools {
			toolsLabel = "fold"
		}
		hints = append(hints,
			t.KeyHint(shortKeyLabel(m.cfg.Keybindings.Tools), toolsLabel),
			t.KeyHint("^c", "quit"),
		)
		sep := t.Muted.Render(" " + t.Glyphs.Sep + " ")
		anchor := t.KeyHint("^g", "help")
		footerRight = fitHintsWithAnchor(hints, anchor, sep, rightMax)
	}
	gap := max(1, m.width-lipgloss.Width(footerLeft)-lipgloss.Width(footerRight)-1)
	footer := footerLeft + strings.Repeat(" ", gap) + footerRight

	parts := []string{header, "", tabBar, mainPane}
	if queueBar != "" {
		parts = append(parts, queueBar)
	}
	if attachBar != "" {
		parts = append(parts, attachBar)
	}
	if searchBar != "" {
		parts = append(parts, searchBar)
	}
	parts = append(parts, promptRow, footer)
	return strings.Join(parts, "\n")
}

type tabSpan struct {
	idx    int
	startX int
	endX   int // exclusive
}

func (m Model) tabBarLayout() (string, []tabSpan) {
	t := m.theme
	renderOne := func(i int, ss *session) string {
		marker := ""
		switch {
		case ss.state == stateAsking:
			marker = " ?"
		case ss.state == stateExited:
			marker = " ×"
		case ss.state == stateBusy || ss.state == stateConnecting:
			marker = " ·"
		case ss.unread:
			marker = " •"
		}
		label := fmt.Sprintf("%d:%s%s", i+1, styles.Truncate(ss.title, 16), marker)
		if i == m.activeIdx {
			return t.TabActive.Render(label)
		}
		return t.TabInactive.Render(label)
	}

	if len(m.sessions) == 0 {
		return "", nil
	}

	availW := max(20, m.width-2)
	all := make([]string, len(m.sessions))
	totalW := 0
	for i, ss := range m.sessions {
		all[i] = renderOne(i, ss)
		if i > 0 {
			totalW++
		}
		totalW += lipgloss.Width(all[i])
	}

	start, end := 0, len(all)-1
	var leftParts []string
	var spans []tabSpan
	x := 1 // leading space aligns tabs with composer/panel left edge

	if totalW > availW {
		start, end = m.activeIdx, m.activeIdx
		used := lipgloss.Width(all[m.activeIdx])
		overflowReserve := 12 // enough for "‹ 9 more ›"
		for {
			expanded := false
			if end+1 < len(all) && used+1+lipgloss.Width(all[end+1])+overflowReserve <= availW {
				end++
				used += 1 + lipgloss.Width(all[end])
				expanded = true
			}
			if start-1 >= 0 && used+1+lipgloss.Width(all[start-1])+overflowReserve <= availW {
				start--
				used += 1 + lipgloss.Width(all[start])
				expanded = true
			}
			if !expanded {
				break
			}
		}
	}

	if start > 0 {
		badge := t.Muted.Render(fmt.Sprintf("‹ %d more", start))
		leftParts = append(leftParts, badge)
		x += lipgloss.Width(badge) + 1
	}
	for i := start; i <= end; i++ {
		w := lipgloss.Width(all[i])
		spans = append(spans, tabSpan{idx: i, startX: x, endX: x + w})
		leftParts = append(leftParts, all[i])
		x += w + 1
	}
	if rem := len(all) - 1 - end; rem > 0 {
		leftParts = append(leftParts, t.Muted.Render(fmt.Sprintf("%d more ›", rem)))
	}

	return " " + strings.Join(leftParts, " "), spans
}

// viewTabBar renders session tabs with distinct unread (•), busy (·), asking (?),
// and exited (×) markers, collapsing overflow with ‹ N more ›.
func (m Model) viewTabBar() string {
	line, _ := m.tabBarLayout()
	return line
}

func (m *Model) handleTabClick(x, y int) (tea.Cmd, bool) {
	if y != 2 || len(m.sessions) == 0 {
		return nil, false
	}
	_, spans := m.tabBarLayout()
	for _, sp := range spans {
		if x >= sp.startX && x < sp.endX {
			if sp.idx == m.activeIdx {
				return nil, true
			}
			m.activeIdx = sp.idx
			m.clearNotice()
			if ss := m.activeSession(); ss != nil {
				ss.unread = false
				if ss.dirty {
					m.refreshViewport(ss)
				}
				m.updateCompletions()
				m.resizeViewports()
				return indexFilesCmd(ss.cwd), true
			}
			return nil, true
		}
	}
	return nil, false
}

func (m Model) viewPromptQueue(s *session, width int) string {
	if s == nil || len(s.queue) == 0 {
		return ""
	}
	t := m.theme
	preview := styles.Truncate(strings.ReplaceAll(s.queue[0], "\n", " "), max(12, width-40))
	head := t.Badge(styles.BadgeKindInfo, fmt.Sprintf("QUEUED %d", len(s.queue)))
	row := head + " " + t.Subtle.Render(preview)
	return " " + styles.Truncate(row, max(12, width-2))
}

func (m Model) viewAttachments(s *session, width int) string {
	if s == nil || len(s.attachments) == 0 {
		return ""
	}
	t := m.theme
	var total int64
	names := make([]string, 0, len(s.attachments))
	for _, a := range s.attachments {
		total += a.size
		names = append(names, strings.TrimPrefix(a.relPath, ".coffin/attachments/"))
	}
	badgeLabel := "ATTACHED"
	if len(s.attachments) > 1 {
		badgeLabel = fmt.Sprintf("ATTACHED %d", len(s.attachments))
	}
	head := t.Badge(styles.BadgeKindSuccess, badgeLabel)
	summary := fmt.Sprintf("%s (%s)", strings.Join(names, ", "), formatByteSize(total))
	hint := t.Muted.Render(" " + t.Glyphs.Sep + " bksp removes")
	if strings.TrimSpace(m.input.Value()) != "" || width < 58 {
		hint = ""
	}
	maxSummary := max(10, width-lipgloss.Width(head)-lipgloss.Width(hint)-4)
	row := head + " " + t.Subtle.Render(styles.Truncate(summary, maxSummary)) + hint
	return " " + row
}

func (m Model) viewEmptyConversation(s *session, width int) string {
	t := m.theme
	var caps []string
	if s.client != nil {
		if s.client.Capabilities.LoadSession {
			caps = append(caps, "resumable")
		}
		if s.client.Capabilities.PromptCapabilities.Image {
			caps = append(caps, "images")
		}
		if s.client.Capabilities.PromptCapabilities.EmbeddedContent {
			caps = append(caps, "embedded files")
		}
	}
	sub := fmt.Sprintf("Connected to %s", s.agent.Name)
	if len(caps) > 0 {
		sub += "\nCapabilities: " + strings.Join(caps, " · ")
	}
	hints := []string{
		t.KeyHint("@file", "attach project files directly in your prompt"),
		t.KeyHint("/cmd ", "discover built-in or agent slash commands"),
		t.KeyHint("!cmd ", "run local shell commands in project root"),
	}
	return t.EmptyState(s.agent.Name+" is ready", sub, hints, width)
}

func (m Model) viewLoadingBar(s *session, _ int) string {
	if s == nil || (s.state != stateConnecting && s.state != stateBusy) {
		return ""
	}
	phase := "Working" + m.theme.Glyphs.Ellipsis
	if s.state == stateConnecting {
		phase = "Connecting" + m.theme.Glyphs.Ellipsis
	} else if s.thinking {
		phase = "Thinking" + m.theme.Glyphs.Ellipsis
	}
	elapsed := ""
	if !s.busySince.IsZero() {
		d := time.Since(s.busySince)
		if d >= time.Minute {
			elapsed = fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
		} else {
			elapsed = fmt.Sprintf("%ds", int(d.Seconds()))
		}
	}
	frame := m.spinFrame
	if m.cfg.ReducedMotion {
		frame = 0
	}
	return m.theme.LoadingFrame(frame, phase, elapsed)
}

func (m Model) viewSidebar(s *session, width, height int) string {
	t := m.theme
	inner := max(8, width-4)
	maxLines := max(2, height-2)
	var lines []string
	lines = append(lines, t.PanelHeader("SESSION", inner, false))
	lines = append(lines, lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(styles.Truncate(s.agent.Name, inner)))
	if model := s.modelDisplayName(); model != "" {
		lines = append(lines, t.Muted.Render("model: ")+lipgloss.NewStyle().Foreground(t.Secondary).Bold(true).Render(styles.Truncate(model, max(4, inner-7))))
	}
	lines = append(lines, t.Muted.Render(styles.Truncate(prettyDir(s.cwd), inner)))
	if m.branch != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("git: "+m.branch, inner)))
	}
	if s.currentMode != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("mode: "+s.currentMode, inner)))
	}
	if s.currentThoughtLevel != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("thinking: "+s.currentThoughtLevel, inner)))
	}
	if s.client != nil && s.client.TierName != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("tier: "+s.client.TierName, inner)))
	}
	if s.client != nil && s.client.SessionID != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("id: "+s.client.SessionID, inner)))
	}
	if s.usageSize > 0 {
		pct := float64(s.usageUsed) / float64(s.usageSize) * 100
		label := fmt.Sprintf("ctx: %s/%s (%.0f%%)", styles.FormatCount(s.usageUsed), styles.FormatCount(s.usageSize), pct)
		lines = append(lines, t.Muted.Render(styles.Truncate(label, inner)))
		lines = append(lines, t.ProgressBar(s.usageUsed, s.usageSize, max(6, inner)))
	}
	if s.usageCost != nil {
		lines = append(lines, t.Muted.Render(styles.Truncate(fmt.Sprintf("cost: %.4f %s", s.usageCost.Amount, s.usageCost.Currency), inner)))
	}
	if len(s.changeOrder) > 0 && len(lines) < maxLines-2 {
		lines = append(lines, t.Muted.Render(fmt.Sprintf("%d file(s) changed", len(s.changeOrder))))
	}

	if len(s.plan) > 0 && len(lines) < maxLines-2 {
		lines = append(lines, "")
		lines = append(lines, t.SectionHeader("PLAN", inner))
		for _, p := range s.plan {
			if len(lines) >= maxLines {
				break
			}
			var ic string
			st := t.PlanPending
			switch p.Status {
			case "completed":
				ic = t.IconSuccess.Render(styles.TodoDone)
				st = t.PlanDone
			case "in_progress":
				ic = t.IconPending.Render(styles.TodoProgress)
				st = t.PlanActive
			default:
				ic = t.Muted.Render(styles.TodoPending)
			}
			lines = append(lines, ic+" "+st.Render(styles.Truncate(p.Content, max(4, inner-2))))
		}
	}

	if len(s.terminals) > 0 && len(lines) < maxLines-2 {
		lines = append(lines, "")
		lines = append(lines, t.SectionHeader("TERMINALS", inner))
		for id, desc := range s.terminals {
			if len(lines) >= maxLines {
				break
			}
			lines = append(lines, t.Muted.Render(styles.Truncate(id+": "+desc, inner)))
		}
	}

	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return t.SidebarBox.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

func overlayBottom(base, popup string, width, height int) string {
	baseLines := strings.Split(base, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}
	if len(baseLines) > height {
		baseLines = baseLines[:height]
	}
	popLines := strings.Split(popup, "\n")
	if len(popLines) > height {
		popLines = popLines[len(popLines)-height:]
	}
	start := height - len(popLines)
	for i, pl := range popLines {
		baseLines[start+i] = lipgloss.NewStyle().Width(width).Render(pl)
	}
	return strings.Join(baseLines, "\n")
}

func highlightMatch(text, query string, normalSt, matchSt lipgloss.Style) string {
	if query == "" {
		return normalSt.Render(text)
	}
	idx := strings.Index(strings.ToLower(text), strings.ToLower(query))
	if idx < 0 {
		return normalSt.Render(text)
	}
	end := idx + len(query)
	return normalSt.Render(text[:idx]) + matchSt.Render(text[idx:end]) + normalSt.Render(text[end:])
}

func (m Model) viewCompletionPopup(width int) string {
	t := m.theme
	if m.atActive && len(m.atMatches) > 0 {
		total := len(m.atMatches)
		boxW := min(width, 68)
		innerW := max(10, boxW-4)
		limit := min(completionPopupMaxRows, total)
		start := adjustScrollOffset(m.atCursor, m.atOffset, limit, total)
		end := min(total, start+limit)

		meta := fmt.Sprintf("%d/%d", m.atCursor+1, total)
		rows := []string{t.PanelHeader("FILES", innerW, true, meta), ""}

		itemRows := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			f := m.atMatches[i]
			label := styles.Truncate(f, max(8, innerW-3))
			if i == m.atCursor {
				itemRows = append(itemRows, t.SelectedRow(innerW, styles.RowSeg{Text: label, FG: t.FgBase, Bold: true}))
			} else {
				itemRows = append(itemRows, "  "+highlightMatch(label, m.atQuery, t.Subtle, t.Key))
			}
		}
		if bar := t.RenderScrollbar(total, limit, start, len(itemRows)); bar != nil && innerW > 10 {
			itemRows = styles.AttachScrollbar(itemRows, bar, innerW-1)
		}
		rows = append(rows, itemRows...)
		hint := t.Muted.Render(t.Truncate("↑/↓ move "+t.Glyphs.Sep+" enter attach "+t.Glyphs.Sep+" esc close", innerW))
		if t.ASCII {
			hint = t.Muted.Render(t.Truncate("up/down move | enter attach | esc close", innerW))
		}
		rows = append(rows, hint)
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	if m.slActive && len(m.slMatches) > 0 {
		total := len(m.slMatches)
		boxW := min(width, 92)
		innerW := max(16, boxW-4)
		limit := min(completionPopupMaxRows, total)
		start := adjustScrollOffset(m.slCursor, m.slOffset, limit, total)
		end := min(total, start+limit)

		meta := fmt.Sprintf("%d/%d", m.slCursor+1, total)
		headerLabel := "COMMANDS"
		if s := m.activeSession(); s != nil && s.agent.ShortName != "" && innerW >= 40 {
			headerLabel = "Commands " + t.Glyphs.Sep + " " + s.agent.ShortName
		}
		rows := []string{t.PanelHeader(headerLabel, innerW, true, meta), ""}

		// Clean 2-column layout (name | description) with optional muted "agent" tag
		// only on non-builtin exceptions. Full signature + arg hint live cleanly in
		// the detail strip below so no single long hint steals columns from every row.
		bar := t.RenderScrollbar(total, limit, start, end-start)
		rowW := innerW
		if bar != nil && innerW > 14 {
			rowW = innerW - 2 // leave a 1-cell breathing gap before the scrollbar track
		}

		nameCol := 8
		for i := start; i < end; i++ {
			if nl := lipgloss.Width("/" + m.slMatches[i].name); nl > nameCol {
				nameCol = nl
			}
		}
		nameCol = min(nameCol, max(10, rowW/3))

		itemRows := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			c := m.slMatches[i]
			nameStr := t.Truncate("/"+c.name, nameCol)
			namePad := strings.Repeat(" ", max(0, nameCol-lipgloss.Width(nameStr)))

			tag := ""
			if !c.builtin {
				tag = "agent"
			}
			tagReserve := 0
			if tag != "" && rowW > nameCol+16 {
				tagReserve = len(tag) + 2
			} else {
				tag = ""
			}
			descW := max(4, rowW-2-nameCol-2-tagReserve)
			descStr := t.Truncate(c.desc, descW)
			descPad := strings.Repeat(" ", max(0, descW-lipgloss.Width(descStr)))

			if i == m.slCursor {
				segs := []styles.RowSeg{
					{Text: nameStr + namePad + "  ", FG: t.Primary, Bold: true},
					{Text: descStr + descPad, FG: t.FgBase},
				}
				if tag != "" {
					segs = append(segs, styles.RowSeg{Text: "  " + tag, FG: t.Info, Italic: true})
				}
				itemRows = append(itemRows, t.SelectedRow(rowW, segs...))
			} else {
				nameRend := highlightMatch(nameStr, m.slQuery, lipgloss.NewStyle().Foreground(t.FgBase), t.Key)
				line := "  " + nameRend + namePad + "  " + t.Muted.Render(descStr+descPad)
				if tag != "" {
					line += "  " + lipgloss.NewStyle().Foreground(t.Info).Italic(true).Render(tag)
				}
				itemRows = append(itemRows, line)
			}
		}
		if bar != nil && innerW > 14 {
			// Insert 1-cell gap between row content and scrollbar track.
			spaced := make([]string, len(itemRows))
			for i, r := range itemRows {
				rw := lipgloss.Width(r)
				if rw < rowW {
					r += strings.Repeat(" ", rowW-rw)
				}
				spaced[i] = r + " "
			}
			itemRows = styles.AttachScrollbar(spaced, bar, innerW-1)
		}
		rows = append(rows, itemRows...)

		// Selected-command detail strip: full signature, arg hint, and source without truncation pressure.
		rows = append(rows, t.SectionLine.Render(strings.Repeat(t.Glyphs.SectionRule, innerW)))
		sel := m.slMatches[clampIndex(m.slCursor, total)]
		sig := "/" + sel.name
		if sel.hint != "" {
			sig += " " + sel.hint
		}
		src := ""
		if !sel.builtin {
			src = " [agent]"
		}
		detailText := sel.desc + src
		availDesc := max(4, innerW-lipgloss.Width(sig)-3)
		rows = append(rows, t.Key.Render(t.Truncate(sig, max(8, innerW-4)))+" "+t.Subtle.Render(t.Truncate(detailText, availDesc)))

		hint := t.Muted.Render(t.Truncate("↑/↓ move "+t.Glyphs.Sep+" tab fill "+t.Glyphs.Sep+" enter run "+t.Glyphs.Sep+" esc close", innerW))
		if t.ASCII {
			hint = t.Muted.Render(t.Truncate("up/down move | tab fill | enter run | esc close", innerW))
		}
		rows = append(rows, hint)
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	return ""
}
