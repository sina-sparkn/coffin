package styles

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// coffinWordmark is Coffin's 3-row geometric half-block wordmark, matching the
// visual rhythm of Crush's stylized letterforms.
var coffinWordmark = []string{
	"▄▀▀▀▀ ▄▀▀▀▄ █▀▀▀▀ █▀▀▀▀ ▀█▀ █▄  █",
	"█     █   █ █▀▀▀  █▀▀▀   █  █ ▀▄█",
	"▀▀▀▀▀ ▀▀▀▀▀ ▀     ▀     ▀▀▀ ▀   ▀",
}

// RenderLogo renders the Coffin block-letter wordmark with a CIELAB
// Secondary->Primary gradient. In compact mode, narrow widths, or ASCII mode,
// it emits a crisp single-line wordmark.
func (t Theme) RenderLogo(maxWidth int, compact bool) string {
	if compact || t.ASCII || maxWidth < lipgloss.Width(coffinWordmark[0]) {
		return t.Gradient(t.Glyphs.Brand + " COFFIN")
	}

	lineW := lipgloss.Width(coffinWordmark[0])
	ramp := lipgloss.Blend1D(lineW, t.Secondary, t.Primary)

	rows := make([]string, len(coffinWordmark))
	for r, line := range coffinWordmark {
		if t.NoColor {
			rows[r] = lipgloss.NewStyle().Bold(true).Render(line)
			continue
		}
		var b strings.Builder
		col := 0
		for _, ch := range line {
			c := ramp[min(col, len(ramp)-1)]
			b.WriteString(lipgloss.NewStyle().Foreground(c).Bold(true).Render(string(ch)))
			col++
		}
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// RenderLogoField renders the wide Coffin logo flanked by diagonal Crush-style
// accent rules fitting within maxWidth.
func (t Theme) RenderLogoField(maxWidth int) string {
	word := t.RenderLogo(maxWidth, false)
	wordW := lipgloss.Width(word)
	if maxWidth < wordW+8 {
		return word
	}
	leftW := 4
	rightW := max(4, min(14, maxWidth-wordW-leftW-2))
	leftRows := make([]string, len(coffinWordmark))
	rightRows := make([]string, len(coffinWordmark))
	for i := range coffinWordmark {
		leftRows[i] = t.HeaderDiag.Render(strings.Repeat(HeaderDiag, leftW))
		// Step the right diagonal field down by 1 cell per row like Crush.
		rw := max(2, rightW-i)
		rightRows[i] = t.HeaderDiag.Render(strings.Repeat(HeaderDiag, rw))
	}
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		strings.Join(leftRows, "\n"),
		" ",
		word,
		" ",
		strings.Join(rightRows, "\n"),
	)
}
