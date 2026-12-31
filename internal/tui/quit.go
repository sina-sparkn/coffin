package tui

import (
	"fmt"
	"math/rand/v2"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/styles"
)

var farewellMessages = []string{
	"May your diffs stay tiny and your tests stay green.",
	"Clean exit, zero orphaned processes.",
	"See you in the next context window.",
	"Your sessions are safely tucked away.",
	"Go build something sharp.",
	"Zero segfaults today. Nice work.",
	"Remember to commit before you forget why it worked.",
	"Rest easy — Coffin closed the lid gently.",
	"May your builds be cached and your merges conflict-free.",
	"Stay curious, ship clean.",
	"Everything's saved. Go grab a coffee.",
	"Another session in the vault.",
}

// PickFarewell returns a random farewell line for Coffin's exit banner.
func PickFarewell() string {
	return farewellMessages[rand.IntN(len(farewellMessages))]
}

// RenderExitBanner renders a Crush-inspired Coffin banner with diagonal slash
// rules (ASCII '-' fallback), the half-block wordmark, version, and a random farewell message.
func RenderExitBanner(t styles.Theme, version, message string) string {
	const barW = 33
	slashSt := lipgloss.NewStyle().Foreground(t.Primary)
	ruleChar := styles.HeaderDiag
	if t.ASCII {
		ruleChar = "-"
	}
	if t.NoColor {
		slashSt = lipgloss.NewStyle()
	}
	bar := slashSt.Render(strings.Repeat(ruleChar, barW))

	brand := t.HeaderCharm.Render(t.Glyphs.Brand + " Coffin")
	ver := t.Muted.Render("v" + version)
	gap := max(1, barW-lipgloss.Width(brand)-lipgloss.Width(ver))
	metaRow := brand + strings.Repeat(" ", gap) + ver

	logo := t.RenderLogo(barW, false)
	farewell := t.Subtle.Render("Thanks for using Coffin! " + message)

	lines := []string{
		bar,
		metaRow,
		logo,
		bar,
		"",
		farewell,
	}
	return strings.Join(lines, "\n")
}

// Farewell returns the rendered exit banner when the user quit cleanly.
func (m Model) Farewell() string {
	if !m.quitting {
		return ""
	}
	msg := m.farewellMsg
	if msg == "" {
		msg = PickFarewell()
	}
	return RenderExitBanner(m.theme, acp.Version, msg)
}

func (m Model) confirmQuit() (tea.Model, tea.Cmd) {
	m.stopAll()
	m.quitting = true
	m.farewellMsg = PickFarewell()
	return m, tea.Quit
}

func (m Model) handleQuitKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "y", "Y":
		return m.confirmQuit()
	case "esc", "n", "N", "q":
		m.overlay = overlayNone
		return m, nil
	case "left", "right", "h", "l", "tab", "shift+tab", "up", "down", "k", "j":
		m.quitCursor = 1 - m.quitCursor
		return m, nil
	case "enter":
		if m.quitCursor == 0 {
			return m.confirmQuit()
		}
		m.overlay = overlayNone
		return m, nil
	}
	return m, nil
}

func renderQuitModal(t styles.Theme, activeSessions, cursor, width, height int) string {
	boxW := modalBoxWidth(width, 54)
	innerW := max(16, boxW-6)

	lines := []string{
		t.DialogTitleBar("Quit Coffin", innerW),
		"",
		lipgloss.NewStyle().Foreground(t.FgBase).Render("Are you sure you want to exit?"),
	}
	if activeSessions > 0 {
		noun := "session"
		if activeSessions != 1 {
			noun = "sessions"
		}
		lines = append(lines, t.Muted.Render(fmt.Sprintf("%d active %s will be stopped.", activeSessions, noun)))
	}
	lines = append(lines, "")

	yes := t.Badge(styles.BadgeKindSubtle, "Yes, exit")
	no := t.Badge(styles.BadgeKindSubtle, "Cancel")
	if cursor == 0 {
		yes = t.BtnReject.Render(styles.Pointer + " Yes, exit")
	} else {
		no = t.BadgePrimary.Render(styles.Pointer + " Cancel")
	}
	lines = append(lines, yes+"   "+no)
	lines = append(lines, "")
	lines = append(lines, t.Muted.Render("enter / y / ^c exit · esc / n cancel"))

	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
}
