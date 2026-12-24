package tui

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"coffin/internal/agents"
	"coffin/internal/styles"
)

type launcherSection struct {
	title    string
	subtitle string
	start    int // index into visible slice
	count    int
}

// launcherVisibleAgents returns installed agents first, followed by missing agents.
func (m Model) launcherVisibleAgents() (ready, missing []agents.Agent) {
	for _, a := range m.filteredAgents {
		if m.agentAvail[a.Identity] {
			ready = append(ready, a)
		} else {
			missing = append(missing, a)
		}
	}
	return ready, missing
}

func (m Model) launcherMissingExpanded() bool {
	if m.showMissingAgents {
		return true
	}
	q := strings.TrimSpace(m.launcherFilter.Value())
	if q != "" && !strings.HasPrefix(q, ":") {
		return true
	}
	// If no agents are installed at all, show the catalog so first-run users see install hints.
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			return false
		}
	}
	return true
}

func (m Model) launcherMainWidth() int {
	dw := m.dirWidth()
	if dw > 0 {
		return max(32, min(104, m.width-dw-4))
	}
	return max(32, min(104, m.width-4))
}

func launcherColsForWidth(mainW int) int {
	switch {
	case mainW >= 92:
		return 3
	case mainW >= 58:
		return 2
	default:
		return 1
	}
}

// launcherGridSections partitions visible agents into Toad-style sections and
// guarantees cursor ordering matches the rendered card grid.
func (m Model) launcherGridSections() (ready, missing, ordered []agents.Agent, sections []launcherSection) {
	ready, missing = m.launcherVisibleAgents()
	expandMissing := m.launcherMissingExpanded()

	appendGroup := func(title, subtitle string, items []agents.Agent) {
		if len(items) == 0 {
			return
		}
		sections = append(sections, launcherSection{
			title:    title,
			subtitle: subtitle,
			start:    len(ordered),
			count:    len(items),
		})
		ordered = append(ordered, items...)
	}

	if !expandMissing && len(ready) > 0 {
		appendGroup("Installed", "Ready to launch", ready)
		return ready, missing, ordered, sections
	}

	// Expanded view: group Recommended, Coding agents, and Chat & Assistants like Toad.
	all := append(append([]agents.Agent{}, ready...), missing...)
	var rec, coding, other []agents.Agent
	for _, a := range all {
		switch {
		case a.Recommended:
			rec = append(rec, a)
		case a.Type == "coding":
			coding = append(coding, a)
		default:
			other = append(other, a)
		}
	}
	appendGroup("Recommended", "Best of the bunch", rec)
	appendGroup("Coding agents", "Build software with AI", coding)
	appendGroup("Chat & Assistants", "General-purpose agents", other)
	return ready, missing, ordered, sections
}

func (m Model) renderAgentCard(a agents.Agent, cardW int, cardH int, selected bool, focused bool) string {
	t := m.theme
	avail := m.agentAvail[a.Identity]
	innerW := max(8, cardW-4)

	var bg color.Color = lipgloss.NoColor{}
	borderColor := t.Palette.BorderMuted
	nameFG := t.FgBase
	if !avail && !selected {
		nameFG = t.FgSubtle
	}
	if selected {
		if focused {
			bg = t.SelectionBg
			borderColor = t.Primary
			nameFG = t.FgBase
		} else {
			bg = t.BgElevated
			borderColor = t.Secondary
		}
	}
	if t.NoColor {
		bg = lipgloss.NoColor{}
	}

	cell := func(text string, fg color.Color, bold, italic bool) string {
		st := lipgloss.NewStyle().Background(bg).Foreground(fg)
		if bold {
			st = st.Bold(true)
		}
		if italic {
			st = st.Italic(true)
		}
		return st.Render(text)
	}
	fillLine := func(content string, used int) string {
		if pad := innerW - used; pad > 0 {
			return content + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad))
		}
		return content
	}

	// Right-side pill badge ("ready" if installed).
	pillText := ""
	pillBG := t.BgElevated
	pillFG := t.FgMuted
	if avail {
		pillText = "ready"
		pillBG = t.Success
		pillFG = t.BgBase
	}
	pill := ""
	pillW := 0
	if innerW >= 20 && pillText != "" {
		pillStyle := lipgloss.NewStyle().Background(pillBG).Foreground(pillFG).Bold(true).Padding(0, 1)
		pill = pillStyle.Render(pillText)
		pillW = lipgloss.Width(pill)
	}

	// Left-side status dot + clean name.
	dotChar := styles.DotMissing
	dotFG := t.FgMuted
	if avail {
		dotChar = styles.DotReady
		dotFG = t.Success
	}
	prefix := dotChar + " "
	maxNameW := max(4, innerW-lipgloss.Width(prefix)-pillW-1)
	nameStr := styles.Truncate(a.Name, maxNameW)
	left := cell(prefix, dotFG, avail || selected, false) +
		cell(nameStr, nameFG, true, false)
	leftW := lipgloss.Width(left)
	row1 := left
	if pillW > 0 {
		gap := max(1, innerW-leftW-pillW)
		row1 += lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", gap)) + pill
	} else {
		row1 = fillLine(left, leftW)
	}

	// Row 2: concise command line (full description lives cleanly in bottom detailBar).
	cmdFG := t.FgMuted
	if selected && avail {
		cmdFG = t.FgSubtle
	}
	cmdStr := styles.Truncate(a.Command, innerW)
	row2 := fillLine(cell(cmdStr, cmdFG, false, false), lipgloss.Width(cmdStr))

	cardLines := []string{row1, row2}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Background(bg).
		Padding(0, 1).
		Width(cardW)
	if selected && t.NoColor {
		box = box.Reverse(true)
	}
	return box.Render(strings.Join(cardLines, "\n"))
}

func (m Model) viewLauncherHero(mainW, bodyH, readyCount int) string {
	t := m.theme
	readyBadge := t.Badge(styles.BadgeKindSuccess, fmt.Sprintf("%d/%d ready", readyCount, len(m.catalog)))

	if bodyH < 20 || mainW < 54 {
		line := t.RenderLogo(max(12, mainW-20), true) + "  " + readyBadge
		return " " + line
	}

	logo := t.RenderLogo(max(33, mainW-24), false)
	meta := t.Muted.Render("Universal ACP agent shell") + "  " + readyBadge
	if m.lastSession != nil {
		meta += "\n" + t.Muted.Render("Last: "+styles.Truncate(m.lastSession.Title, max(12, mainW-48)))
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, logo, "    ", meta)
}

func (m Model) viewLauncher() string {
	t := m.theme
	header := t.RenderHeader(m.width, prettyDir(m.cwd))

	dw := m.dirWidth()
	mainW := m.launcherMainWidth()
	bodyH := max(8, m.height-3)

	readyCount := 0
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			readyCount++
		}
	}

	hero := m.viewLauncherHero(mainW, bodyH, readyCount)
	m.launcherFilter.SetWidth(max(12, mainW-6))
	filterStyle := t.FilterBoxFocus
	if m.dirs.focused {
		filterStyle = t.FilterBox
	}
	filterBox := filterStyle.Width(mainW).Render(m.launcherFilter.View())

	_, missing, visible, sections := m.launcherGridSections()
	expandMissing := m.launcherMissingExpanded()
	cols := launcherColsForWidth(mainW)

	// Estimate whether the grid will scroll so cards leave clean room for the scrollbar.
	// Reserve 1 gap + 1 scrollbar cell when scrolling so right card borders stay intact.
	topGap := 0
	if bodyH >= 24 {
		topGap = 1
	}
	cardH := 4
	detailH := 0
	if bodyH >= 18 && len(visible) > 0 {
		detailH = 1
	}
	missingH := 0
	if len(missing) > 0 && !m.installedOnly {
		missingH = 1
	}
	bottomPad := 0
	if detailH > 0 || missingH > 0 {
		bottomPad = 1
	}
	usedTop := topGap + lipgloss.Height(hero) + 1 + lipgloss.Height(filterBox) + 1
	availH := max(cardH, bodyH-usedTop-detailH-missingH-bottomPad)
	estH := 0
	for sIdx, sec := range sections {
		if sIdx > 0 {
			estH++
		}
		estH++ // header
		estH += ((sec.count + cols - 1) / cols) * cardH
	}
	gridW := mainW
	hasScroll := estH > availH && mainW > 28
	if hasScroll {
		gridW = mainW - 2
	}

	// Compute per-column card widths so the grid aligns cleanly inside gridW.
	baseCardW := max(20, (gridW-(cols-1)*2)/cols)
	remCardW := gridW - (cols-1)*2 - cols*baseCardW
	cardWidthAt := func(c int) int {
		if c < remCardW {
			return baseCardW + 1
		}
		return baseCardW
	}

	// Build flat visual rows (spacers + calm section headers + card rows).
	type gridRow struct {
		content string
		height  int
	}
	var visualRows []gridRow
	selectedRow := 0

	cursor := m.launcherCursor
	if cursor >= len(visible) {
		cursor = max(0, len(visible)-1)
	}

	for sIdx, sec := range sections {
		if sIdx > 0 {
			visualRows = append(visualRows, gridRow{content: "", height: 1})
		}
		head := t.SectionHeader(strings.ToUpper(sec.title)+fmt.Sprintf(" (%d)", sec.count), gridW)
		visualRows = append(visualRows, gridRow{content: head, height: 1})

		for i := 0; i < sec.count; i += cols {
			var rowCards []string
			hasSelected := false
			for c := 0; c < cols && i+c < sec.count; c++ {
				idx := sec.start + i + c
				sel := idx == cursor
				if sel {
					hasSelected = true
				}
				rowCards = append(rowCards, m.renderAgentCard(visible[idx], cardWidthAt(c), cardH, sel, !m.dirs.focused))
			}
			var rowStr string
			if len(rowCards) == 1 {
				rowStr = rowCards[0]
			} else {
				args := make([]string, 0, len(rowCards)*2-1)
				for k, rc := range rowCards {
					if k > 0 {
						args = append(args, "  ")
					}
					args = append(args, rc)
				}
				rowStr = lipgloss.JoinHorizontal(lipgloss.Top, args...)
			}
			if hasSelected {
				selectedRow = len(visualRows)
			}
			visualRows = append(visualRows, gridRow{content: rowStr, height: lipgloss.Height(rowStr)})
		}
	}

	// Single calm detail line for the highlighted agent (no repetition inside cards).
	detailBar := ""
	if detailH > 0 && cursor < len(visible) {
		sel := visible[cursor]
		if !m.agentAvail[sel.Identity] && sel.InstallHint != "" {
			detailBar = " " + t.Key.Render("install:") + " " + t.Muted.Render(styles.Truncate(sel.InstallHint, max(12, mainW-12)))
		} else {
			detailBar = " " + t.Muted.Render(styles.Truncate(sel.Description, max(12, mainW-4)))
		}
	}

	missingLine := ""
	if missingH > 0 {
		toggle := "▸"
		if expandMissing {
			toggle = "▾"
		}
		missingLine = " " + t.Muted.Render(fmt.Sprintf("%s Not installed (%d)", toggle, len(missing)))
	}

	// Window visual rows to include selectedRow while maximizing visible cards.
	startRow := 0
	endRow := 0
	if len(visualRows) > 0 {
		startRow = selectedRow
		used := visualRows[selectedRow].height
		if startRow > 0 && visualRows[startRow-1].height == 1 && used+1 <= availH {
			startRow--
			used++
		}
		endRow = selectedRow + 1
		for {
			expanded := false
			if endRow < len(visualRows) && used+visualRows[endRow].height <= availH {
				used += visualRows[endRow].height
				endRow++
				expanded = true
			}
			if startRow > 0 && used+visualRows[startRow-1].height <= availH {
				startRow--
				used += visualRows[startRow].height
				expanded = true
			}
			if !expanded {
				break
			}
		}
	}

	var parts []string
	if topGap > 0 {
		parts = append(parts, "")
	}
	parts = append(parts, hero, "", filterBox, "")
	if len(visible) == 0 {
		msg := "none · type :command to launch custom ACP agent"
		if m.installedOnly {
			msg = "no installed agents match"
		}
		parts = append(parts, t.Muted.Render("  "+msg))
	} else {
		var gridLines []string
		for i := startRow; i < endRow; i++ {
			gridLines = append(gridLines, strings.Split(visualRows[i].content, "\n")...)
		}
		if startRow > 0 || endRow < len(visualRows) {
			if bar := t.RenderScrollbar(len(visualRows), endRow-startRow, startRow, len(gridLines)); bar != nil && mainW > 24 {
				gridLines = styles.AttachScrollbar(gridLines, bar, mainW-1)
			}
		}
		parts = append(parts, strings.Join(gridLines, "\n"))
	}
	if bottomPad > 0 {
		parts = append(parts, "")
	}
	if missingLine != "" {
		parts = append(parts, missingLine)
	}
	if detailBar != "" {
		parts = append(parts, detailBar)
	}

	mainPane := lipgloss.NewStyle().Width(mainW).Height(bodyH).Render(strings.Join(parts, "\n"))
	if dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, m.cwd, dw, bodyH), "  ", mainPane)
	} else {
		mainPane = lipgloss.PlaceHorizontal(m.width, lipgloss.Center, mainPane)
	}

	footer := m.shortcutBar()
	return strings.Join([]string{header, mainPane, footer}, "\n")
}

func (m *Model) filterCatalog() {
	m.filteredAgents = agents.Filter(m.catalog, m.agentAvail, m.launcherFilter.Value(), m.installedOnly)
	_, _, ordered, _ := m.launcherGridSections()
	if len(ordered) == 0 || m.launcherCursor >= len(ordered) {
		m.launcherCursor = 0
	}
}

// moveLauncherCursor shifts the launcher cursor inside the Toad-style grid.
// linear=true steps 1 item at a time (ctrl+n/ctrl+p/left/right);
// linear=false steps by visual grid row (up/down).
func (m *Model) moveLauncherCursor(delta int, linear bool) {
	_, _, ordered, sections := m.launcherGridSections()
	if len(ordered) == 0 {
		m.launcherCursor = 0
		return
	}
	cur := m.launcherCursor
	if cur >= len(ordered) {
		cur = len(ordered) - 1
	}
	if linear {
		next := cur + delta
		if next < 0 {
			next = 0
		}
		if next >= len(ordered) {
			next = len(ordered) - 1
		}
		m.launcherCursor = next
		return
	}

	cols := launcherColsForWidth(m.launcherMainWidth())
	// Find which section contains cur so up/down respects section row boundaries.
	secIdx := 0
	for i, s := range sections {
		if cur >= s.start && cur < s.start+s.count {
			secIdx = i
			break
		}
	}
	sec := sections[secIdx]
	local := cur - sec.start
	col := local % cols
	row := local / cols
	lastRow := (sec.count - 1) / cols

	if delta > 0 {
		if row < lastRow {
			target := sec.start + min((row+1)*cols+col, sec.count-1)
			m.launcherCursor = target
		} else if secIdx+1 < len(sections) {
			ns := sections[secIdx+1]
			m.launcherCursor = ns.start + min(col, ns.count-1)
		}
	} else if delta < 0 {
		if row > 0 {
			m.launcherCursor = sec.start + (row-1)*cols + col
		} else if secIdx > 0 {
			ps := sections[secIdx-1]
			prevLastRow := (ps.count - 1) / cols
			m.launcherCursor = ps.start + min(prevLastRow*cols+col, ps.count-1)
		}
	}
}
