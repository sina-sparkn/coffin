package styles

import (
	"testing"
)

func TestThemeResolutionAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLORFGBG", "0;15")
	if got := Resolve("auto"); got.Name != "light" {
		t.Fatalf("expected light theme for COLORFGBG=0;15, got %q", got.Name)
	}
	t.Setenv("COLORFGBG", "15;0")
	if got := Resolve("auto"); got.Name != "dark" {
		t.Fatalf("expected dark theme for COLORFGBG=15;0, got %q", got.Name)
	}
	if got := Resolve("high-contrast"); got.Name != "high-contrast" {
		t.Fatalf("expected high-contrast theme, got %q", got.Name)
	}
	t.Setenv("NO_COLOR", "1")
	nc := Resolve("dark")
	if !nc.NoColor || nc.Name != "no-color" {
		t.Fatalf("expected no-color theme when NO_COLOR set, got %+v", nc)
	}
	// Gradient must not panic in no-color mode.
	if got := nc.Gradient("COFFIN"); got == "" {
		t.Fatal("expected non-empty gradient output in no-color mode")
	}

	// Every catalog theme resolves, validates, keeps a single accent, and honors contrast.
	t.Setenv("NO_COLOR", "")
	for _, info := range ThemeCatalog() {
		if !IsValidTheme(info.Name) {
			t.Errorf("expected IsValidTheme(%q)=true", info.Name)
		}
		th := Resolve(info.Name)
		if info.Name != "auto" && th.Name != info.Name {
			t.Errorf("Resolve(%q) returned name %q", info.Name, th.Name)
		}
		if info.Name != "high-contrast" && (th.Palette.Secondary != th.Palette.Primary || th.Palette.Accent != th.Palette.Primary || th.Palette.Focus != th.Palette.Primary) {
			t.Errorf("theme %q violates single-accent rule", info.Name)
		}
		if cr := contrastRatio(th.Palette.FgMuted, th.Palette.BgBase); cr < 4.5 {
			t.Errorf("theme %q FgMuted/BgBase contrast %.2f < 4.5", info.Name, cr)
		}
	}
	if IsValidTheme("neon-rainbow") {
		t.Fatal("expected unknown theme rejected")
	}
}
