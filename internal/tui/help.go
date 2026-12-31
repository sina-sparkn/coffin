package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

type helpTab int

const (
	helpTabOverview helpTab = iota
	helpTabKeys
	helpTabCommands
	helpTabAgent
)

var helpTabLabels = []struct {
	tab   helpTab
	key   string
	label string
}{
	{helpTabOverview, "1", "Overview"},
	{helpTabKeys, "2", "Keys"},
	{helpTabCommands, "3", "Commands"},
	{helpTabAgent, "4", "Agent"},
}

func (m *Model) openHelpModal() {
	m.helpScroll = 0
	m.overlay = overlayHelp
}

func (m Model) handleHelpKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "f1", "q", m.cfg.Keybindings.Help:
		m.overlay = overlayNone
		return m, nil
	case "1":
		m.helpTab = helpTabOverview
		m.helpScroll = 0
		return m, nil
	case "2":
		m.helpTab = helpTabKeys
		m.helpScroll = 0
		return m, nil
	case "3":
		m.helpTab = helpTabCommands
		m.helpScroll = 0
		return m, nil
	case "4":
		m.helpTab = helpTabAgent
		m.helpScroll = 0
		return m, nil
	case "tab", "right", "l":
		m.helpTab = (m.helpTab + 1) % helpTab(len(helpTabLabels))
		m.helpScroll = 0
		return m, nil
	case "shift+tab", "left", "h":
		m.helpTab = (m.helpTab - 1 + helpTab(len(helpTabLabels))) % helpTab(len(helpTabLabels))
		m.helpScroll = 0
		return m, nil
	case "up", "k", "ctrl+p":
		m.helpScroll = max(0, m.helpScroll-1)
		return m, nil
	case "down", "j", "ctrl+n":
		m.helpScroll++
		return m, nil
	case "pgup", "ctrl+u":
		m.helpScroll = max(0, m.helpScroll-max(4, m.height/3))
		return m, nil
	case "pgdown", "ctrl+d":
		m.helpScroll += max(4, m.height/3)
		return m, nil
	case "home":
		m.helpScroll = 0
		return m, nil
	case "end":
		m.helpScroll = 1 << 20 // clamped during render
		return m, nil
	}
	return m, nil
}

func (m Model) helpContentLines(tab helpTab, innerW int) []string {
	t := m.theme
	kb := m.cfg.Keybindings
	kv := func(k, desc string, keyW int) string {
		padded := fmt.Sprintf("%-*s", keyW, styles.Truncate(k, keyW))
		rem := max(8, innerW-keyW-2)
		return "  " + t.Key.Render(padded) + " " + t.Subtle.Render(styles.Truncate(desc, rem))
	}

	var lines []string
	switch tab {
	case helpTabOverview:
		lines = append(lines, t.SectionHeader("COMPOSER PREFIXES", innerW))
		lines = append(lines,
			kv("@file", "Fuzzy-pick and embed a project file in your prompt", 16),
			kv("/cmd", "Run a built-in Coffin or agent slash command", 16),
			kv("/agent:cmd", "Bypass Coffin built-in and run the agent's /cmd", 16),
			kv("!cmd / $cmd", "Run a local shell command in the project root", 16),
		)
		lines = append(lines, "")
		lines = append(lines, t.SectionHeader("ESSENTIALS", innerW))
		lines = append(lines,
			kv(kb.Palette, "Open fuzzy Command Palette", 16),
			kv("tab / shift+tab", "Switch focus to FILES (toggle with "+kb.Files+")", 16),
			kv("esc", "Cancel active turn / shell command / close overlay", 16),
			kv(kb.Sessions, "Browse, search, rename, delete, or resume sessions", 16),
			kv("/resume", "Resume via ACP session/list or local fallback", 16),
			kv("/settings", "Edit theme, terminal policy, transcripts, alerts", 16),
		)
		if s := m.activeSession(); s != nil && s.client != nil {
			lines = append(lines, "")
			lines = append(lines, t.SectionHeader("ACTIVE SESSION", innerW))
			agentLine := s.agent.Name
			if s.client.AgentInfo != nil && s.client.AgentInfo.Version != "" {
				agentLine += " (" + s.client.AgentInfo.Version + ")"
			}
			lines = append(lines, "  "+t.Muted.Render("Agent:   ")+t.Subtle.Render(styles.Truncate(agentLine, max(8, innerW-12))))
			if s.client.TierName != "" {
				lines = append(lines, "  "+t.Muted.Render("Tier:    ")+t.Subtle.Render(styles.Truncate(s.client.TierName, max(8, innerW-12))))
			}
			if len(s.commands) > 0 {
				lines = append(lines, "  "+t.Muted.Render("Slash:   ")+t.Subtle.Render(fmt.Sprintf("%d agent commands advertised (see tab 4: Agent)", len(s.commands))))
			}
		}

	case helpTabKeys:
		keyW := 16
		addGroup := func(title string, items [][2]string) {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, t.SectionHeader(title, innerW))
			for _, it := range items {
				lines = append(lines, kv(it[0], it[1], keyW))
			}
		}
		addGroup("GLOBAL", [][2]string{
			{kb.Palette, "Open Command Palette"},
			{"f1 / " + kb.Help, "Open this Help modal"},
			{"ctrl+n", "Open Agent Store to start a new session"},
			{kb.Sessions, "Open Session Browser (search, rename, delete)"},
			{"ctrl+z", "Suspend to shell (fg resumes and refreshes)"},
			{"ctrl+c", "Quit immediately when idle; confirm if active"},
		})
		newlineHint := "alt+enter / ctrl+j"
		if m.keyDisambig {
			newlineHint = "shift+enter / alt+enter"
		}
		addGroup("CHAT & COMPOSER", [][2]string{
			{"enter", "Send prompt (queues if busy/connecting)"},
			{newlineHint, "Insert newline in prompt"},
			{"↑ / ↓", "Navigate popup or recall prompt history"},
			{"tab", "Accept completion or switch focus to FILES"},
			{"esc", "Cancel shell / connecting / active turn"},
			{"alt+e / alt+d", "Edit or drop last queued prompt"},
			{kb.Tools, "Expand or fold agent thoughts & tool activity"},
			{kb.Search, "Find inside active conversation"},
			{kb.Changes, "Open Changes panel (d side-by-side, r revert)"},
			{"/notices", "Open session message/error log"},
			{"pgup / pgdn", "Scroll conversation (also mouse wheel)"},
		})
		addGroup("PANELS & TABS", [][2]string{
			{kb.Files, "Toggle left FILES panel"},
			{kb.Sidebar, "Toggle right session info sidebar"},
			{"ctrl+[/] · alt+←/→", "Previous / next session tab"},
			{"alt+1..9 / click", "Jump directly to session tab 1..9"},
			{"ctrl+w", "Close tab (when composer is empty)"},
		})
		addGroup("FILES PANEL", [][2]string{
			{"type", "Filter files & directories"},
			{"enter", "Open folder or @-attach file in chat"},
			{"backspace / ←", "Go to parent directory (when filter empty)"},
			{"esc / tab", "Return focus to prompt"},
		})
		addGroup("PERMISSIONS", [][2]string{
			{"a / s / A", "Allow once / allow session / allow always"},
			{"r / R", "Reject once / reject always"},
			{"f", "Toggle fullscreen diff view"},
			{"pgup / pgdn", "Scroll diff or command details"},
			{"esc", "Cancel permission request"},
		})

	case helpTabCommands:
		lines = append(lines, t.SectionHeader(fmt.Sprintf("BUILT-IN COMMANDS (%d)", len(builtinRegistry)), innerW))
		nameCol := 12
		hintCol := 0
		for _, spec := range builtinRegistry {
			if l := lipgloss.Width("/" + spec.name); l > nameCol {
				nameCol = l
			}
			if l := lipgloss.Width(spec.hint); l > hintCol {
				hintCol = l
			}
		}
		showHint := innerW >= 58 && hintCol > 0
		nameCol = min(nameCol, max(10, innerW/3))
		hintCol = min(hintCol, max(6, innerW/4))
		for _, spec := range builtinRegistry {
			name := styles.Truncate("/"+spec.name, nameCol)
			nPad := strings.Repeat(" ", max(0, nameCol-lipgloss.Width(name)))
			hint := ""
			if showHint {
				h := styles.Truncate(spec.hint, hintCol)
				hint = t.Muted.Render(h+strings.Repeat(" ", max(0, hintCol-lipgloss.Width(h)))) + " "
			}
			used := 2 + nameCol + 1
			if showHint {
				used += hintCol + 1
			}
			desc := styles.Truncate(spec.desc, max(8, innerW-used))
			lines = append(lines, "  "+t.Key.Render(name)+nPad+" "+hint+t.Subtle.Render(desc))
		}

	case helpTabAgent:
		s := m.activeSession()
		if s == nil {
			lines = append(lines, t.Muted.Render("No active session. Launch an agent to inspect its advertised commands."))
			break
		}
		title := fmt.Sprintf("%s COMMANDS (%d)", strings.ToUpper(s.agent.ShortName), len(s.commands))
		lines = append(lines, t.SectionHeader(title, innerW))
		if len(s.commands) == 0 {
			lines = append(lines, t.Muted.Render("This agent has not advertised any slash commands via ACP."))
			break
		}
		hasCollision := false
		nameCol := 10
		for _, ac := range s.commands {
			if l := lipgloss.Width("/" + ac.Name); l > nameCol {
				nameCol = l
			}
			if isBuiltinName(ac.Name) {
				hasCollision = true
			}
		}
		if hasCollision {
			lines = append(lines, t.Muted.Render(styles.Truncate("Tip: commands marked [builtin name] run via /agent:<name>", innerW)))
		}
		nameCol = min(nameCol, max(10, innerW/3))
		for _, ac := range s.commands {
			name := styles.Truncate("/"+ac.Name, nameCol)
			nPad := strings.Repeat(" ", max(0, nameCol-lipgloss.Width(name)))
			tag := ""
			if isBuiltinName(ac.Name) {
				tag = " [builtin name]"
			}
			desc := strings.TrimSpace(ac.Description)
			if ac.Input != nil && ac.Input.Hint != "" {
				desc = "[" + ac.Input.Hint + "] " + desc
			}
			avail := max(8, innerW-nameCol-lipgloss.Width(tag)-4)
			line := "  " + lipgloss.NewStyle().Foreground(t.Info).Bold(true).Render(name) + nPad + " " + t.Subtle.Render(styles.Truncate(desc, avail))
			if tag != "" {
				line += t.Muted.Render(tag)
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func (m Model) viewHelpModal() string {
	t := m.theme
	width, height := m.width, m.height
	boxW := modalBoxWidth(width, 96)
	innerW := max(16, boxW-6)

	var tabs []string
	for _, ht := range helpTabLabels {
		label := fmt.Sprintf("%s %s", ht.key, ht.label)
		if ht.tab == m.helpTab {
			tabs = append(tabs, t.TabActive.Render(label))
		} else {
			tabs = append(tabs, t.TabInactive.Render(label))
		}
	}
	tabRow := strings.Join(tabs, " ")

	bodyLines := m.helpContentLines(m.helpTab, innerW)
	// DialogBox border(2) + padding(2) + header(1) + gap(1) + tabRow(1) + gap(1) + blank(1) + footer(1) = 10
	viewH := max(4, height-10)
	maxScroll := max(0, len(bodyLines)-viewH)
	scroll := m.helpScroll
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	end := min(len(bodyLines), scroll+viewH)
	visible := bodyLines[scroll:end]
	if bar := t.RenderScrollbar(len(bodyLines), viewH, scroll, len(visible)); bar != nil && innerW > 12 {
		visible = styles.AttachScrollbar(visible, bar, innerW-1)
	}

	countInfo := ""
	if len(bodyLines) > viewH {
		countInfo = fmt.Sprintf("%d–%d/%d", scroll+1, end, len(bodyLines))
	}
	// Compact vertical spacing on short terminals so more rows fit at 80x24.
	var lines []string
	if height <= 26 {
		viewH = max(4, height-9)
		maxScroll = max(0, len(bodyLines)-viewH)
		if scroll > maxScroll {
			scroll = maxScroll
		}
		end = min(len(bodyLines), scroll+viewH)
		visible = bodyLines[scroll:end]
		if bar := t.RenderScrollbar(len(bodyLines), viewH, scroll, len(visible)); bar != nil && innerW > 12 {
			visible = styles.AttachScrollbar(visible, bar, innerW-1)
		}
		countInfo = ""
		if len(bodyLines) > viewH {
			countInfo = fmt.Sprintf("%d–%d/%d", scroll+1, end, len(bodyLines))
		}
		lines = []string{
			t.DialogTitleBar("HELP · Coffin Guide", innerW, countInfo),
			tabRow,
			"",
		}
	} else {
		lines = []string{
			t.DialogTitleBar("HELP · Coffin Guide", innerW, countInfo),
			"",
			tabRow,
			"",
		}
	}
	lines = append(lines, visible...)
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("1–4 / tab switch · ↑/↓ scroll · esc exit", innerW)))

	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
}
