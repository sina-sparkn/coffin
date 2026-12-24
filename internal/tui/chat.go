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

	var meta []string
	meta = append(meta, prettyDir(s.cwd))
	if m.branch != "" {
		meta = append(meta, m.branch)
	}
	if s.currentMode != "" {
		meta = append(meta, s.currentMode)
	}
	if s.usageSize > 0 {
		pct := float64(s.usageUsed) / float64(s.usageSize) * 100
		meta = append(meta, fmt.Sprintf("%.0f%%", pct))
	}
	header := t.RenderHeader(m.width, strings.Join(meta, " · "))

	var tabs []string
	for i, ss := range m.sessions {
		icon := ""
		switch ss.state {
		case stateBusy, stateConnecting:
			icon = " ·"
		case stateAsking:
			icon = " ?"
		case stateExited:
			icon = " ×"
		}
		label := fmt.Sprintf("%d:%s%s", i+1, styles.Truncate(ss.title, 18), icon)
		if i == m.activeIdx {
			tabs = append(tabs, t.TabActive.Render(label))
		} else {
			tabs = append(tabs, t.TabInactive.Render(label))
		}
	}
	tabBar := strings.Join(tabs, " ")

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
	m.input.SetWidth(max(12, m.width-9))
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
	footerLeft := " " + dot + " " + t.Muted.Render(styles.Truncate(s.agent.ShortName, max(8, m.width/4)))
	rightMax := max(8, m.width-lipgloss.Width(footerLeft)-2)
	var footerRight string
	switch {
	case m.notice != "":
		kind := m.noticeKind
		if kind == "" {
			kind = styles.BadgeKindWarn
		}
		footerRight = t.Toast(kind, m.notice, rightMax)
	case s.state == stateBusy || s.state == stateConnecting:
		footerRight = t.KeyHint("esc", "stop") + t.Muted.Render(" · ") + t.KeyHint("^k", "cmds") + t.Muted.Render(" · ") + t.KeyHint("^g", "help")
	default:
		full := strings.Join([]string{
			t.KeyHint("^k", "cmds"),
			t.KeyHint("tab", "files"),
			t.KeyHint("^o", "tools"),
			t.KeyHint("^d", "info"),
			t.KeyHint("^n", "new"),
			t.KeyHint("^r", "sessions"),
			t.KeyHint("^g", "help"),
		}, t.Muted.Render(" · "))
		if lipgloss.Width(full) <= rightMax {
			footerRight = full
		} else {
			footerRight = t.KeyHint("^k", "cmds") + t.Muted.Render(" · ") + t.KeyHint("^g", "help")
		}
	}
	gap := max(1, m.width-lipgloss.Width(footerLeft)-lipgloss.Width(footerRight)-1)
	footer := footerLeft + strings.Repeat(" ", gap) + footerRight

	parts := []string{header, tabBar, mainPane}
	if popup != "" {
		parts = append(parts, popup)
	}
	parts = append(parts, promptRow, footer)
	return strings.Join(parts, "\n")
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
	lines = append(lines, t.Subtle.Render(styles.Truncate(s.agent.Name, inner)))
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
		boxW := min(width, 64)
		var rows []string
		for i, f := range m.atMatches {
			label := styles.Truncate(f, max(8, boxW-6))
			if i == m.atCursor {
				rows = append(rows, t.Key.Render(styles.Pointer+" ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(label))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(label))
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	if m.slActive && len(m.slMatches) > 0 {
		boxW := min(width, 78)
		var rows []string
		limit := min(8, len(m.slMatches))
		for i := 0; i < limit; i++ {
			c := m.slMatches[i]
			line := "/" + c.name
			if c.hint != "" {
				line += " " + c.hint
			}
			desc := styles.Truncate(c.desc, max(6, boxW-lipgloss.Width(line)-8))
			if i == m.slCursor {
				rows = append(rows, t.Key.Render(styles.Pointer+" ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(line)+"  "+t.Muted.Render(desc))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(line)+"  "+t.Muted.Render(desc))
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	return ""
}
