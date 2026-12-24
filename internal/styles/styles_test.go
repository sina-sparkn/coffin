package styles

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func TestDesignSystemComponents(t *testing.T) {
	th := Default()
	if FormatCount(999) != "999" || FormatCount(12500) != "12.5k" || FormatCount(1500000) != "1.5M" {
		t.Fatal("unexpected FormatCount output")
	}
	bar := th.ProgressBar(75, 100, 10)
	if lipgloss.Width(bar) != 10 {
		t.Fatalf("expected progress bar width 10, got %d", lipgloss.Width(bar))
	}
	card := stripANSI(th.Card("Title", th.Badge(BadgeKindInfo, "INFO"), "body", 40, true))
	if !strings.Contains(card, "Title") || !strings.Contains(card, "body") {
		t.Fatalf("unexpected card: %s", card)
	}
	empty := stripANSI(th.EmptyState("Ready", "subtitle", []string{th.KeyHint("@file", "attach")}, 50))
	if !strings.Contains(empty, "Ready") || !strings.Contains(empty, "@file") {
		t.Fatalf("unexpected empty state: %s", empty)
	}
	for _, w := range []int{24, 40, 80, 120, 160} {
		hdr := th.RenderHeader(w, "project/dir · main · code · 42%")
		if got := lipgloss.Width(hdr); got > w {
			t.Fatalf("header width %d exceeded %d", got, w)
		}
	}

	logo := th.RenderLogo(60, false)
	if lipgloss.Height(logo) != 3 || !strings.Contains(stripANSI(logo), "▄▀▀▀▀") {
		t.Fatalf("unexpected 3-row block logo:\n%s", logo)
	}
	if got := lipgloss.Width(th.RenderLogo(20, false)); got > 20 {
		t.Fatalf("compact fallback logo width %d exceeded 20", got)
	}
	if got := lipgloss.Width(th.RenderLogoField(52)); got > 52 {
		t.Fatalf("logo field width %d exceeded 52", got)
	}

	row := th.SelectedRow(36,
		RowSeg{Text: "/model ", FG: th.Secondary, Bold: true},
		RowSeg{Text: "Switch model", FG: th.FgBase},
	)
	if got := lipgloss.Width(row); got != 36 {
		t.Fatalf("expected SelectedRow width 36, got %d: %q", got, stripANSI(row))
	}
	danger := th.DangerRow(30, RowSeg{Text: "Delete session", Bold: true})
	if got := lipgloss.Width(danger); got != 30 {
		t.Fatalf("expected DangerRow width 30, got %d", got)
	}
}
