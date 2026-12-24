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
}
