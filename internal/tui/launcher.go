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

func (m Model) readyAgentCount() int {
	readyCount := 0
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			readyCount++
		}
	}
	return readyCount
}

func (m Model) renderAgentCard(a agents.Agent, cardW int, cardH int, selected bool, focused bool) string {
	t := m.theme
	avail := m.agentAvail[a.Identity]
	// Border is 1 cell left + 1 cell right. We paint our own flush 1-cell inner
	// padding so the selection tint runs edge-to-edge with zero border-gap leak.
	innerW := max(12, cardW-2)
	contentW := max(10, innerW-2) // 1 cell inner left + 1 cell inner right padding
	showDesc := cardH >= 5

	var bg color.Color = lipgloss.NoColor{}
	borderColor := t.Palette.BorderMuted
	nameFG := t.FgBase
	descFG := t.FgMuted
	cmdFG := t.FgMuted
	if !avail && !selected {
		nameFG = t.FgSubtle
	}
	if selected {
		if focused {
			bg = t.SelectionBg
			borderColor = t.Primary
			nameFG = t.FgBase
			descFG = t.FgSubtle
			cmdFG = t.FgSubtle
		} else {
			bg = t.BgElevated
			borderColor = t.Secondary
			descFG = t.FgSubtle
		}
	}
	if t.NoColor {
		bg = lipgloss.NoColor{}
	}

	useRev := selected && t.NoColor
	span := func(text string, fg color.Color, bold bool) string {
		st := lipgloss.NewStyle().Background(bg).Foreground(fg)
		if bold {
			st = st.Bold(true)
		}
		if useRev {
			st = st.Reverse(true)
		}
		return st.Render(text)
	}
	fill := func(n int) string {
		if n <= 0 {
			return ""
		}
		st := lipgloss.NewStyle().Background(bg)
		if useRev {
			st = st.Reverse(true)
		}
		return st.Render(strings.Repeat(" ", n))
	}
	wrapRow := func(left, right string, leftW, rightW int) string {
		gap := max(0, contentW-leftW-rightW)
		if rightW > 0 && gap == 0 {
			gap = 1
		}
		return fill(1) + left + fill(gap) + right + fill(1)
	}

	// Row 1: status dot + bold agent name on left, calm status label on right.
	dotChar := t.Glyphs.DotMissing
	dotFG := t.FgMuted
	rightTag := ""
	rightTagFG := t.FgMostSubtle
	if avail {
		dotChar = t.Glyphs.DotReady
		dotFG = t.Success
		if contentW >= 22 {
			rightTag = "ready"
			rightTagFG = t.Success
		}
	} else if selected && contentW >= 24 {
		rightTag = "not installed"
		rightTagFG = t.Warning
	}
	rightW := lipgloss.Width(rightTag)
	prefix := dotChar + " "
	maxNameW := max(4, contentW-lipgloss.Width(prefix)-rightW)
	if rightW > 0 {
		maxNameW = max(4, maxNameW-1)
	}
	nameStr := t.Truncate(a.Name, maxNameW)
	left1 := span(prefix, dotFG, avail || selected) + span(nameStr, nameFG, true)
	right1 := ""
	if rightW > 0 {
		right1 = span(rightTag, rightTagFG, avail)
	}
	rows := []string{wrapRow(left1, right1, lipgloss.Width(left1), lipgloss.Width(right1))}

	// Row 2: calm 1-line description (gives cards real substance and hierarchy).
	if showDesc {
		desc := strings.TrimSpace(a.Description)
		if desc == "" {
			desc = a.Type + " ACP agent"
		}
		descStr := t.Truncate(desc, contentW)
		left2 := span(descStr, descFG, false)
		rows = append(rows, wrapRow(left2, "", lipgloss.Width(left2), 0))
	}

	// Row 3: full command line on left, subtle action hint on the selected card right.
	hint := ""
	if selected && focused && contentW >= 24 {
		if avail {
			hint = "enter ↵"
			if t.ASCII {
				hint = "enter"
			}
		} else if a.InstallHint != "" {
			hint = "enter: run"
		}
	}
	hintW := lipgloss.Width(hint)
	maxCmdW := max(4, contentW-hintW)
	if hintW > 0 {
		maxCmdW = max(4, maxCmdW-1)
	}
	cmdStr := t.Truncate(a.Command, maxCmdW)
	left3 := span(cmdStr, cmdFG, false)
	right3 := ""
	if hintW > 0 {
		right3 = span(hint, t.Primary, true)
	}
	rows = append(rows, wrapRow(left3, right3, lipgloss.Width(left3), lipgloss.Width(right3)))

	// Zero box padding so our tinted rows sit 100% flush inside the rounded border.
	box := lipgloss.NewStyle().
		Border(t.Box).
		BorderForeground(borderColor).
		Width(cardW)
	return box.Render(strings.Join(rows, "\n"))
}

func (m Model) viewLauncherHero(mainW, bodyH, readyCount int) string {
	t := m.theme
	readyText := t.Muted.Render(fmt.Sprintf("%d/%d ready", readyCount, len(m.catalog)))

	if bodyH < 20 || mainW < 72 {
		line := t.RenderLogo(max(12, mainW-18), true) + "  " + readyText
		return " " + line
	}

	logo := t.RenderLogo(max(33, mainW-24), false)
	meta := t.Muted.Render("Universal ACP agent shell") + "  " + readyText
	if m.lastSession != nil {
		meta += "\n" + t.Muted.Render("Last: "+t.Truncate(m.lastSession.Title, max(12, mainW-48)))
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, logo, "    ", meta)
}

func (m Model) viewLauncher() string {
	t := m.theme
	header := t.RenderHeader(m.width, prettyDir(m.cwd))

	dw := m.dirWidth()
	mainW := m.launcherMainWidth()
	bodyH := max(8, m.height-3)

	readyCount := m.readyAgentCount()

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

	// Estimate whether the grid will scroll so tiles leave clean room for the scrollbar.
	topGap := 0
	if bodyH >= 24 {
		topGap = 1
	}
	cardH := 5
	if bodyH < 20 {
		cardH = 4
	}
	rowGap := 0
	detailH := 0
	if bodyH >= 18 && len(visible) > 0 {
		selIdx := clampIndex(m.launcherCursor, len(visible))
		sel := visible[selIdx]
		if !m.agentAvail[sel.Identity] && sel.InstallHint != "" {
			detailH = 1
		} else if cardH < 5 {
			detailH = 1
		} else if lipgloss.Width(sel.Command) > max(12, (mainW-(cols-1)*2)/cols-4) {
			detailH = 1
		}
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
		nRows := (sec.count + cols - 1) / cols
		estH += nRows*cardH + max(0, nRows-1)*rowGap
	}
	gridW := mainW
	hasScroll := estH > availH && mainW > 28
	if hasScroll {
		gridW = mainW - 2
	}

	// Compute per-column tile widths so the grid aligns cleanly inside gridW.
	baseCardW := max(20, (gridW-(cols-1)*2)/cols)
	remCardW := gridW - (cols-1)*2 - cols*baseCardW
	cardWidthAt := func(c int) int {
		if c < remCardW {
			return baseCardW + 1
		}
		return baseCardW
	}

	// Build flat visual rows (spacers + calm section headers + borderless tile rows).
	type gridRow struct {
		content  string
		height   int
		isHeader bool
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
		visualRows = append(visualRows, gridRow{content: head, height: 1, isHeader: true})

		for i := 0; i < sec.count; i += cols {
			if i > 0 && rowGap > 0 {
				visualRows = append(visualRows, gridRow{content: "", height: 1})
			}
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

	// Show bottom bar for install hints on missing agents, or the full command
	// whenever the selected card had to truncate a long command string.
	detailBar := ""
	if detailH > 0 && cursor < len(visible) {
		sel := visible[cursor]
		if !m.agentAvail[sel.Identity] && sel.InstallHint != "" {
			detailBar = " " + t.Key.Render("install:") + " " + t.Muted.Render(t.Truncate(sel.InstallHint, max(12, mainW-12)))
		} else if lipgloss.Width(sel.Command) > max(12, cardWidthAt(cursor%cols)-12) {
			detailBar = " " + t.Key.Render("cmd:") + " " + t.Subtle.Render(t.Truncate(sel.Command, max(12, mainW-8)))
		} else if cardH < 5 {
			detailBar = " " + t.Muted.Render(t.Truncate(sel.Description, max(12, mainW-4)))
		}
	}

	missingLine := ""
	if missingH > 0 {
		toggle := t.Glyphs.Pointer
		if expandMissing && !t.ASCII {
			toggle = "▾"
		} else if expandMissing {
			toggle = "v"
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
		// Never leave an orphan section header or blank spacer at the bottom of the scroll window.
		for endRow > selectedRow+1 && (visualRows[endRow-1].isHeader || visualRows[endRow-1].content == "") {
			endRow--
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
