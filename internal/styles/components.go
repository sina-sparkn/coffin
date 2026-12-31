package styles

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// BadgeKind selects a semantic pill style.
type BadgeKind string

const (
	BadgeKindPrimary BadgeKind = "primary"
	BadgeKindSubtle  BadgeKind = "subtle"
	BadgeKindSuccess BadgeKind = "success"
	BadgeKindInfo    BadgeKind = "info"
	BadgeKindWarn    BadgeKind = "warning"
	BadgeKindError   BadgeKind = "error"
)

// Badge renders a cohesive Gum-inspired pill badge.
func (t Theme) Badge(kind BadgeKind, label string) string {
	switch kind {
	case BadgeKindPrimary:
		return t.BadgePrimary.Render(label)
	case BadgeKindSuccess:
		return t.BadgeSuccess.Render(label)
	case BadgeKindInfo:
		return t.BadgeInfo.Render(label)
	case BadgeKindWarn:
		return t.BadgeWarn.Render(label)
	case BadgeKindError:
		return t.BadgeError.Render(label)
	default:
		return t.BadgeSubtle.Render(label)
	}
}

// KeyHint renders a compact keyboard shortcut cue ("k label").
func (t Theme) KeyHint(key, label string) string {
	return t.Key.Render(key) + " " + t.Muted.Render(label)
}

// SectionHeader renders a titled horizontal rule fitting within width.
func (t Theme) SectionHeader(title string, width int) string {
	if width <= 0 {
		return ""
	}
	head := t.SectionTitle.Render(title)
	hw := lipgloss.Width(head)
	if width <= hw+2 {
		return t.Truncate(title, width)
	}
	return head + " " + t.SectionLine.Render(strings.Repeat(t.Glyphs.SectionRule, width-hw-1))
}

// DialogTitleBar renders a calm modal title with a clean horizontal rule
// filling flush to width and optional right-aligned info.
func (t Theme) DialogTitleBar(title string, width int, info ...string) string {
	if width <= 0 {
		return ""
	}
	var tail string
	if len(info) > 0 && strings.TrimSpace(info[0]) != "" {
		tail = " " + t.Muted.Render(info[0])
	}
	tailW := lipgloss.Width(tail)
	avail := max(4, width-tailW)
	titleStr := t.Truncate(title, avail)
	styledTitle := lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(titleStr)
	rem := avail - lipgloss.Width(titleStr) - 1
	if rem <= 0 {
		return styledTitle + tail
	}
	ruleStyle := lipgloss.NewStyle().Foreground(t.Palette.BorderMuted)
	if t.NoColor {
		ruleStyle = lipgloss.NewStyle()
	}
	return styledTitle + " " + ruleStyle.Render(strings.Repeat(t.Glyphs.SectionRule, rem)) + tail
}

// PanelHeader renders a unified panel title rule: bold primary rule when
// focused and a calm muted rule when unfocused.
func (t Theme) PanelHeader(title string, width int, focused bool, info ...string) string {
	if focused {
		return t.DialogTitleBar(title, width, info...)
	}
	if len(info) > 0 && strings.TrimSpace(info[0]) != "" {
		tail := " " + t.Muted.Render(info[0])
		rem := max(4, width-lipgloss.Width(tail))
		return t.SectionHeader(title, rem) + tail
	}
	return t.SectionHeader(title, width)
}

// Card renders a bordered card with optional title, badge, and focus ring.
func (t Theme) Card(title, badge, body string, width int, focused bool) string {
	if width < 8 {
		width = 8
	}
	borderColor := t.Palette.BorderMuted
	if focused {
		borderColor = t.Palette.Focus
	}
	box := lipgloss.NewStyle().
		Border(t.Box).
		BorderForeground(borderColor).
		Padding(0, SpaceSM).
		Width(width)

	var parts []string
	if title != "" || badge != "" {
		header := title
		if badge != "" {
			if header != "" {
				header += " " + badge
			} else {
				header = badge
			}
		}
		parts = append(parts, header)
	}
	if body != "" {
		parts = append(parts, body)
	}
	return box.Render(strings.Join(parts, "\n"))
}

// Panel renders a bordered pane with fixed width and height.
func (t Theme) Panel(title, body string, width, height int, focused bool) string {
	if width < 8 {
		width = 8
	}
	borderColor := t.Palette.BorderMuted
	if focused {
		borderColor = t.Palette.Focus
	}
	box := lipgloss.NewStyle().
		Border(t.Box).
		BorderForeground(borderColor).
		Padding(0, SpaceXS).
		Width(width).
		Height(height)
	if title == "" {
		return box.Render(body)
	}
	return box.Render(title + "\n" + body)
}

// EmptyState renders a calm, borderless empty view with generous whitespace
// so it never introduces nested boxes next to sidebars or composers.
func (t Theme) EmptyState(title, subtitle string, hints []string, width int) string {
	inner := max(16, min(68, width-4))
	var lines []string
	lines = append(lines, t.Gradient(t.Glyphs.Brand+" "+title))
	if subtitle != "" {
		lines = append(lines, "")
		lines = append(lines, t.Subtle.Render(subtitle))
	}
	if len(hints) > 0 {
		lines = append(lines, "")
		for _, h := range hints {
			lines = append(lines, "  "+h)
		}
	}
	return lipgloss.NewStyle().Padding(1, 2).Width(min(inner+4, max(16, width))).Render(strings.Join(lines, "\n"))
}

// Toast renders a compact status/notification pill constrained to width.
func (t Theme) Toast(kind BadgeKind, msg string, width int) string {
	maxW := max(8, width-2)
	return t.Badge(kind, t.Truncate(msg, maxW))
}

// StatusDot renders a semantic state indicator glyph.
func (t Theme) StatusDot(state string) string {
	switch state {
	case "ready", "idle", "ok", "completed":
		return t.IconSuccess.Render(t.Glyphs.DotReady)
	case "busy", "connecting", "loading":
		return lipgloss.NewStyle().Foreground(t.Secondary).Render(t.Glyphs.DotReady)
	case "asking", "warning":
		return lipgloss.NewStyle().Foreground(t.Warning).Bold(true).Render(t.Glyphs.DotAsk)
	case "error", "exited", "failed":
		return t.IconError.Render(t.Glyphs.DotExit)
	default:
		return t.Muted.Render(t.Glyphs.DotMissing)
	}
}

// ProgressBar renders a compact horizontal fill bar using Charmtone cells or ASCII fallback.
func (t Theme) ProgressBar(used, size, width int) string {
	if size <= 0 || width < 4 {
		return ""
	}
	ratio := float64(used) / float64(size)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * float64(width))
	if filled > width {
		filled = width
	}
	fillColor := t.Success
	switch {
	case ratio >= 0.85:
		fillColor = t.Error
	case ratio >= 0.65:
		fillColor = t.Warning
	}
	if t.NoColor || t.ASCII {
		return strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
	}
	bar := lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat(t.Glyphs.BarFull, filled))
	rest := lipgloss.NewStyle().Foreground(t.BgElevated).Render(strings.Repeat(t.Glyphs.BarEmpty, width-filled))
	return bar + rest
}

// ConfirmPills renders Gum-style horizontal confirmation pills.
func (t Theme) ConfirmPills(labels []string, selected int, stylesFor func(i int) BadgeKind) string {
	var pills []string
	for i, lbl := range labels {
		if i == selected {
			pills = append(pills, t.Badge(stylesFor(i), t.Glyphs.Pointer+" "+lbl))
		} else {
			pills = append(pills, t.Badge(BadgeKindSubtle, lbl))
		}
	}
	return strings.Join(pills, " ")
}

// RowSeg is a styled segment rendered inside an unbroken highlight row.
type RowSeg struct {
	Text   string
	FG     color.Color
	Bold   bool
	Italic bool
}

// SelectedRow renders a Crush-style full-bleed solid Primary highlighted row
// with crisp OnPrimary contrast across every segment (zero ANSI reset holes).
// In NO_COLOR mode it falls back to reverse video.
func (t Theme) SelectedRow(width int, segs ...RowSeg) string {
	return t.highlightRow(width, t.Primary, t.OnPrimary, t.OnPrimary, segs...)
}

// DangerRow renders a seamless full-width destructive confirmation row.
func (t Theme) DangerRow(width int, segs ...RowSeg) string {
	return t.highlightRow(width, t.Destructive, t.OnPrimary, t.OnPrimary, segs...)
}

func (t Theme) highlightRow(width int, bg, _, defaultFG color.Color, segs ...RowSeg) string {
	if width <= 0 {
		return ""
	}
	if t.NoColor {
		var plain strings.Builder
		plain.WriteString(t.Glyphs.Pointer + " ")
		for _, s := range segs {
			plain.WriteString(s.Text)
		}
		txt := t.Truncate(plain.String(), width)
		pad := max(0, width-lipgloss.Width(txt))
		return lipgloss.NewStyle().Reverse(true).Bold(true).Render(txt + strings.Repeat(" ", pad))
	}

	var b strings.Builder
	// Match the 2-cell left gutter used by unselected rows so highlight never shifts text left.
	padStyle := lipgloss.NewStyle().Background(bg).Foreground(defaultFG)
	b.WriteString(padStyle.Render("  "))
	used := 2

	for _, s := range segs {
		if s.Text == "" || used >= width {
			continue
		}
		txt := t.Truncate(s.Text, width-used)
		// Force high-contrast defaultFG on solid Primary/Destructive fills so
		// dark or low-contrast foreground hints never disappear inside the bar.
		st := lipgloss.NewStyle().Background(bg).Foreground(defaultFG)
		if s.Bold {
			st = st.Bold(true)
		}
		if s.Italic {
			st = st.Italic(true)
		}
		b.WriteString(st.Render(txt))
		used += lipgloss.Width(txt)
	}
	if pad := width - used; pad > 0 {
		b.WriteString(lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad)))
	}
	return b.String()
}

// EscapeControl replaces ASCII control characters (including \r, \x1b, \x07)
// with visible escaped forms so untrusted text cannot spoof or overwrite terminal
// lines (audit #4). Set keepNewlines=true for multiline conversation content.
func EscapeControl(s string, keepNewlines bool) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' && keepNewlines:
			b.WriteRune(r)
		case r == '\t' && keepNewlines:
			b.WriteRune(r)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == 0x1b:
			b.WriteString(`\x1b`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FormatCount formats token counts concisely (e.g., 12400 -> "12.4k").
func FormatCount(n int) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// RenderScrollbar returns exactly height single-cell vertical scrollbar rows
// for a scrollable list/viewport. Returns nil when content fits without scrolling.
func (t Theme) RenderScrollbar(total, visible, offset, height int) []string {
	if height <= 0 || visible <= 0 || total <= visible {
		return nil
	}
	maxOff := total - visible
	if offset < 0 {
		offset = 0
	}
	if offset > maxOff {
		offset = maxOff
	}
	thumbH := max(1, (height*visible+total/2)/total)
	if thumbH > height {
		thumbH = height
	}
	thumbStart := 0
	if height > thumbH && maxOff > 0 {
		thumbStart = (offset*(height-thumbH) + maxOff/2) / maxOff
	}
	thumbSt := lipgloss.NewStyle().Foreground(t.Primary)
	trackSt := lipgloss.NewStyle().Foreground(t.Palette.BorderMuted)
	if t.NoColor {
		thumbSt = lipgloss.NewStyle()
		trackSt = lipgloss.NewStyle()
	}
	thumbChar := t.Glyphs.ScrollThumb
	trackChar := t.Glyphs.ScrollTrack
	if t.NoColor {
		thumbChar = "#"
		trackChar = "|"
	}
	out := make([]string, height)
	for i := 0; i < height; i++ {
		if i >= thumbStart && i < thumbStart+thumbH {
			out[i] = thumbSt.Render(thumbChar)
		} else {
			out[i] = trackSt.Render(trackChar)
		}
	}
	return out
}

// AttachScrollbar appends a 1-cell vertical scrollbar to each line, padding or
// trimming each row cleanly to contentW so total width equals contentW+1.
func AttachScrollbar(lines []string, bar []string, contentW int) []string {
	if len(bar) == 0 || contentW < 1 {
		return lines
	}
	out := make([]string, len(bar))
	for i := 0; i < len(bar); i++ {
		row := ""
		if i < len(lines) {
			row = lines[i]
		}
		rw := lipgloss.Width(row)
		if rw > contentW {
			row = lipgloss.NewStyle().MaxWidth(contentW).Render(row)
			rw = lipgloss.Width(row)
		}
		if rw < contentW {
			row += strings.Repeat(" ", contentW-rw)
		}
		out[i] = row + bar[i]
	}
	return out
}
