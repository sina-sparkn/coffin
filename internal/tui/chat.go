package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

func (m Model) viewChat() string {
	t := m.theme
	s := m.activeSession()
	if s == nil {
		return m.viewLauncher()
	}

	// Visual cleanup: when the sidebar is open, don't repeat directory, branch,
	// model, mode, and context percentage in the top header bar.
	headerMeta := ""
	if m.sidebarWidth() == 0 {
		var meta []string
		meta = append(meta, prettyDir(s.cwd))
		if m.branch != "" {
			meta = append(meta, m.branch)
		}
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
		headerMeta = strings.Join(meta, " · ")
	}
	header := t.RenderHeader(m.width, headerMeta)

	tabBar := m.viewTabBar()

	cw := m.chatWidth()
	ch := m.chatHeight()
	centerPane := lipgloss.NewStyle().Width(cw).Height(ch).Render(s.vp.View())
	mainPane := centerPane
	if dw := m.dirWidth(); dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, s.cwd, dw, ch), " ", mainPane)
	}
	if sw := m.sidebarWidth(); sw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, mainPane, " ", m.viewSidebar(s, sw, ch))
	}

	popup := m.viewCompletionPopup(cw)
	queueBar := m.viewPromptQueue(s, m.width)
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
	if model := s.modelDisplayName(); model != "" {
		statusText += " · " + model
	}
	footerLeft := " " + dot + " " + t.Muted.Render(styles.Truncate(statusText, max(12, m.width/2)))
	rightMax := max(8, m.width-lipgloss.Width(footerLeft)-2)

	// Visual cleanup: concise 3-hint footer (^k, ^g, and the single context-relevant hint).
	var footerRight string
	if m.notice != "" {
		kind := m.noticeKind
		if kind == "" {
			kind = styles.BadgeKindWarn
		}
		footerRight = t.Toast(kind, m.notice, rightMax)
	} else {
		ctxHint := t.KeyHint("tab", "files")
		switch {
		case m.convSearchActive:
			ctxHint = t.KeyHint("enter", "next")
		case s.state == stateBusy && strings.TrimSpace(val) != "":
			ctxHint = t.KeyHint("enter", "queue")
		case s.state == stateBusy || s.state == stateConnecting:
			ctxHint = t.KeyHint("esc", "stop")
		case len(s.changeOrder) > 0:
			ctxHint = t.KeyHint("^y", fmt.Sprintf("changes(%d)", len(s.changeOrder)))
		}
		footerRight = strings.Join([]string{
			ctxHint,
			t.KeyHint("^k", "cmds"),
			t.KeyHint("^g", "help"),
		}, t.Muted.Render(" · "))
		if lipgloss.Width(footerRight) > rightMax {
			footerRight = t.KeyHint("^k", "cmds") + t.Muted.Render(" · ") + t.KeyHint("^g", "help")
		}
	}
	gap := max(1, m.width-lipgloss.Width(footerLeft)-lipgloss.Width(footerRight)-1)
	footer := footerLeft + strings.Repeat(" ", gap) + footerRight

	parts := []string{header, tabBar, mainPane}
	if popup != "" {
		parts = append(parts, popup)
	}
	if queueBar != "" {
		parts = append(parts, queueBar)
	}
	if searchBar != "" {
		parts = append(parts, searchBar)
	}
	parts = append(parts, promptRow, footer)
	return strings.Join(parts, "\n")
}

// viewTabBar renders session tabs with distinct unread (•), busy (·), asking (?),
// and exited (×) markers, collapsing overflow with ‹ N more ›.
func (m Model) viewTabBar() string {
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
		return ""
	}
	// Reserve room for overflow badges if needed.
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
	if totalW <= availW {
		return strings.Join(all, " ")
	}

	start, end := m.activeIdx, m.activeIdx
	used := lipgloss.Width(all[m.activeIdx])
	reserve := 12 // enough for "‹ 9 more ›"
	for {
		expanded := false
		if end+1 < len(all) && used+1+lipgloss.Width(all[end+1])+reserve <= availW {
			end++
			used += 1 + lipgloss.Width(all[end])
			expanded = true
		}
		if start-1 >= 0 && used+1+lipgloss.Width(all[start-1])+reserve <= availW {
			start--
			used += 1 + lipgloss.Width(all[start])
			expanded = true
		}
		if !expanded {
			break
		}
	}
	var out []string
	if start > 0 {
		out = append(out, t.Muted.Render(fmt.Sprintf("‹ %d more", start)))
	}
	out = append(out, all[start:end+1]...)
	if rem := len(all) - 1 - end; rem > 0 {
		out = append(out, t.Muted.Render(fmt.Sprintf("%d more ›", rem)))
	}
	return strings.Join(out, " ")
}

func (m Model) viewPromptQueue(s *session, width int) string {
	if s == nil || len(s.queue) == 0 {
		return ""
	}
	t := m.theme
	preview := styles.Truncate(strings.ReplaceAll(s.queue[0], "\n", " "), max(12, width-40))
	head := t.Badge(styles.BadgeKindInfo, fmt.Sprintf("QUEUED %d", len(s.queue)))
	row := head + " " + t.Subtle.Render(preview) + " " + t.Muted.Render("alt+e edit · alt+d drop")
	return " " + styles.Truncate(row, max(12, width-2))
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
	sub := fmt.Sprintf("Connected to %s in %s", s.agent.Name, prettyDir(s.cwd))
	if model := s.modelDisplayName(); model != "" {
		sub += "\nModel: " + model
	}
	if len(caps) > 0 {
		sub += "\nCapabilities: " + strings.Join(caps, " · ")
	}
	hints := []string{
		t.KeyHint("@file", "attach project files directly in your prompt"),
		t.KeyHint("/cmd ", "discover built-in or agent slash commands"),
		t.KeyHint("!cmd ", "run local shell commands in project root"),
		t.KeyHint("^k   ", "open command palette for quick actions"),
	}
	return t.EmptyState(s.agent.Name+" is ready", sub, hints, width)
}

func (m Model) viewLoadingBar(s *session, _ int) string {
	if s == nil || (s.state != stateConnecting && s.state != stateBusy) {
		return ""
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
	return m.theme.CoffinAnimFrame(m.spinFrame, elapsed)
}

func (m Model) viewSidebar(s *session, width, height int) string {
	t := m.theme
	inner := max(8, width-4)
	maxLines := max(2, height-2)
	var lines []string
	lines = append(lines, t.SectionHeader("SESSION", inner))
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
		lines = append(lines, t.Key.Render("^y ")+t.Muted.Render(fmt.Sprintf("%d file(s) changed", len(s.changeOrder))))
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

func (m Model) viewCompletionPopup(width int) string {
	t := m.theme
	if m.atActive && len(m.atMatches) > 0 {
		total := len(m.atMatches)
		boxW := min(width, 68)
		innerW := max(10, boxW-4)
		limit := min(completionPopupMaxRows, total)
		start := adjustScrollOffset(m.atCursor, m.atOffset, limit, total)
		end := min(total, start+limit)

		meta := fmt.Sprintf("%d–%d of %d", start+1, end, total)
		if start > 0 {
			meta = "↑ " + meta
		}
		if end < total {
			meta += " ↓"
		}
		badge := t.Badge(styles.BadgeKindInfo, "FILES")
		gap := max(1, innerW-lipgloss.Width(badge)-lipgloss.Width(meta))
		rows := []string{badge + strings.Repeat(" ", gap) + t.Muted.Render(meta)}

		for i := start; i < end; i++ {
			f := m.atMatches[i]
			label := styles.Truncate(f, max(8, innerW-3))
			if i == m.atCursor {
				rows = append(rows, t.SelectedRow(innerW, styles.RowSeg{Text: label, FG: t.FgBase, Bold: true}))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(label))
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	if m.slActive && len(m.slMatches) > 0 {
		total := len(m.slMatches)
		boxW := min(width, 80)
		innerW := max(12, boxW-4)
		limit := min(completionPopupMaxRows, total)
		start := adjustScrollOffset(m.slCursor, m.slOffset, limit, total)
		end := min(total, start+limit)

		meta := fmt.Sprintf("%d–%d of %d · ↑/↓ scroll", start+1, end, total)
		if innerW < 42 {
			meta = fmt.Sprintf("%d–%d/%d", start+1, end, total)
		}
		if start > 0 {
			meta = "↑ " + meta
		}
		if end < total {
			meta += " ↓"
		}
		headerLabel := "COMMANDS"
		if s := m.activeSession(); s != nil && s.agent.ShortName != "" && innerW >= 46 {
			headerLabel = "COMMANDS · " + s.agent.ShortName
		}
		badge := t.Badge(styles.BadgeKindPrimary, headerLabel)
		gap := max(1, innerW-lipgloss.Width(badge)-lipgloss.Width(meta))
		rows := []string{badge + strings.Repeat(" ", gap) + t.Muted.Render(meta)}

		// Align command column cleanly across the visible slice.
		cmdCol := 10
		for i := start; i < end; i++ {
			l := len(m.slMatches[i].name) + 1
			if m.slMatches[i].hint != "" {
				l += 1 + len(m.slMatches[i].hint)
			}
			if l > cmdCol {
				cmdCol = l
			}
		}
		cmdCol = min(cmdCol, max(10, innerW/2-2))

		for i := start; i < end; i++ {
			c := m.slMatches[i]
			cmd := "/" + c.name
			if c.hint != "" {
				cmd += " " + c.hint
			}
			cmd = styles.Truncate(cmd, cmdCol)
			pad := strings.Repeat(" ", max(0, cmdCol-lipgloss.Width(cmd)))
			tag := ""
			if !c.builtin && innerW >= 54 {
				tag = " agent"
			}
			descW := max(4, innerW-cmdCol-len(tag)-4)
			desc := styles.Truncate(c.desc, descW)
			if i == m.slCursor {
				segs := []styles.RowSeg{
					{Text: cmd + pad, FG: t.Secondary, Bold: true},
					{Text: "  " + desc, FG: t.FgBase},
				}
				if tag != "" {
					segs = append(segs, styles.RowSeg{Text: tag, FG: t.Info, Italic: true})
				}
				rows = append(rows, t.SelectedRow(innerW, segs...))
			} else {
				line := "  " + lipgloss.NewStyle().Foreground(t.FgBase).Render(cmd) + pad + "  " + t.Muted.Render(desc)
				if tag != "" {
					line += lipgloss.NewStyle().Foreground(t.Info).Italic(true).Render(tag)
				}
				rows = append(rows, line)
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	return ""
}
