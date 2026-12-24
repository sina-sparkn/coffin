package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"coffin/internal/agents"
	"coffin/internal/styles"
)

func (m Model) viewLauncher() string {
	t := m.theme
	header := t.RenderHeader(m.width, prettyDir(m.cwd))

	dw := m.dirWidth()
	mainW := m.width - 2
	if dw > 0 {
		mainW = max(32, m.width-dw-3)
	}
	bodyH := max(8, m.height-3)

	readyCount := 0
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			readyCount++
		}
	}

	heroBadge := t.Badge(styles.BadgeKindSuccess, fmt.Sprintf("%d/%d ready", readyCount, len(m.catalog)))
	if m.installedOnly {
		heroBadge += " " + t.Badge(styles.BadgeKindInfo, "installed only")
	}
	heroLine := t.Gradient(styles.BrandMark+" COFFIN") + "  " + heroBadge
	if m.lastSession != nil && mainW >= 58 {
		heroLine += "  " + t.Muted.Render("last: "+styles.Truncate(m.lastSession.Title, max(10, mainW-48)))
	}
	hero := t.HeroCard.Width(mainW).Render(heroLine)

	m.launcherFilter.SetWidth(max(12, mainW-6))
	filterBox := t.FilterBox.Width(mainW).Render(m.launcherFilter.View())

	// Reserve space for detail card on standard+ terminals.
	detailH := 0
	var detailCard string
	if bodyH >= 18 && len(m.filteredAgents) > 0 && m.launcherCursor < len(m.filteredAgents) {
		sel := m.filteredAgents[m.launcherCursor]
		statusBadge := t.Badge(styles.BadgeKindSubtle, "not on PATH")
		if m.agentAvail[sel.Identity] {
			statusBadge = t.Badge(styles.BadgeKindSuccess, "ready")
		}
		var dlines []string
		dlines = append(dlines, t.Subtle.Render(styles.Truncate(sel.Description, max(16, mainW-6))))
		dlines = append(dlines, t.Muted.Render("cmd: "+styles.Truncate(sel.Command, max(16, mainW-11))))
		if !m.agentAvail[sel.Identity] && sel.InstallHint != "" {
			dlines = append(dlines, t.Key.Render("install: ")+t.Muted.Render(styles.Truncate(sel.InstallHint, max(12, mainW-15))))
		}
		detailCard = t.Card(t.AgentLabel.Render(sel.Name), statusBadge+" "+t.Badge(styles.BadgeKindSubtle, sel.Type), strings.Join(dlines, "\n"), mainW, false)
		detailH = lipgloss.Height(detailCard)
	}

	var lines []string
	lines = append(lines, hero, filterBox)

	maxRows := max(3, bodyH-6-detailH)
	start := 0
	if m.launcherCursor >= maxRows {
		start = m.launcherCursor - maxRows + 1
	}
	end := min(len(m.filteredAgents), start+maxRows)
	for i := start; i < end; i++ {
		a := m.filteredAgents[i]
		selected := !m.dirs.focused && i == m.launcherCursor
		dot := t.Muted.Render(styles.DotMissing)
		if m.agentAvail[a.Identity] {
			dot = t.IconSuccess.Render(styles.DotReady)
		}
		nameText := fmt.Sprintf("%-24s", styles.Truncate(a.Name, 24))
		if selected {
			cmd := t.Muted.Render(styles.Truncate(a.Command, max(8, mainW-34)))
			row := t.Key.Render(styles.Pointer+" ") + dot + " " + nameText + " " + cmd
			lines = append(lines, t.RowSelected.Width(mainW).Render(row))
		} else {
			tag := ""
			if a.Recommended && mainW >= 54 {
				tag = " " + t.Muted.Render("★")
			}
			lines = append(lines, "  "+dot+" "+t.Subtle.Render(nameText)+tag)
		}
	}
	if len(m.filteredAgents) == 0 {
		msg := "none · type :command to launch custom ACP agent"
		if m.installedOnly {
			msg = "no installed agents match · press ctrl+f to show all"
		}
		lines = append(lines, t.Muted.Render("  "+msg))
	}
	if detailCard != "" {
		lines = append(lines, "", detailCard)
	}

	mainPane := lipgloss.NewStyle().Width(mainW).Height(bodyH).Render(strings.Join(lines, "\n"))
	if dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, m.cwd, dw, bodyH), " ", mainPane)
	}

	footer := m.shortcutBar()
	return strings.Join([]string{header, mainPane, footer}, "\n")
}

func (m *Model) filterCatalog() {
	m.filteredAgents = agents.Filter(m.catalog, m.agentAvail, m.launcherFilter.Value(), m.installedOnly)
	if len(m.filteredAgents) == 0 || m.launcherCursor >= len(m.filteredAgents) {
		m.launcherCursor = 0
	}
}
