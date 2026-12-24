// Package styles reproduces Crush's Charmtone Pantera identity with Gum-style
// rounded cards, pill badges, and focused composer borders using Lipgloss v2.
package styles

import (
	"image/color"
	"math"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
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

// Theme holds Crush's Charmtone Pantera tokens and Gum-inspired components.
type Theme struct {
	Primary      color.Color
	Secondary    color.Color
	Accent       color.Color
	BgBase       color.Color
	BgSurface    color.Color
	BgElevated   color.Color
	FgBase       color.Color
	FgSubtle     color.Color
	FgMuted      color.Color
	FgMostSubtle color.Color
	OnPrimary    color.Color
	Success      color.Color
	Error        color.Color
	Destructive  color.Color
	Warning      color.Color
	Info         color.Color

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

	HeroCard     lipgloss.Style
	FilterBox    lipgloss.Style
	ComposerBox  lipgloss.Style
	ComposerShl  lipgloss.Style
	ComposerBlur lipgloss.Style
	DirChip      lipgloss.Style
	RowSelected  lipgloss.Style
	KeyChip      lipgloss.Style

	SidebarBox   lipgloss.Style
	SectionTitle lipgloss.Style
	SectionLine  lipgloss.Style
	DialogBox    lipgloss.Style
	DialogTitle  lipgloss.Style
	BadgePrimary lipgloss.Style
	BadgeSubtle  lipgloss.Style
	BadgeSuccess lipgloss.Style
	BadgeInfo    lipgloss.Style
	BadgeError   lipgloss.Style
	BadgeWarn    lipgloss.Style
	BtnAllow     lipgloss.Style
	BtnReject    lipgloss.Style
	Spinner      lipgloss.Style
	Subtle       lipgloss.Style
	Muted        lipgloss.Style
	Key          lipgloss.Style

	DiffAddFg color.Color
	DiffAddBg color.Color
	DiffDelFg color.Color
	DiffDelBg color.Color
	DiffHunk  lipgloss.Style
}

// Default builds Coffin's Charmtone Pantera + Gum theme.
func Default() Theme {
	primary := tone.Charple
	secondary := tone.Dolly
	accent := tone.Bok
	bgBase := tone.Pepper
	bgSurface := tone.BBQ
	bgElevated := tone.Char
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
		Primary:      primary,
		Secondary:    secondary,
		Accent:       accent,
		BgBase:       bgBase,
		BgSurface:    bgSurface,
		BgElevated:   bgElevated,
		FgBase:       fgBase,
		FgSubtle:     fgSubtle,
		FgMuted:      fgMuted,
		FgMostSubtle: fgMostSubtle,
		OnPrimary:    onPrimary,
		Success:      success,
		Error:        errColor,
		Destructive:  destructive,
		Warning:      warning,
		Info:         info,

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
			Background(bgElevated).
			Padding(0, 1),

		UserBlock: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: BorderThick}, false, false, false, true).
			BorderForeground(primary).
			Background(bgSurface).
			Padding(0, 1).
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
			Background(bgSurface).
			Padding(0, 1).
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

		PromptNormalIcon: lipgloss.NewStyle().Foreground(success).Bold(true).SetString(" > "),
		PromptNormalDots: lipgloss.NewStyle().Foreground(tone.Guac).SetString(" · "),
		PromptShellIcon:  lipgloss.NewStyle().Foreground(tone.Salt).Background(tone.Hazy).Bold(true).SetString(" ! "),
		PromptShellDots:  lipgloss.NewStyle().Foreground(tone.Hazy).SetString(" · "),

		HeroCard: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Background(bgSurface).
			Padding(0, 2),
		FilterBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Padding(0, 1),
		ComposerBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Padding(0, 1),
		ComposerShl: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(tone.Hazy).
			Padding(0, 1),
		ComposerBlur: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(tone.Iron).
			Padding(0, 1),
		DirChip: lipgloss.NewStyle().
			Background(bgElevated).
			Foreground(fgBase).
			Padding(0, 1),
		RowSelected: lipgloss.NewStyle().
			Background(bgElevated).
			Foreground(fgBase).
			Bold(true),
		KeyChip: lipgloss.NewStyle().
			Background(bgElevated).
			Foreground(successSubtle).
			Bold(true).
			Padding(0, 1),

		SidebarBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Padding(0, 1),
		SectionTitle: lipgloss.NewStyle().Foreground(fgSubtle).Bold(true),
		SectionLine:  lipgloss.NewStyle().Foreground(bgElevated),

		DialogBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primary).
			Background(bgSurface).
			Padding(1, 2),
		DialogTitle:  lipgloss.NewStyle().Foreground(secondary).Bold(true),
		BadgePrimary: lipgloss.NewStyle().Background(primary).Foreground(onPrimary).Bold(true).Padding(0, 1),
		BadgeSubtle:  lipgloss.NewStyle().Background(bgElevated).Foreground(fgSubtle).Padding(0, 1),
		BadgeSuccess: lipgloss.NewStyle().Background(success).Foreground(bgBase).Bold(true).Padding(0, 1),
		BadgeInfo:    lipgloss.NewStyle().Background(info).Foreground(bgBase).Bold(true).Padding(0, 1),
		BadgeError:   lipgloss.NewStyle().Background(destructive).Foreground(onPrimary).Bold(true).Padding(0, 1),
		BadgeWarn:    lipgloss.NewStyle().Background(warning).Foreground(bgBase).Bold(true).Padding(0, 1),
		BtnAllow:     lipgloss.NewStyle().Background(success).Foreground(bgBase).Bold(true).Padding(0, 1),
		BtnReject:    lipgloss.NewStyle().Background(destructive).Foreground(onPrimary).Bold(true).Padding(0, 1),
		Spinner:      lipgloss.NewStyle().Foreground(secondary).Bold(true),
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

// TextareaStyles mirrors Crush's s.Editor.Textarea styling.
func (t Theme) TextareaStyles() textarea.Styles {
	base := lipgloss.NewStyle().Foreground(t.FgBase)
	return textarea.Styles{
		Focused: textarea.StyleState{
			Base:             base,
			Text:             base,
			LineNumber:       lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			CursorLine:       base,
			CursorLineNumber: lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			Placeholder:      lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			Prompt:           lipgloss.NewStyle().Foreground(t.Success),
		},
		Blurred: textarea.StyleState{
			Base:             base,
			Text:             lipgloss.NewStyle().Foreground(t.FgMuted),
			LineNumber:       lipgloss.NewStyle().Foreground(t.FgMuted),
			CursorLine:       base,
			CursorLineNumber: lipgloss.NewStyle().Foreground(t.FgMuted),
			Placeholder:      lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			Prompt:           lipgloss.NewStyle().Foreground(t.FgMuted),
		},
		Cursor: textarea.CursorStyle{
			Color: t.Secondary,
			Shape: tea.CursorBlock,
			Blink: true,
		},
	}
}

// TextInputStyles mirrors Crush's launcher/filter input styling.
func (t Theme) TextInputStyles() textinput.Styles {
	return textinput.Styles{
		Focused: textinput.StyleState{
			Text:        lipgloss.NewStyle().Foreground(t.FgBase),
			Placeholder: lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			Prompt:      lipgloss.NewStyle().Foreground(t.Success).Bold(true),
		},
		Blurred: textinput.StyleState{
			Text:        lipgloss.NewStyle().Foreground(t.FgMuted),
			Placeholder: lipgloss.NewStyle().Foreground(t.FgMostSubtle),
			Prompt:      lipgloss.NewStyle().Foreground(t.FgMuted),
		},
		Cursor: textinput.CursorStyle{
			Color: t.Secondary,
			Shape: tea.CursorBlock,
			Blink: true,
		},
	}
}

// blendTint blends fg over bg in CIELAB, matching Crush's deriveDiffColors.
func blendTint(fg, bg color.Color, fraction float64) color.Color {
	const steps = 101
	ramp := lipgloss.Blend1D(steps, fg, bg)
	idx := min(int(math.Round((1-fraction)*(steps-1))), steps-1)
	return ramp[idx]
}

// Truncate safely shortens plain text to maxWidth display cells without breaking UTF-8.
func Truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > maxWidth-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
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

// CrushAnimFrame renders Crush's signature 15-cell cycling scrambled-rune
// gradient animation (Charple→Dolly) with staggered '.' entrance and a subtle
// Oyster elapsed timer suffix. Matches inspires/crush/internal/ui/anim/anim.go.
func (t Theme) CrushAnimFrame(frame int, elapsed string) string {
	const (
		size          = 15
		maxBirthSteps = 20
		runes         = "0123456789abcdefABCDEF~!@#$£€%^&*()+=_"
	)
	alphabet := []rune(runes)
	ramp := lipgloss.Blend1D(size*3, t.Primary, t.Secondary, t.Primary, t.Secondary)
	var b strings.Builder
	b.WriteString("  ")
	for i := 0; i < size; i++ {
		colorIdx := (i + frame) % len(ramp)
		st := lipgloss.NewStyle().Foreground(ramp[colorIdx])
		birth := (i*7 + 3) % maxBirthSteps
		if frame < birth {
			b.WriteString(st.Render("."))
			continue
		}
		// Deterministic pseudo-random glyph cycle per column & frame.
		idx := ((frame*11 + i*17) ^ (frame >> 1)) % len(alphabet)
		if idx < 0 {
			idx += len(alphabet)
		}
		b.WriteString(st.Render(string(alphabet[idx])))
	}
	if elapsed != "" {
		b.WriteString(" ")
		b.WriteString(lipgloss.NewStyle().Foreground(t.FgMostSubtle).Render(elapsed))
	}
	return b.String()
}

// RenderHeader renders Crush's signature compact header bar with ╱╱╱ diagonals,
// strictly fitting within width.
func (t Theme) RenderHeader(width int, rightMeta string) string {
	if width <= 0 {
		return ""
	}
	brand := t.HeaderCharm.Render(" Coffin") + " " + t.Gradient("ACP") + " "
	brandW := lipgloss.Width(brand)
	if width <= brandW+4 {
		return Truncate(" Coffin ACP", width)
	}
	minDiags := 3
	maxMetaW := max(0, width-brandW-minDiags-1)
	metaText := Truncate(rightMeta, maxMetaW)
	meta := t.HeaderMeta.Render(metaText)
	used := brandW + lipgloss.Width(meta) + 1
	diagCount := max(minDiags, width-used)
	return brand + t.HeaderDiag.Render(strings.Repeat(HeaderDiag, diagCount)) + " " + meta
}

// RenderDiff formats oldText→newText as a Crush-tinted unified diff.
func (t Theme) RenderDiff(path, oldText, newText string, maxWidth int) string {
	u := udiff.Unified(path, path, oldText, newText)
	if u == "" {
		return t.Muted.Render("(no diff)")
	}
	if maxWidth < 12 {
		maxWidth = 12
	}
	bandW := min(maxWidth, 60)
	addStyle := lipgloss.NewStyle().Foreground(t.DiffAddFg).Background(t.DiffAddBg)
	delStyle := lipgloss.NewStyle().Foreground(t.DiffDelFg).Background(t.DiffDelBg)
	lines := strings.Split(strings.TrimSuffix(u, "\n"), "\n")
	var out []string
	for _, line := range lines {
		display := Truncate(line, maxWidth)
		w := max(lipgloss.Width(display), bandW)
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			out = append(out, t.Subtle.Bold(true).Render(display))
		case strings.HasPrefix(line, "@@"):
			out = append(out, t.DiffHunk.Render(display))
		case strings.HasPrefix(line, "+"):
			out = append(out, addStyle.Width(w).Render(display))
		case strings.HasPrefix(line, "-"):
			out = append(out, delStyle.Width(w).Render(display))
		default:
			out = append(out, t.Subtle.Render(display))
		}
	}
	return strings.Join(out, "\n")
}
