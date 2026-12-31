package styles

import (
	"image/color"
	"os"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/tone"
)

// ThemeInfo describes a user-selectable CLI and TUI theme.
type ThemeInfo struct {
	Name        string
	Label       string
	Description string
	Dark        bool
}

// ThemeCatalog returns all built-in themes in display order (single source of truth).
func ThemeCatalog() []ThemeInfo {
	return []ThemeInfo{
		{Name: "auto", Label: "Auto", Description: "Match terminal light/dark background automatically", Dark: true},
		{Name: "dark", Label: "Dark (Pantera)", Description: "Classic Charmtone Charple accent on Pepper canvas", Dark: true},
		{Name: "light", Label: "Light", Description: "High-legibility Charple accent on Salt canvas", Dark: false},
		{Name: "high-contrast", Label: "High Contrast", Description: "Accessible high-contrast Butter/Julep palette", Dark: true},
		{Name: "ocean", Label: "Ocean", Description: "Malibu blue accent on Pepper canvas", Dark: true},
		{Name: "mint", Label: "Mint", Description: "Guac emerald accent on Pepper canvas", Dark: true},
		{Name: "sunset", Label: "Sunset", Description: "Tang warm coral accent on Pepper canvas", Dark: true},
		{Name: "orchid", Label: "Orchid", Description: "Violet plum accent on Pepper canvas", Dark: true},
		{Name: "mono", Label: "Mono", Description: "Distraction-free neutral monochrome palette", Dark: true},
	}
}

// ThemeNames returns the canonical names of all built-in themes.
func ThemeNames() []string {
	cat := ThemeCatalog()
	out := make([]string, len(cat))
	for i, info := range cat {
		out[i] = info.Name
	}
	return out
}

// IsValidTheme reports whether name matches a built-in theme (case-insensitive).
func IsValidTheme(name string) bool {
	target := strings.ToLower(strings.TrimSpace(name))
	for _, info := range ThemeCatalog() {
		if info.Name == target {
			return true
		}
	}
	return false
}

// accentDarkPalette builds a cohesive dark Charmtone palette around a single accent hue.
func accentDarkPalette(accent, onPrimary color.Color) Palette {
	p := DefaultPalette()
	p.Primary = accent
	p.Secondary = accent
	p.Accent = accent
	p.Focus = accent
	p.Border = accent
	p.OnPrimary = onPrimary
	return p
}

// OceanPalette returns a dark Charmtone palette with a Malibu blue accent.
func OceanPalette() Palette { return accentDarkPalette(tone.Malibu, tone.Pepper) }

// MintPalette returns a dark Charmtone palette with a Guac emerald accent.
func MintPalette() Palette { return accentDarkPalette(tone.Guac, tone.Pepper) }

// SunsetPalette returns a dark Charmtone palette with a Tang warm accent.
func SunsetPalette() Palette { return accentDarkPalette(tone.Tang, tone.Pepper) }

// OrchidPalette returns a dark Charmtone palette with a Violet plum accent.
func OrchidPalette() Palette { return accentDarkPalette(tone.Violet, tone.Pepper) }

// MonoPalette returns a distraction-free neutral monochrome Charmtone palette.
func MonoPalette() Palette {
	return Palette{
		Primary:      tone.Sash,
		Secondary:    tone.Sash,
		Accent:       tone.Sash,
		Focus:        tone.Sash,
		SelectionBg:  tone.Char,
		BgBase:       tone.Pepper,
		BgSurface:    tone.BBQ,
		BgElevated:   tone.Char,
		FgBase:       tone.Salt,
		FgSubtle:     tone.Sash,
		FgMuted:      tone.Smoke,
		FgMostSubtle: tone.Squid,
		OnPrimary:    tone.Pepper,
		Success:      tone.Salt,
		Warning:      tone.Steam,
		Error:        tone.Salt,
		Destructive:  tone.Sash,
		Info:         tone.Smoke,
		Border:       tone.Smoke,
		BorderMuted:  tone.Iron,
		ShellAccent:  tone.Sash,
		DiffAddFg:    tone.Salt,
		DiffAddBase:  tone.Iron,
		DiffDelFg:    tone.Smoke,
		DiffDelBase:  tone.Char,
	}
}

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
		DiffDelFg:    tone.Toast,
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

// ThemeOptions customizes theme resolution from terminal state and flags.
type ThemeOptions struct {
	IsDark *bool // from tea.BackgroundColorMsg when available
	ASCII  bool
	Icons  string // "unicode", "nerd", "ascii"
}

// DetectASCII reports whether the environment requests or needs ASCII fallback
// (COFFIN_ASCII=1, TERM=dumb, or non-UTF-8 locale).
func DetectASCII() bool {
	if v := strings.TrimSpace(os.Getenv("COFFIN_ASCII")); v != "" && v != "0" && strings.ToLower(v) != "false" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return true
	}
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		val := strings.TrimSpace(os.Getenv(key))
		if val == "" {
			continue
		}
		upper := strings.ToUpper(val)
		if upper == "C" || upper == "POSIX" {
			return true
		}
		return !strings.Contains(upper, "UTF-8") && !strings.Contains(upper, "UTF8")
	}
	return false
}

// Resolve selects a theme from mode ("auto", "dark", "light", "high-contrast")
// while respecting NO_COLOR and environment ASCII fallback.
func Resolve(mode string) Theme {
	return ResolveWithOptions(mode, ThemeOptions{
		ASCII: DetectASCII(),
	})
}

// ResolveWithOptions selects a theme using explicit background polarity and
// ASCII/icon preferences.
func ResolveWithOptions(mode string, opts ThemeOptions) Theme {
	ascii := opts.ASCII || strings.EqualFold(strings.TrimSpace(opts.Icons), "ascii")
	icons := strings.ToLower(strings.TrimSpace(opts.Icons))
	if ascii {
		icons = "ascii"
	} else if icons == "" {
		icons = "unicode"
	}
	var th Theme
	if os.Getenv("NO_COLOR") != "" {
		th = buildThemeWithOpts(NoColorPalette(), "no-color", true, ascii, icons)
		return th
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		th = buildThemeWithOpts(LightPalette(), "light", false, ascii, icons)
	case "high-contrast":
		th = buildThemeWithOpts(HighContrastPalette(), "high-contrast", false, ascii, icons)
	case "ocean":
		th = buildThemeWithOpts(OceanPalette(), "ocean", false, ascii, icons)
	case "mint":
		th = buildThemeWithOpts(MintPalette(), "mint", false, ascii, icons)
	case "sunset":
		th = buildThemeWithOpts(SunsetPalette(), "sunset", false, ascii, icons)
	case "orchid":
		th = buildThemeWithOpts(OrchidPalette(), "orchid", false, ascii, icons)
	case "mono":
		th = buildThemeWithOpts(MonoPalette(), "mono", false, ascii, icons)
	case "dark":
		th = buildThemeWithOpts(DefaultPalette(), "dark", false, ascii, icons)
	default:
		isDark := DetectDarkBackground()
		if opts.IsDark != nil {
			isDark = *opts.IsDark
		}
		if isDark {
			th = buildThemeWithOpts(DefaultPalette(), "dark", false, ascii, icons)
		} else {
			th = buildThemeWithOpts(LightPalette(), "light", false, ascii, icons)
		}
	}
	return th
}
