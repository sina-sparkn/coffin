package styles

import (
	"os"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
)

// LightPalette returns a high-legibility light-background Charmtone palette.
// Uses a single brand accent (Charple); semantic hues are reserved strictly for state.
func LightPalette() Palette {
	return Palette{
		Primary:      tone.Charple,
		Secondary:    tone.Charple,
		Accent:       tone.Charple,
		Focus:        tone.Charple,
		SelectionBg:  tone.Steam,
		BgBase:       tone.Salt,
		BgSurface:    tone.Sash,
		BgElevated:   tone.Steam,
		FgBase:       tone.Pepper,
		FgSubtle:     tone.Char,
		FgMuted:      tone.Iron,
		FgMostSubtle: tone.Iron,
		OnPrimary:    tone.Salt,
		Success:      tone.Spinach,
		Warning:      tone.Yam,
		Error:        tone.Chili,
		Destructive:  tone.Chili,
		Info:         tone.Sapphire,
		Border:       tone.Charple,
		BorderMuted:  tone.Squid,
		ShellAccent:  tone.Sapphire,
		DiffAddFg:    tone.Spinach,
		DiffAddBase:  tone.Guac,
		DiffDelFg:    tone.Chili,
		DiffDelBase:  tone.Salmon,
	}
}

// HighContrastPalette returns an accessible high-contrast palette.
func HighContrastPalette() Palette {
	return Palette{
		Primary:      tone.Butter,
		Secondary:    tone.Ice,
		Accent:       tone.Julep,
		Focus:        tone.Butter,
		SelectionBg:  tone.Iron,
		BgBase:       tone.Pepper,
		BgSurface:    tone.Pepper,
		BgElevated:   tone.Char,
		FgBase:       tone.Salt,
		FgSubtle:     tone.Sash,
		FgMuted:      tone.Steam,
		FgMostSubtle: tone.Smoke,
		OnPrimary:    tone.Pepper,
		Success:      tone.Julep,
		Warning:      tone.Butter,
		Error:        tone.Coral,
		Destructive:  tone.Coral,
		Info:         tone.Ice,
		Border:       tone.Salt,
		BorderMuted:  tone.Smoke,
		ShellAccent:  tone.Butter,
		DiffAddFg:    tone.Julep,
		DiffAddBase:  tone.Pickle,
		DiffDelFg:    tone.Coral,
		DiffDelBase:  tone.Pom,
	}
}

// NoColorPalette disables chromatic hues when NO_COLOR is set.
func NoColorPalette() Palette {
	nc := lipgloss.NoColor{}
	return Palette{
		Primary:      nc,
		Secondary:    nc,
		Accent:       nc,
		Focus:        nc,
		SelectionBg:  nc,
		BgBase:       nc,
		BgSurface:    nc,
		BgElevated:   nc,
		FgBase:       nc,
		FgSubtle:     nc,
		FgMuted:      nc,
		FgMostSubtle: nc,
		OnPrimary:    nc,
		Success:      nc,
		Warning:      nc,
		Error:        nc,
		Destructive:  nc,
		Info:         nc,
		Border:       nc,
		BorderMuted:  nc,
		ShellAccent:  nc,
		DiffAddFg:    nc,
		DiffAddBase:  nc,
		DiffDelFg:    nc,
		DiffDelBase:  nc,
	}
}

// Light builds Coffin's light theme.
func Light() Theme { return buildTheme(LightPalette(), "light", false) }

// HighContrast builds Coffin's high-contrast theme.
func HighContrast() Theme { return buildTheme(HighContrastPalette(), "high-contrast", false) }

// DetectDarkBackground infers terminal polarity from COLORFGBG ("fg;bg"),
// defaulting to dark when unset or unknown.
func DetectDarkBackground() bool {
	val := strings.TrimSpace(os.Getenv("COLORFGBG"))
	if val == "" {
		return true
	}
	parts := strings.Split(val, ";")
	bg, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
	if err != nil {
		return true
	}
	// ANSI indices 7 (white/light gray) and 15 (bright white) indicate light terminals.
	return bg != 7 && bg != 15
}

// Resolve selects a theme from mode ("auto", "dark", "light", "high-contrast")
// while respecting NO_COLOR.
func Resolve(mode string) Theme {
	if os.Getenv("NO_COLOR") != "" {
		return buildTheme(NoColorPalette(), "no-color", true)
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		return Light()
	case "high-contrast":
		return HighContrast()
	case "dark":
		return Default()
	default:
		if DetectDarkBackground() {
			return Default()
		}
		return Light()
	}
}
