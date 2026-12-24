package styles

import (
	"fmt"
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
		return Truncate(title, width)
	}
	return head + " " + t.SectionLine.Render(strings.Repeat(SectionRule, width-hw-1))
}

// Card renders a rounded Gum-style card with optional title, badge, and focus ring.
func (t Theme) Card(title, badge, body string, width int, focused bool) string {
	if width < 8 {
		width = 8
	}
	borderColor := t.Palette.BorderMuted
	if focused {
		borderColor = t.Palette.Focus
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Background(t.BgSurface).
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
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Padding(0, SpaceXS).
		Width(width).
		Height(height)
	if title == "" {
		return box.Render(body)
	}
	return box.Render(title + "\n" + body)
}

// EmptyState renders a calm, informative empty view with optional shortcut hints.
func (t Theme) EmptyState(title, subtitle string, hints []string, width int) string {
	inner := max(16, min(68, width-4))
	var lines []string
	lines = append(lines, t.Gradient(BrandMark+" "+title))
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
	return t.Card("", "", strings.Join(lines, "\n"), inner, false)
}

// Toast renders a compact status/notification pill constrained to width.
func (t Theme) Toast(kind BadgeKind, msg string, width int) string {
	maxW := max(8, width-2)
	return t.Badge(kind, Truncate(msg, maxW))
}

// StatusDot renders a semantic state indicator dot.
func (t Theme) StatusDot(state string) string {
	switch state {
	case "ready", "idle", "ok", "completed":
		return t.IconSuccess.Render(DotReady)
	case "busy", "connecting", "loading":
		return lipgloss.NewStyle().Foreground(t.Secondary).Render(DotReady)
	case "asking", "warning":
		return lipgloss.NewStyle().Foreground(t.Warning).Bold(true).Render(DotAsk)
	case "error", "exited", "failed":
		return t.IconError.Render(DotExit)
	default:
		return t.Muted.Render(DotMissing)
	}
}

// ProgressBar renders a compact horizontal fill bar using Charmtone cells.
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
	bar := lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat("█", filled))
	rest := lipgloss.NewStyle().Foreground(t.BgElevated).Render(strings.Repeat("░", width-filled))
	return bar + rest
}

// ConfirmPills renders Gum-style horizontal confirmation pills.
func (t Theme) ConfirmPills(labels []string, selected int, stylesFor func(i int) BadgeKind) string {
	var pills []string
	for i, lbl := range labels {
		if i == selected {
			pills = append(pills, t.Badge(stylesFor(i), Pointer+" "+lbl))
		} else {
			pills = append(pills, t.Badge(BadgeKindSubtle, lbl))
		}
	}
	return strings.Join(pills, " ")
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
