package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/config"
	"coffin/internal/styles"
)

type onboardingStep int

const (
	stepTheme onboardingStep = iota
	stepAgents
	stepGuide
	stepReady
	stepCount
)

var stepTitles = [stepCount]string{"Theme", "Agents", "How to use", "Ready"}

type onboardingState struct {
	step        onboardingStep
	themeCursor int
	prevTheme   string
}

func newOnboardingState(curTheme string) onboardingState {
	cat := styles.ThemeCatalog()
	idx := 0
	for i, info := range cat {
		if strings.EqualFold(info.Name, curTheme) {
			idx = i
			break
		}
	}
	return onboardingState{step: stepTheme, themeCursor: idx, prevTheme: curTheme}
}

func (m *Model) finishOnboarding(save bool) tea.Cmd {
	m.mode = modeLauncher
	m.dirs.open = false
	m.launcherFilter.Focus()
	if !save {
		return nil
	}
	m.cfg.Onboarded = true
	if err := config.Save("", m.cfg); err != nil {
		return m.setNoticeKind(styles.BadgeKindError, "save config failed: "+err.Error())
	}
	return m.setNoticeKind(styles.BadgeKindSuccess, "ready · /guide to replay")
}

func (m *Model) applyOnboardingTheme() {
	cat := styles.ThemeCatalog()
	if len(cat) == 0 {
		return
	}
	idx := clampIndex(m.onboard.themeCursor, len(cat))
	m.onboard.themeCursor = idx
	m.cfg.Theme = cat[idx].Name
	m.rebuildTheme()
}

func (m Model) handleOnboardingKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	cat := styles.ThemeCatalog()

	switch key {
	case "esc":
		// Skip onboarding immediately and record onboarded so the user isn't ambushed again.
		if m.onboard.step == stepTheme && m.onboard.prevTheme != "" {
			m.cfg.Theme = m.onboard.prevTheme
			m.rebuildTheme()
		}
		return m, m.finishOnboarding(true)
	case "left", "b", "shift+tab":
		if m.onboard.step > stepTheme {
			m.onboard.step--
		}
		return m, nil
	case "enter", "right", "tab":
		if m.onboard.step < stepReady {
			if m.onboard.step == stepTheme {
				m.applyOnboardingTheme()
			}
			m.onboard.step++
			return m, nil
		}
		return m, m.finishOnboarding(true)
	case "up", "k":
		if m.onboard.step == stepTheme && m.onboard.themeCursor > 0 {
			m.onboard.themeCursor--
			m.applyOnboardingTheme()
		}
		return m, nil
	case "down", "j":
		if m.onboard.step == stepTheme && m.onboard.themeCursor < len(cat)-1 {
			m.onboard.themeCursor++
			m.applyOnboardingTheme()
		}
		return m, nil
	case "home", "g":
		if m.onboard.step == stepTheme {
			m.onboard.themeCursor = 0
			m.applyOnboardingTheme()
		}
		return m, nil
	case "end", "G":
		if m.onboard.step == stepTheme && len(cat) > 0 {
			m.onboard.themeCursor = len(cat) - 1
			m.applyOnboardingTheme()
		}
		return m, nil
	}
	return m, nil
}

func themeSwatch(t styles.Theme) string {
	if t.NoColor {
		return "[mono]"
	}
	blk := t.Glyphs.BarFull + t.Glyphs.BarFull
	if t.ASCII {
		blk = "##"
	}
	return lipgloss.NewStyle().Foreground(t.Primary).Render(blk) +
		lipgloss.NewStyle().Foreground(t.Success).Render(blk) +
		lipgloss.NewStyle().Foreground(t.Warning).Render(blk) +
		lipgloss.NewStyle().Foreground(t.Error).Render(blk)
}

func (m Model) viewOnboarding() string {
	t := m.theme
	stepLabel := fmt.Sprintf("%d/%d %s", int(m.onboard.step)+1, int(stepCount), stepTitles[m.onboard.step])
	header := t.RenderHeader(m.width, stepLabel)

	contentW := max(42, min(74, m.width-4))
	bodyH := max(8, m.height-3)

	// Step progress bar (calm text pills, no boxes).
	var stepParts []string
	for i := stepTheme; i < stepCount; i++ {
		lbl := fmt.Sprintf("%d %s", int(i)+1, stepTitles[i])
		if m.width < 66 {
			lbl = fmt.Sprintf("%d", int(i)+1)
		}
		if i == m.onboard.step {
			stepParts = append(stepParts, lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(t.Glyphs.Pointer+" "+lbl))
		} else if i < m.onboard.step {
			stepParts = append(stepParts, t.IconSuccess.Render(t.Glyphs.ToolSuccess+" "+lbl))
		} else {
			stepParts = append(stepParts, t.Muted.Render(lbl))
		}
	}
	stepRow := strings.Join(stepParts, t.Muted.Render("  "+t.Glyphs.Sep+"  "))

	var body []string
	body = append(body, stepRow, t.SectionLine.Render(strings.Repeat(t.Glyphs.SectionRule, contentW)), "")

	switch m.onboard.step {
	case stepTheme:
		body = append(body, lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render("Welcome to Coffin — pick your theme"))
		body = append(body, t.Muted.Render("Move up/down to preview live. You can change this anytime with /theme."))
		body = append(body, "")

		cat := styles.ThemeCatalog()
		for i, info := range cat {
			pt := styles.ResolveWithOptions(info.Name, styles.ThemeOptions{IsDark: m.termIsDark, ASCII: m.ascii, Icons: m.cfg.Icons})
			selected := i == m.onboard.themeCursor
			ptr := "  "
			if selected {
				ptr = pt.Key.Render(t.Glyphs.Pointer) + " "
			}
			label := fmt.Sprintf("%-14s", info.Name)
			swatch := themeSwatch(pt)
			used := 2 + 14 + 1 + lipgloss.Width(swatch) + 2
			desc := ""
			if contentW > used+8 {
				desc = t.Truncate(info.Description, contentW-used)
			}
			if selected && t.NoColor {
				row := t.Truncate(t.Glyphs.Pointer+" "+label+" "+swatch+"  "+desc, contentW)
				body = append(body, lipgloss.NewStyle().Reverse(true).Bold(true).Render(row))
			} else if selected {
				nameSt := lipgloss.NewStyle().Foreground(pt.Primary).Bold(true)
				body = append(body, ptr+nameSt.Render(label)+" "+swatch+"  "+t.Subtle.Render(desc))
			} else {
				body = append(body, ptr+t.Subtle.Render(label)+" "+swatch+"  "+t.Muted.Render(desc))
			}
		}

		if bodyH >= 20 {
			prompt := t.KeyHint(">", "Ask anything")
			if contentW >= 62 {
				prompt = t.KeyHint(">", "Ask anything (@file, /cmd, !shell)")
			}
			preview := prompt + "   " +
				t.IconSuccess.Render(t.Glyphs.ToolSuccess+" ok") + "   " +
				t.IconError.Render(t.Glyphs.ToolError+" fail")
			body = append(body, "", t.Card("", "", preview, contentW, true))
		}

	case stepAgents:
		ready := 0
		var readyList []string
		for _, a := range m.catalog {
			if m.agentAvail[a.Identity] {
				ready++
				readyList = append(readyList, fmt.Sprintf("  %s %-14s %s", t.IconSuccess.Render(t.Glyphs.DotReady), a.Name, t.Muted.Render(t.Truncate(a.Command, max(12, contentW-22)))))
			}
		}
		body = append(body, lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(fmt.Sprintf("Your ACP agents (%d/%d ready on PATH)", ready, len(m.catalog))))
		body = append(body, t.Muted.Render("Coffin launches any Agent Client Protocol CLI in your project folder."))
		body = append(body, "")
		if len(readyList) > 0 {
			maxShow := max(2, bodyH-10)
			if len(readyList) > maxShow {
				readyList = append(readyList[:maxShow], t.Muted.Render(fmt.Sprintf("  … and %d more in Agent Store", len(readyList)-maxShow)))
			}
			body = append(body, readyList...)
		} else {
			body = append(body, t.Subtle.Render("No bundled agents were found on PATH yet."))
			body = append(body, t.Muted.Render("Install one anytime (for example):"))
			body = append(body, "  "+t.Key.Render("npm i -g opencode-ai"))
			body = append(body, "  "+t.Key.Render("npm i -g @google/gemini-cli"))
			body = append(body, "  "+t.Key.Render("npm i -g @agentclientprotocol/claude-agent-acp"))
		}
		body = append(body, "")
		body = append(body, t.Muted.Render(t.Truncate("Custom agent: run 'coffin acp <command>' or type :command in the launcher.", contentW)))

	case stepGuide:
		newlineKey := "alt+enter / ctrl+j"
		if m.keyDisambig {
			newlineKey = "shift+enter / alt+enter"
		}
		body = append(body, lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render("How to use Coffin"))
		body = append(body, t.Muted.Render("Everything works from the keyboard. Here are the six essentials:"))
		body = append(body, "")
		row := func(k, desc string) string {
			kw := 18
			if contentW < 52 {
				kw = 13
			}
			return "  " + t.Key.Render(fmt.Sprintf("%-*s", kw, t.Truncate(k, kw))) + " " + t.Subtle.Render(t.Truncate(desc, max(12, contentW-kw-4)))
		}
		body = append(body,
			row("@file", "Attach project files right inside your prompt"),
			row("/cmd", "Run built-in or agent slash commands (/theme, /model, /changes)"),
			row("!cmd", "Run a local shell command in the project root"),
			row("tab / ^b", "Open and focus the FILES browser"),
			row("^k / ^r", "Command Palette and saved Session Browser"),
			row("^g / f1", "Open full Help guide anytime (esc cancels active work)"),
		)
		body = append(body, "")
		body = append(body, t.Muted.Render(t.Truncate("Composer: enter sends, "+newlineKey+" adds a newline.", contentW)))

	case stepReady:
		ready := m.readyAgentCount()
		body = append(body, lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render("You're all set"))
		body = append(body, "")
		body = append(body, "  "+t.Muted.Render("Theme:   ")+lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(m.cfg.Theme))
		body = append(body, "  "+t.Muted.Render("Agents:  ")+t.Subtle.Render(fmt.Sprintf("%d/%d ready on PATH", ready, len(m.catalog))))
		body = append(body, "  "+t.Muted.Render("Config:  ")+t.Subtle.Render(t.Truncate(config.Path(), max(16, contentW-12))))
		body = append(body, "")
		body = append(body, t.Subtle.Render(t.Truncate("Press enter to open the Agent Store and start your first session.", contentW)))
		body = append(body, t.Muted.Render(t.Truncate("Replay anytime with /guide, 'coffin --setup', or 'coffin theme'.", contentW)))
	}

	panel := lipgloss.NewStyle().Width(contentW).Render(strings.Join(body, "\n"))
	mainPane := lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, panel)

	sep := t.Muted.Render(" " + t.Glyphs.Sep + " ")
	var hints []string
	if m.onboard.step == stepTheme {
		hints = append(hints, t.KeyHint("↑/↓", "preview"))
	}
	if m.onboard.step > stepTheme {
		hints = append(hints, t.KeyHint("b", "back"))
	}
	if m.onboard.step < stepReady {
		hints = append(hints, t.KeyHint("enter", "next"))
	} else {
		hints = append(hints, t.KeyHint("enter", "start"))
	}
	footer := " " + fitHintsWithAnchor(hints, t.KeyHint("esc", "skip"), sep, max(8, m.width-2))

	return strings.Join([]string{header, mainPane, footer}, "\n")
}
