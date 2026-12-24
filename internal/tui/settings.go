package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/config"
	"coffin/internal/styles"
)

type settingItem struct {
	id    string
	label string
	desc  string
	value func(c config.Config) string
	cycle func(c *config.Config, dir int)
}

var themeChoices = []string{"auto", "dark", "light", "high-contrast"}
var termPolicyChoices = []string{"ask", "session", "always"}

func cycleString(cur string, choices []string, dir int) string {
	idx := 0
	for i, ch := range choices {
		if strings.EqualFold(cur, ch) {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(choices)) % len(choices)
	return choices[idx]
}

func settingsItems() []settingItem {
	return []settingItem{
		{
			id:    "theme",
			label: "Theme",
			desc:  "Color polarity (auto, dark, light, high-contrast)",
			value: func(c config.Config) string { return c.Theme },
			cycle: func(c *config.Config, dir int) { c.Theme = cycleString(c.Theme, themeChoices, dir) },
		},
		{
			id:    "terminal_policy",
			label: "Terminal Policy",
			desc:  "Confirmation rule for agent terminal/create (ask, session, always)",
			value: func(c config.Config) string { return c.TerminalPolicy },
			cycle: func(c *config.Config, dir int) {
				c.TerminalPolicy = cycleString(c.TerminalPolicy, termPolicyChoices, dir)
			},
		},
		{
			id:    "save_transcripts",
			label: "Save Transcripts",
			desc:  "Persist conversation messages locally in SQLite (0600)",
			value: func(c config.Config) string {
				if c.TranscriptsEnabled() {
					return "on"
				}
				return "off"
			},
			cycle: func(c *config.Config, _ int) {
				next := !c.TranscriptsEnabled()
				c.SaveTranscripts = &next
			},
		},
		{
			id:    "sidebar_open",
			label: "Sidebar Open by Default",
			desc:  "Show right session info sidebar automatically",
			value: func(c config.Config) string {
				if c.SidebarOpen {
					return "on"
				}
				return "off"
			},
			cycle: func(c *config.Config, _ int) { c.SidebarOpen = !c.SidebarOpen },
		},
		{
			id:    "bell",
			label: "Bell Notification",
			desc:  "Ring terminal bell for permissions or finished background turns",
			value: func(c config.Config) string {
				if c.Notifications.Bell {
					return "on"
				}
				return "off"
			},
			cycle: func(c *config.Config, _ int) { c.Notifications.Bell = !c.Notifications.Bell },
		},
		{
			id:    "desktop",
			label: "Desktop Notification",
			desc:  "Send desktop notification for permissions or finished background turns",
			value: func(c config.Config) string {
				if c.Notifications.Desktop {
					return "on"
				}
				return "off"
			},
			cycle: func(c *config.Config, _ int) { c.Notifications.Desktop = !c.Notifications.Desktop },
		},
	}
}

func (m *Model) openSettingsModal() {
	m.settingsCursor = 0
	m.overlay = overlaySettings
}

func (m Model) handleSettingsKey(key string) (tea.Model, tea.Cmd) {
	items := settingsItems()
	switch key {
	case "esc", "q":
		m.overlay = overlayNone
		return m, nil
	case "up", "k", "ctrl+p":
		if m.settingsCursor > 0 {
			m.settingsCursor--
		}
		return m, nil
	case "down", "j", "ctrl+n":
		if m.settingsCursor < len(items)-1 {
			m.settingsCursor++
		}
		return m, nil
	case "enter", " ", "right", "l", "left", "h":
		dir := 1
		if key == "left" || key == "h" {
			dir = -1
		}
		it := items[clampIndex(m.settingsCursor, len(items))]
		it.cycle(&m.cfg, dir)
		// Apply theme live.
		if it.id == "theme" {
			m.theme = styles.Resolve(m.cfg.Theme)
			m.input.SetStyles(m.theme.TextareaStyles())
			m.launcherFilter.SetStyles(m.theme.TextInputStyles())
			m.dirs.filter.SetStyles(m.theme.TextInputStyles())
			m.md = nil
			m.ensureMarkdownRenderer()
			if s := m.activeSession(); s != nil {
				m.refreshViewport(s)
			}
		}
		if it.id == "terminal_policy" {
			for _, s := range m.sessions {
				if s.client != nil {
					s.client.SetTerminalPolicy(m.cfg.TerminalPolicy)
				}
			}
		}
		if err := config.Save("", m.cfg); err != nil {
			return m, m.setNoticeKind(styles.BadgeKindError, fmt.Sprintf("save config failed: %v", err))
		}
		return m, m.setNoticeKind(styles.BadgeKindSuccess, fmt.Sprintf("%s: %s", it.label, it.value(m.cfg)))
	}
	return m, nil
}

func renderSettingsModal(t styles.Theme, cfg config.Config, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 84)
	innerW := max(12, boxW-6)
	items := settingsItems()
	spec := listModalSpec{
		badge:      "SETTINGS",
		subtitle:   config.Path(),
		hideFilter: true,
		total:      len(items),
		cursor:     cursor,
		maxRows:    len(items),
		footer:     "↑/↓ move • ←/→ or enter toggle • esc close",
		desiredW:   84,
	}
	for i, it := range items {
		val := it.value(cfg)
		valW := lipgloss.Width(val) + 2
		labelW := max(12, min(26, innerW/3))
		descW := max(4, innerW-labelW-valW-4)
		lbl := styles.Truncate(it.label, labelW)
		lPad := strings.Repeat(" ", max(0, labelW-lipgloss.Width(lbl)))
		desc := styles.Truncate(it.desc, descW)
		dPad := strings.Repeat(" ", max(0, descW-lipgloss.Width(desc)))
		if i == cursor {
			spec.rows = append(spec.rows, t.SelectedRow(innerW,
				styles.RowSeg{Text: lbl + lPad + " ", FG: t.FgBase, Bold: true},
				styles.RowSeg{Text: desc + dPad + " ", FG: t.FgMuted},
				styles.RowSeg{Text: val, FG: t.Primary, Bold: true},
			))
		} else {
			spec.rows = append(spec.rows, "  "+lipgloss.NewStyle().Foreground(t.FgBase).Render(lbl)+lPad+" "+t.Muted.Render(desc+dPad)+" "+t.Key.Render(val))
		}
	}
	return renderListModal(t, spec, width, height)
}
