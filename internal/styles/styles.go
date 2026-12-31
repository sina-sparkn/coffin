// Package styles defines Coffin's Charmtone Pantera design system with
// Gum-inspired rounded cards, semantic pill badges, and focused composer borders.
package styles

import (
	"image/color"
	"math"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/aymanbagabas/go-udiff"
)

// Theme holds Coffin's Charmtone semantic tokens and reusable Lipgloss styles.
type Theme struct {
	Name    string
	NoColor bool
	ASCII   bool
	Icons   string
	Glyphs  Glyphs
	Box     lipgloss.Border
	Palette Palette

	Primary      color.Color
	Secondary    color.Color
	Accent       color.Color
	BgBase       color.Color
	BgSurface    color.Color
	BgElevated   color.Color
	SelectionBg  color.Color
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
	ToolCard     lipgloss.Style
	ToolCardDone lipgloss.Style
	ToolCardFail lipgloss.Style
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

	HeroCard       lipgloss.Style
	FilterBox      lipgloss.Style
	FilterBoxFocus lipgloss.Style
	ComposerBox    lipgloss.Style
	ComposerShl    lipgloss.Style
	ComposerBlur   lipgloss.Style
	DirChip        lipgloss.Style
	RowSelected    lipgloss.Style
	CardSelected   lipgloss.Style
	CardNormal     lipgloss.Style
	KeyChip        lipgloss.Style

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

// Default builds Coffin's Charmtone Pantera + Gum dark theme.
func Default() Theme {
	return buildTheme(DefaultPalette(), "dark", false)
}

func buildTheme(p Palette, name string, noColor bool) Theme {
	return buildThemeWithOpts(p, name, noColor, false, "unicode")
}

func buildThemeWithOpts(p Palette, name string, noColor, ascii bool, icons string) Theme {
	g := UnicodeGlyphs()
	box := lipgloss.RoundedBorder()
	if ascii {
		g = ASCIIGlyphs()
		box = lipgloss.ASCIIBorder()
	}
	if icons == "" {
		if ascii {
			icons = "ascii"
		} else {
			icons = "unicode"
		}
	}
	diffAddFg := p.DiffAddFg
	diffDelFg := p.DiffDelFg
	var diffAddBg, diffDelBg color.Color = lipgloss.NoColor{}, lipgloss.NoColor{}
	selBg := p.SelectionBg
	if !noColor {
		diffAddBg = blendTint(p.DiffAddBase, p.BgBase, 0.25)
		diffDelBg = blendTint(p.DiffDelBase, p.BgBase, 0.22)
		switch name {
		case "light":
			selBg = blendTint(p.Primary, p.SelectionBg, 0.14)
		case "high-contrast":
			selBg = p.SelectionBg
		default:
			selBg = blendTint(p.Primary, p.BgElevated, 0.28)
		}
	}
	p.SelectionBg = selBg

	return Theme{
		Name:    name,
		NoColor: noColor,
		ASCII:   ascii,
		Icons:   icons,
		Glyphs:  g,
		Box:     box,
		Palette: p,

		Primary:      p.Primary,
		Secondary:    p.Secondary,
		Accent:       p.Accent,
		BgBase:       p.BgBase,
		BgSurface:    p.BgSurface,
		BgElevated:   p.BgElevated,
		SelectionBg:  selBg,
		FgBase:       p.FgBase,
		FgSubtle:     p.FgSubtle,
		FgMuted:      p.FgMuted,
		FgMostSubtle: p.FgMostSubtle,
		OnPrimary:    p.OnPrimary,
		Success:      p.Success,
		Error:        p.Error,
		Destructive:  p.Destructive,
		Warning:      p.Warning,
		Info:         p.Info,

		HeaderCharm: lipgloss.NewStyle().Foreground(p.Secondary).Bold(true),
		HeaderDiag:  lipgloss.NewStyle().Foreground(p.BorderMuted),
		HeaderMeta:  lipgloss.NewStyle().Foreground(p.FgMuted),
		HeaderDir:   lipgloss.NewStyle().Foreground(p.FgSubtle),
		HeaderSep:   lipgloss.NewStyle().Foreground(p.FgMostSubtle),

		TabActive: lipgloss.NewStyle().
			Foreground(p.OnPrimary).
			Background(p.Primary).
			Bold(true).
			Padding(0, 1),
		TabInactive: lipgloss.NewStyle().
			Foreground(p.FgMuted).
			Background(p.BgElevated).
			Padding(0, 1),

		UserBlock: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThick}, false, false, false, true).
			BorderForeground(p.Primary).
			Padding(0, 1).
			Foreground(p.FgBase),
		AgentLabel: lipgloss.NewStyle().
			Foreground(p.Secondary).
			Bold(true),
		ThoughtText: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThin}, false, false, false, true).
			BorderForeground(p.BorderMuted).
			PaddingLeft(1).
			Foreground(p.FgMuted).
			Italic(true),
		ShellBlock: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThick}, false, false, false, true).
			BorderForeground(p.ShellAccent).
			Padding(0, 1).
			Foreground(p.FgBase),
		ToolCard: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThin}, false, false, false, true).
			BorderForeground(p.Info).
			PaddingLeft(1),
		ToolCardDone: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThin}, false, false, false, true).
			BorderForeground(p.Success).
			PaddingLeft(1),
		ToolCardFail: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: g.BorderThin}, false, false, false, true).
			BorderForeground(p.Error).
			PaddingLeft(1),

		ToolTitle:   lipgloss.NewStyle().Foreground(p.Info).Bold(true),
		ToolParam:   lipgloss.NewStyle().Foreground(p.FgMuted),
		ToolBody:    lipgloss.NewStyle().PaddingLeft(1).Foreground(p.FgSubtle),
		IconPending: lipgloss.NewStyle().Foreground(p.Info),
		IconSuccess: lipgloss.NewStyle().Foreground(p.Success),
		IconError:   lipgloss.NewStyle().Foreground(p.Error),
		PlanDone:    lipgloss.NewStyle().Foreground(p.Success),
		PlanActive:  lipgloss.NewStyle().Foreground(p.Info).Bold(true),
		PlanPending: lipgloss.NewStyle().Foreground(p.FgMuted),

		PromptNormalIcon: lipgloss.NewStyle().Foreground(p.Primary).Bold(true).SetString(" > "),
		PromptNormalDots: lipgloss.NewStyle().Foreground(p.Primary).SetString("   "),
		PromptShellIcon:  lipgloss.NewStyle().Foreground(p.OnPrimary).Background(p.ShellAccent).Bold(true).SetString(" ! "),
		PromptShellDots:  lipgloss.NewStyle().Foreground(p.ShellAccent).SetString("   "),

		HeroCard: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.Primary).
			Padding(0, 2),
		FilterBox: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.BorderMuted).
			Padding(0, 1),
		FilterBoxFocus: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.Primary).
			Padding(0, 1),
		ComposerBox: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.Primary).
			Padding(0, 1),
		ComposerShl: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.ShellAccent).
			Padding(0, 1),
		ComposerBlur: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.BorderMuted).
			Padding(0, 1),
		DirChip: lipgloss.NewStyle().
			Background(p.BgElevated).
			Foreground(p.FgBase).
			Padding(0, 1),
		RowSelected: lipgloss.NewStyle().
			Background(selBg).
			Foreground(p.FgBase).
			Bold(true),
		CardSelected: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.Primary).
			Background(selBg).
			Padding(0, 1),
		CardNormal: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.BorderMuted).
			Padding(0, 1),
		KeyChip: lipgloss.NewStyle().
			Background(p.BgElevated).
			Foreground(p.Accent).
			Bold(true).
			Padding(0, 1),

		SidebarBox: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.BorderMuted).
			Padding(0, 1),
		SectionTitle: lipgloss.NewStyle().Foreground(p.FgSubtle).Bold(true),
		SectionLine:  lipgloss.NewStyle().Foreground(p.BgElevated),

		DialogBox: lipgloss.NewStyle().
			Border(box).
			BorderForeground(p.Primary).
			Padding(1, 2),
		DialogTitle:  lipgloss.NewStyle().Foreground(p.Secondary).Bold(true),
		BadgePrimary: lipgloss.NewStyle().Background(p.Primary).Foreground(p.OnPrimary).Bold(true).Padding(0, 1),
		BadgeSubtle:  lipgloss.NewStyle().Background(p.BgElevated).Foreground(p.FgSubtle).Padding(0, 1),
		BadgeSuccess: lipgloss.NewStyle().Background(p.Success).Foreground(p.BgBase).Bold(true).Padding(0, 1),
		BadgeInfo:    lipgloss.NewStyle().Background(p.Info).Foreground(p.BgBase).Bold(true).Padding(0, 1),
		BadgeError:   lipgloss.NewStyle().Background(p.Destructive).Foreground(p.OnPrimary).Bold(true).Padding(0, 1),
		BadgeWarn:    lipgloss.NewStyle().Background(p.Warning).Foreground(p.BgBase).Bold(true).Padding(0, 1),
		BtnAllow:     lipgloss.NewStyle().Background(p.Success).Foreground(p.BgBase).Bold(true).Padding(0, 1),
		BtnReject:    lipgloss.NewStyle().Background(p.Destructive).Foreground(p.OnPrimary).Bold(true).Padding(0, 1),
		Spinner:      lipgloss.NewStyle().Foreground(p.Secondary).Bold(true),
		Subtle:       lipgloss.NewStyle().Foreground(p.FgSubtle),
		Muted:        lipgloss.NewStyle().Foreground(p.FgMuted),
		Key:          lipgloss.NewStyle().Foreground(p.Accent).Bold(true),

		DiffAddFg: diffAddFg,
		DiffAddBg: diffAddBg,
		DiffDelFg: diffDelFg,
		DiffDelBg: diffDelBg,
		DiffHunk:  lipgloss.NewStyle().Foreground(p.Info).Bold(true),
	}
}

// TextareaStyles configures the prompt composer textarea.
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

// TextInputStyles configures launcher, filter, and modal inputs.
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

// blendTint blends fg over bg in CIELAB space.
func blendTint(fg, bg color.Color, fraction float64) color.Color {
	const steps = 101
	ramp := lipgloss.Blend1D(steps, fg, bg)
	idx := min(int(math.Round((1-fraction)*(steps-1))), steps-1)
	return ramp[idx]
}

// Truncate safely shortens plain text to maxWidth display cells without breaking UTF-8.
func Truncate(s string, maxWidth int) string {
	return TruncateWith(s, maxWidth, Ellipsis)
}

// Truncate shortens plain text using the theme's ellipsis glyph ("…" or "...").
func (t Theme) Truncate(s string, maxWidth int) string {
	return TruncateWith(s, maxWidth, t.Glyphs.Ellipsis)
}

// TruncateWith safely shortens plain text to maxWidth display cells using ell.
func TruncateWith(s string, maxWidth int, ell string) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	ew := lipgloss.Width(ell)
	if maxWidth <= ew {
		return TruncateHeadASCII(ell, maxWidth)
	}
	var b strings.Builder
	w := 0
	limit := maxWidth - ew
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > limit {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString(ell)
	return b.String()
}

func TruncateHeadASCII(s string, maxWidth int) string {
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > maxWidth {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String()
}

// Gradient renders s with a bold horizontal Dolly→Charple gradient.
func (t Theme) Gradient(s string) string {
	if t.NoColor {
		return lipgloss.NewStyle().Bold(true).Render(s)
	}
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

// LoadingFrame renders a calm Braille (or ASCII) spinner with optional phase
// label and elapsed timer. Never emits random gibberish characters.
func (t Theme) LoadingFrame(frame int, phase, elapsed string) string {
	frames := t.Glyphs.Spinner
	if len(frames) == 0 {
		frames = BrailleFrames
	}
	idx := frame % len(frames)
	if idx < 0 {
		idx += len(frames)
	}
	glyph := frames[idx]
	label := phase
	if label == "" {
		label = "Working" + t.Glyphs.Ellipsis
	}
	var spinStr string
	if t.NoColor {
		spinStr = glyph
	} else {
		spinStr = lipgloss.NewStyle().Foreground(t.Secondary).Bold(true).Render(glyph)
	}
	out := "  " + spinStr + " " + t.Subtle.Render(label)
	if elapsed != "" {
		if t.NoColor {
			out += " " + elapsed
		} else {
			out += " " + t.Muted.Render(elapsed)
		}
	}
	return out
}

// CoffinAnimFrame renders Coffin's calm inline loading indicator.
func (t Theme) CoffinAnimFrame(frame int, elapsed string) string {
	return t.LoadingFrame(frame, "", elapsed)
}

// CrushAnimFrame delegates to CoffinAnimFrame for compatibility.
func (t Theme) CrushAnimFrame(frame int, elapsed string) string {
	return t.CoffinAnimFrame(frame, elapsed)
}

// RenderHeader renders Coffin's calm top bar with right-aligned metadata,
// leaving generous room even at 80 columns and strictly fitting within width.
func (t Theme) RenderHeader(width int, rightMeta string) string {
	if width <= 0 {
		return ""
	}
	brand := " " + t.HeaderCharm.Render(t.Glyphs.Brand+" Coffin") + " "
	brandW := lipgloss.Width(brand)
	if width <= brandW+2 {
		return t.Truncate(" "+t.Glyphs.Brand+" Coffin", width)
	}
	if rightMeta == "" {
		ruleW := max(0, width-brandW-1)
		if ruleW == 0 {
			return brand
		}
		return brand + t.HeaderDiag.Render(strings.Repeat(t.Glyphs.SectionRule, ruleW)) + " "
	}
	maxMetaW := max(0, width-brandW-3)
	metaText := t.Truncate(rightMeta, maxMetaW)
	meta := t.HeaderMeta.Render(metaText)
	used := brandW + lipgloss.Width(meta) + 1
	gap := max(1, width-used)
	return brand + strings.Repeat(" ", gap) + meta + " "
}

// RenderSideBySideDiff renders oldText and newText in two aligned columns when
// maxWidth is wide enough (>=110 inner cols), falling back to unified diff otherwise.
func (t Theme) RenderSideBySideDiff(path, oldText, newText string, maxWidth int) string {
	if maxWidth < 110 {
		return t.RenderDiff(path, oldText, newText, maxWidth)
	}
	oldLines := strings.Split(strings.TrimSuffix(oldText, "\n"), "\n")
	newLines := strings.Split(strings.TrimSuffix(newText, "\n"), "\n")
	if oldText == "" {
		oldLines = nil
	}
	if newText == "" {
		newLines = nil
	}
	colW := (maxWidth - 3) / 2
	addStyle := lipgloss.NewStyle().Foreground(t.DiffAddFg).Background(t.DiffAddBg)
	delStyle := lipgloss.NewStyle().Foreground(t.DiffDelFg).Background(t.DiffDelBg)
	sep := t.Muted.Render(" " + t.Glyphs.BorderThin + " ")

	header := t.Subtle.Bold(true).Width(colW).Render(t.Truncate("before: "+path, colW)) +
		sep +
		t.Subtle.Bold(true).Width(colW).Render(t.Truncate("after: "+path, colW))
	out := []string{header}
	n := max(len(oldLines), len(newLines))
	for i := 0; i < n; i++ {
		lText, rText := "", ""
		hasL, hasR := i < len(oldLines), i < len(newLines)
		if hasL {
			lText = oldLines[i]
		}
		if hasR {
			rText = newLines[i]
		}
		same := hasL && hasR && lText == rText
		lDisp := Truncate(lText, colW)
		rDisp := Truncate(rText, colW)
		var lCell, rCell string
		if same {
			lCell = t.Subtle.Width(colW).Render(lDisp)
			rCell = t.Subtle.Width(colW).Render(rDisp)
		} else {
			if hasL {
				lCell = delStyle.Width(colW).Render(lDisp)
			} else {
				lCell = strings.Repeat(" ", colW)
			}
			if hasR {
				rCell = addStyle.Width(colW).Render(rDisp)
			} else {
				rCell = strings.Repeat(" ", colW)
			}
		}
		out = append(out, lCell+sep+rCell)
	}
	return strings.Join(out, "\n")
}

// RenderDiff formats oldText→newText as a crisp Charmtone-tinted unified diff
// with uniform band width and high foreground/background contrast.
func (t Theme) RenderDiff(path, oldText, newText string, maxWidth int) string {
	u := udiff.Unified(path, path, oldText, newText)
	if u == "" {
		return t.Muted.Render("(no diff)")
	}
	if maxWidth < 12 {
		maxWidth = 12
	}
	addStyle := lipgloss.NewStyle().Foreground(t.DiffAddFg).Background(t.DiffAddBg)
	delStyle := lipgloss.NewStyle().Foreground(t.DiffDelFg).Background(t.DiffDelBg)
	lines := strings.Split(strings.TrimSuffix(u, "\n"), "\n")
	var out []string
	for _, line := range lines {
		display := t.Truncate(line, maxWidth)
		dw := lipgloss.Width(display)
		pad := strings.Repeat(" ", max(0, maxWidth-dw))
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			out = append(out, t.Subtle.Bold(true).Render(display))
		case strings.HasPrefix(line, "@@"):
			out = append(out, t.DiffHunk.Render(display))
		case strings.HasPrefix(line, "+"):
			out = append(out, addStyle.Render(display+pad))
		case strings.HasPrefix(line, "-"):
			out = append(out, delStyle.Render(display+pad))
		default:
			out = append(out, t.Subtle.Render(display))
		}
	}
	return strings.Join(out, "\n")
}
