package styles

import (
	"image/color"
	"math"
	"strings"
	"testing"
)

func relLum(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	ch := func(v uint32) float64 {
		x := float64(v) / 65535.0
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
}

func contrastRatio(a, b color.Color) float64 {
	l1, l2 := relLum(a), relLum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPhase3PaletteContrastAndNoColor(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    Palette
	}{
		{"dark", DefaultPalette()},
		{"light", LightPalette()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			crMuted := contrastRatio(tc.p.FgMuted, tc.p.BgBase)
			crMutedSurf := contrastRatio(tc.p.FgMuted, tc.p.BgSurface)
			crMostSubtle := contrastRatio(tc.p.FgMostSubtle, tc.p.BgBase)
			t.Logf("%s: FgMuted/BgBase=%.2f FgMuted/BgSurface=%.2f FgMostSubtle/BgBase=%.2f", tc.name, crMuted, crMutedSurf, crMostSubtle)
			if crMuted < 4.5 {
				t.Errorf("%s FgMuted/BgBase contrast %.2f < 4.5", tc.name, crMuted)
			}
			if crMutedSurf < 4.0 {
				t.Errorf("%s FgMuted/BgSurface contrast %.2f < 4.0", tc.name, crMutedSurf)
			}
			// Diff text must always stay readable on its blended background tint.
			th := buildTheme(tc.p, tc.name, false)
			if crAdd := contrastRatio(th.DiffAddFg, th.DiffAddBg); crAdd < 4.5 {
				t.Errorf("%s DiffAddFg/DiffAddBg contrast %.2f < 4.5", tc.name, crAdd)
			}
			if crDel := contrastRatio(th.DiffDelFg, th.DiffDelBg); crDel < 4.5 {
				t.Errorf("%s DiffDelFg/DiffDelBg contrast %.2f < 4.5", tc.name, crDel)
			}
			// Single brand accent color across Primary/Secondary/Accent/Focus.
			if tc.p.Secondary != tc.p.Primary || tc.p.Accent != tc.p.Primary || tc.p.Focus != tc.p.Primary {
				t.Errorf("%s expected single accent color: primary=%v secondary=%v accent=%v focus=%v",
					tc.name, tc.p.Primary, tc.p.Secondary, tc.p.Accent, tc.p.Focus)
			}
		})
	}

	t.Run("no_color_strips_color_codes", func(t *testing.T) {
		t.Setenv("NO_COLOR", "1")
		th := Resolve("auto")
		if !th.NoColor {
			t.Fatal("expected NoColor=true when NO_COLOR=1")
		}
		samples := []string{
			th.PromptNormalIcon.Render(),
			th.PromptNormalDots.Render(),
			th.PromptShellIcon.Render(),
			th.IconPending.Render("●"),
			th.PlanActive.Render("plan"),
			th.Gradient("Coffin"),
			th.CoffinAnimFrame(4, "2s"),
			th.ProgressBar(50, 100, 10),
		}
		for i, s := range samples {
			if strings.Contains(s, "\x1b[38;") || strings.Contains(s, "\x1b[48;") {
				t.Errorf("sample %d leaked truecolor/256 ANSI sequence in NO_COLOR mode: %q", i, s)
			}
		}
	})

	t.Run("no_surface_bg_holes_in_containers", func(t *testing.T) {
		th := Default()
		card := th.Card("", "", th.Gradient("Title")+"\n"+th.KeyHint("@file", "desc"), 40, false)
		if strings.Contains(card, "\x1b[48;") {
			t.Errorf("Card should not set container background that child resets punch holes in: %q", card)
		}
		for name, rendered := range map[string]string{
			"DialogBox":  th.DialogBox.Render(th.Muted.Render("body")),
			"HeroCard":   th.HeroCard.Render(th.Muted.Render("body")),
			"UserBlock":  th.UserBlock.Render(th.Key.Render("you")),
			"ShellBlock": th.ShellBlock.Render(th.Subtle.Render("out")),
			"CardNormal": th.CardNormal.Render(th.Muted.Render("agent")),
		} {
			if strings.Contains(rendered, "\x1b[48;") {
				t.Errorf("%s leaked container background ANSI code: %q", name, rendered)
			}
		}
	})
}
