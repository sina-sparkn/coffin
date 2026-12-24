package styles

import (
	"image/color"

	"charm.land/tone"
)

// Spacing scale (terminal display cells).
const (
	SpaceNone = 0
	SpaceXS   = 1
	SpaceSM   = 2
	SpaceMD   = 3
)

// Glyphs shared across Coffin's UI (safe Unicode, no raw ANSI hacks).
const (
	BrandMark    = "◆"
	ToolPending  = "●"
	ToolSuccess  = "✓"
	ToolError    = "×"
	HeaderDiag   = "╱"
	BorderThick  = "▌"
	BorderThin   = "│"
	SectionRule  = "─"
	TodoDone     = "✓"
	TodoPending  = "•"
	TodoProgress = "→"
	Pointer      = "▸"
	DotReady     = "●"
	DotMissing   = "·"
	DotBusy      = "◐"
	DotAsk       = "?"
	DotExit      = "×"
)

// Semantic color tokens grounded strictly in Charmtone.
type Palette struct {
	Primary      color.Color
	Secondary    color.Color
	Accent       color.Color
	Focus        color.Color
	SelectionBg  color.Color
	BgBase       color.Color
	BgSurface    color.Color
	BgElevated   color.Color
	FgBase       color.Color
	FgSubtle     color.Color
	FgMuted      color.Color
	FgMostSubtle color.Color
	OnPrimary    color.Color
	Success      color.Color
	Warning      color.Color
	Error        color.Color
	Destructive  color.Color
	Info         color.Color
	Border       color.Color
	BorderMuted  color.Color
	ShellAccent  color.Color
	DiffAddFg    color.Color
	DiffAddBase  color.Color
	DiffDelFg    color.Color
	DiffDelBase  color.Color
}

// DefaultPalette returns Coffin's semantic Charmtone Pantera palette.
func DefaultPalette() Palette {
	return Palette{
		Primary:      tone.Charple,
		Secondary:    tone.Dolly,
		Accent:       tone.Bok,
		Focus:        tone.Charple,
		SelectionBg:  tone.Char,
		BgBase:       tone.Pepper,
		BgSurface:    tone.BBQ,
		BgElevated:   tone.Char,
		FgBase:       tone.Sash,
		FgSubtle:     tone.Smoke,
		FgMuted:      tone.Squid,
		FgMostSubtle: tone.Oyster,
		OnPrimary:    tone.Butter,
		Success:      tone.Julep,
		Warning:      tone.Mustard,
		Error:        tone.Sriracha,
		Destructive:  tone.Coral,
		Info:         tone.Malibu,
		Border:       tone.Charple,
		BorderMuted:  tone.Iron,
		ShellAccent:  tone.Hazy,
		DiffAddFg:    tone.Gator,
		DiffAddBase:  tone.Pickle,
		DiffDelFg:    tone.Steak,
		DiffDelBase:  tone.Pom,
	}
}
