// Package styles reproduces Crush's Charmtone Pantera visual identity using
// charm.land/tone and Lipgloss v2.
package styles

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
	"github.com/aymanbagabas/go-udiff"
)

const (
	ToolPending  = "●"
	ToolSuccess  = "✓"
	ToolError    = "×"
	HeaderDiag   = "╱"
	BorderThick  = "▌"
	BorderThin   = "│"
	SectionRule  = "─"
	TodoDone     = "✓"
	TodoPending  = "•"
	TodoProgress = "→"
)

// Theme holds Crush's Charmtone Pantera styles.
type Theme struct {
	Primary   color.Color
	Secondary color.Color
	BgBase    color.Color
	BgSurface color.Color
	FgBase    color.Color
	FgSubtle  color.Color
	FgMuted   color.Color
	Success   color.Color
	Error     color.Color
	Warning   color.Color
	Info      color.Color

	HeaderCharm lipgloss.Style
	HeaderDiag  lipgloss.Style
	HeaderMeta  lipgloss.Style
	HeaderDir   lipgloss.Style
	HeaderSep   lipgloss.Style

	TabActive   lipgloss.Style
	TabInactive lipgloss.Style

	UserBlock    lipgloss.Style
	AgentLabel   lipgloss.Style
	ThoughtText  lipgloss.Style
	ShellBlock   lipgloss.Style
	ToolTitle    lipgloss.Style
	ToolParam    lipgloss.Style
	ToolBody     lipgloss.Style
	IconPending  lipgloss.Style
	IconSuccess  lipgloss.Style
	IconError    lipgloss.Style
	PlanDone     lipgloss.Style
	PlanActive   lipgloss.Style
	PlanPending  lipgloss.Style

	PromptNormalIcon lipgloss.Style
	PromptNormalDots lipgloss.Style
	PromptShellIcon  lipgloss.Style
	PromptShellDots  lipgloss.Style

	SidebarBox   lipgloss.Style
	SectionTitle lipgloss.Style
	SectionLine  lipgloss.Style
	DialogBox    lipgloss.Style
	DialogTitle  lipgloss.Style
	BadgePrimary lipgloss.Style
	BadgeSuccess lipgloss.Style
	BadgeError   lipgloss.Style
	BadgeWarn    lipgloss.Style
	Subtle       lipgloss.Style
	Muted        lipgloss.Style
	Key          lipgloss.Style

	DiffAddFg color.Color
	DiffAddBg color.Color
	DiffDelFg color.Color
	DiffDelBg color.Color
	DiffHunk  lipgloss.Style
}

// Default builds Crush's Charmtone Pantera theme.
func Default() Theme {
	primary := tone.Charple
	secondary := tone.Dolly
	bgBase := tone.Pepper
	bgSurface := tone.BBQ
	fgBase := tone.Sash
	fgSubtle := tone.Smoke
	fgMuted := tone.Squid
	fgMostSubtle := tone.Oyster
	onPrimary := tone.Butter
	success := tone.Julep
	successSubtle := tone.Bok
	errColor := tone.Sriracha
	destructive := tone.Coral
	warning := tone.Mustard
	info := tone.Malibu

	diffAddFg := lipgloss.Color("#629657")
	diffDelFg := lipgloss.Color("#a45c59")

	return Theme{
		Primary:   primary,
		Secondary: secondary,
		BgBase:    bgBase,
		BgSurface: bgSurface,
		FgBase:    fgBase,
		FgSubtle:  fgSubtle,
		FgMuted:   fgMuted,
		Success:   success,
		Error:     errColor,
		Warning:   warning,
		Info:      info,

		HeaderCharm: lipgloss.NewStyle().Foreground(secondary),
		HeaderDiag:  lipgloss.NewStyle().Foreground(primary),
		HeaderMeta:  lipgloss.NewStyle().Foreground(fgMuted),
		HeaderDir:   lipgloss.NewStyle().Foreground(fgSubtle),
		HeaderSep:   lipgloss.NewStyle().Foreground(fgMostSubtle),

		TabActive: lipgloss.NewStyle().
			Foreground(onPrimary).
			Background(primary).
			Bold(true).
			Padding(0, 1),
		TabInactive: lipgloss.NewStyle().
			Foreground(fgMuted).
			Background(tone.Char).
			Padding(0, 1),

		UserBlock: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: BorderThick}, false, false, false, true).
			BorderForeground(primary).
			PaddingLeft(1).
			Foreground(fgBase),
		AgentLabel: lipgloss.NewStyle().
			Foreground(secondary).
			Bold(true),
		ThoughtText: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: BorderThin}, false, false, false, true).
			BorderForeground(tone.Iron).
			PaddingLeft(1).
			Foreground(fgMuted).
			Italic(true),
		ShellBlock: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: BorderThick}, false, false, false, true).
			BorderForeground(tone.Hazy).
			PaddingLeft(1).
			Foreground(fgBase),

		ToolTitle:   lipgloss.NewStyle().Foreground(info).Bold(true),
		ToolParam:   lipgloss.NewStyle().Foreground(fgMuted),
		ToolBody:    lipgloss.NewStyle().PaddingLeft(2).Foreground(fgSubtle),
		IconPending: lipgloss.NewStyle().Foreground(tone.Guac),
		IconSuccess: lipgloss.NewStyle().Foreground(success),
		IconError:   lipgloss.NewStyle().Foreground(errColor),
		PlanDone:    lipgloss.NewStyle().Foreground(success),
		PlanActive:  lipgloss.NewStyle().Foreground(tone.Guac).Bold(true),
		PlanPending: lipgloss.NewStyle().Foreground(fgMuted),

		PromptNormalIcon: lipgloss.NewStyle().Foreground(success).Bold(true).SetString("  > "),
		PromptNormalDots: lipgloss.NewStyle().Foreground(tone.Guac).SetString("::: "),
		PromptShellIcon:  lipgloss.NewStyle().Foreground(tone.Salt).Background(tone.Hazy).Bold(true).MarginRight(1).SetString(" ! "),
		PromptShellDots:  lipgloss.NewStyle().Foreground(tone.Hazy).MarginRight(1).SetString(":::"),

		SidebarBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Padding(0, 1),
		SectionTitle: lipgloss.NewStyle().Foreground(fgSubtle).Bold(true),
		SectionLine:  lipgloss.NewStyle().Foreground(tone.Char),

		DialogBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Padding(1, 2),
		DialogTitle:  lipgloss.NewStyle().Foreground(secondary).Bold(true),
		BadgePrimary: lipgloss.NewStyle().Background(primary).Foreground(onPrimary).Bold(true).Padding(0, 1),
		BadgeSuccess: lipgloss.NewStyle().Background(success).Foreground(bgBase).Bold(true).Padding(0, 1),
		BadgeError:   lipgloss.NewStyle().Background(destructive).Foreground(onPrimary).Bold(true).Padding(0, 1),
		BadgeWarn:    lipgloss.NewStyle().Background(warning).Foreground(bgBase).Bold(true).Padding(0, 1),
		Subtle:       lipgloss.NewStyle().Foreground(fgSubtle),
		Muted:        lipgloss.NewStyle().Foreground(fgMuted),
		Key:          lipgloss.NewStyle().Foreground(successSubtle).Bold(true),

		DiffAddFg: diffAddFg,
		DiffAddBg: blendTint(diffAddFg, bgBase, 0.20),
		DiffDelFg: diffDelFg,
		DiffDelBg: blendTint(diffDelFg, bgBase, 0.15),
		DiffHunk:  lipgloss.NewStyle().Foreground(info).Bold(true),
	}
}

// BlendTint blends fg over bg in CIELAB, matching Crush's deriveDiffColors.
func blendTint(fg, bg color.Color, fraction float64) color.Color {
	const steps = 101
	ramp := lipgloss.Blend1D(steps, fg, bg)
	idx := min(int(math.Round((1-fraction)*(steps-1))), steps-1)
	return ramp[idx]
}

// Gradient renders s with a bold horizontal Dolly→Charple gradient like Crush's wordmark.
func (t Theme) Gradient(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	if len(runes) == 1 {
		return lipgloss.NewStyle().Foreground(t.Secondary).Bold(true).Render(s)
	}
	ramp := lipgloss.Blend1D(len(runes), t.Secondary, t.Primary)
	var b strings.Builder
	for i, r := range runes {
		b.WriteString(lipgloss.NewStyle().Foreground(ramp[i]).Bold(true).Render(string(r)))
	}
	return b.String()
}

// RenderHeader renders Crush's signature compact header bar with ╱╱╱ diagonals.
func (t Theme) RenderHeader(width int, rightMeta string) string {
	brand := t.HeaderCharm.Render(" Coffin") + " " + t.Gradient("ACP") + " "
	meta := t.HeaderMeta.Render(rightMeta)
	used := lipgloss.Width(brand) + lipgloss.Width(meta) + 3
	diagCount := max(3, width-used)
	diags := t.HeaderDiag.Render(strings.Repeat(HeaderDiag, diagCount))
	return brand + diags + " " + meta
}

// RenderDiff formats oldText→newText as a Crush-tinted unified diff.
func (t Theme) RenderDiff(path, oldText, newText string, maxWidth int) string {
	u := udiff.Unified(path, path, oldText, newText)
	if u == "" {
		return t.Muted.Render("(no diff)")
	}
	addStyle := lipgloss.NewStyle().Foreground(t.DiffAddFg).Background(t.DiffAddBg)
	delStyle := lipgloss.NewStyle().Foreground(t.DiffDelFg).Background(t.DiffDelBg)
	lines := strings.Split(strings.TrimSuffix(u, "\n"), "\n")
	var out []string
	for _, line := range lines {
		display := line
		if maxWidth > 4 && len(display) > maxWidth {
			display = display[:maxWidth-1] + "…"
		}
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			out = append(out, t.Subtle.Bold(true).Render(display))
		case strings.HasPrefix(line, "@@"):
			out = append(out, t.DiffHunk.Render(display))
		case strings.HasPrefix(line, "+"):
			out = append(out, addStyle.Width(max(len(display), min(maxWidth, 60))).Render(display))
		case strings.HasPrefix(line, "-"):
			out = append(out, delStyle.Width(max(len(display), min(maxWidth, 60))).Render(display))
		default:
			out = append(out, t.Subtle.Render(display))
		}
	}
	return strings.Join(out, "\n")
}
