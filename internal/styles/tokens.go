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

// Glyphs shared across Coffin's UI (narrow-safe Unicode defaults, ASCII fallback).
const (
	BrandMark    = "◆"
	ToolPending  = "◦"
	ToolSuccess  = "✓"
	ToolError    = "×"
	HeaderDiag   = "╱"
	BorderThick  = "▌"
	BorderThin   = "│"
	SectionRule  = "─"
	TodoDone     = "✓"
	TodoPending  = "◦"
	TodoProgress = "▸"
	Pointer      = "▸"
	DotReady     = "◉"
	DotMissing   = "◦"
	DotBusy      = "◐"
	DotAsk       = "?"
	DotExit      = "×"
	Ellipsis     = "…"
	SepDot       = "⋅"
)

// BrailleFrames are the calm 10-frame Braille spinner sequence (~80ms/frame).
var BrailleFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// ASCIISpinnerFrames are the ASCII fallback spinner sequence.
var ASCIISpinnerFrames = []string{"|", "/", "-", "\\"}

// Glyphs holds the active symbol set (Unicode or ASCII fallback).
type Glyphs struct {
	Brand        string
	ToolPending  string
	ToolSuccess  string
	ToolError    string
	BorderThick  string
	BorderThin   string
	SectionRule  string
	TodoDone     string
	TodoPending  string
	TodoProgress string
	Pointer      string
	DotReady     string
	DotMissing   string
	DotAsk       string
	DotExit      string
	Ellipsis     string
	Sep          string
	Spinner      []string
	ScrollThumb  string
	ScrollTrack  string
	BarFull      string
	BarEmpty     string
	ParentDir    string
	DirPrefix    string
	FilePrefix   string
}

// UnicodeGlyphs returns narrow-class Unicode symbols safe across terminals.
func UnicodeGlyphs() Glyphs {
	return Glyphs{
		Brand:        BrandMark,
		ToolPending:  ToolPending,
		ToolSuccess:  ToolSuccess,
		ToolError:    ToolError,
		BorderThick:  BorderThick,
		BorderThin:   BorderThin,
		SectionRule:  SectionRule,
		TodoDone:     TodoDone,
		TodoPending:  TodoPending,
		TodoProgress: TodoProgress,
		Pointer:      Pointer,
		DotReady:     DotReady,
		DotMissing:   DotMissing,
		DotAsk:       DotAsk,
		DotExit:      DotExit,
		Ellipsis:     Ellipsis,
		Sep:          SepDot,
		Spinner:      BrailleFrames,
		ScrollThumb:  "┃",
		ScrollTrack:  "│",
		BarFull:      "█",
		BarEmpty:     "░",
		ParentDir:    "↑",
		DirPrefix:    "▸",
		FilePrefix:   " ",
	}
}

// ASCIIGlyphs returns pure 7-bit ASCII symbols for legacy/dumb/non-UTF-8 terminals.
func ASCIIGlyphs() Glyphs {
	return Glyphs{
		Brand:        "*",
		ToolPending:  "o",
		ToolSuccess:  "+",
		ToolError:    "x",
		BorderThick:  "|",
		BorderThin:   "|",
		SectionRule:  "-",
		TodoDone:     "+",
		TodoPending:  "-",
		TodoProgress: ">",
		Pointer:      ">",
		DotReady:     "*",
		DotMissing:   ".",
		DotAsk:       "?",
		DotExit:      "x",
		Ellipsis:     "...",
		Sep:          "|",
		Spinner:      ASCIISpinnerFrames,
		ScrollThumb:  "#",
		ScrollTrack:  "|",
		BarFull:      "#",
		BarEmpty:     "-",
		ParentDir:    "^",
		DirPrefix:    "+",
		FilePrefix:   " ",
	}
}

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
// Uses a single brand accent (Charple); semantic hues are reserved strictly for state.
func DefaultPalette() Palette {
	return Palette{
		Primary:      tone.Charple,
		Secondary:    tone.Charple,
		Accent:       tone.Charple,
		Focus:        tone.Charple,
		SelectionBg:  tone.Char,
		BgBase:       tone.Pepper,
		BgSurface:    tone.BBQ,
		BgElevated:   tone.Char,
		FgBase:       tone.Salt,
		FgSubtle:     tone.Sash,
		FgMuted:      tone.Smoke,
		FgMostSubtle: tone.Squid,
		OnPrimary:    tone.Butter,
		Success:      tone.Julep,
		Warning:      tone.Mustard,
		Error:        tone.Sriracha,
		Destructive:  tone.Coral,
		Info:         tone.Malibu,
		Border:       tone.Charple,
		BorderMuted:  tone.Iron,
		ShellAccent:  tone.Malibu,
		DiffAddFg:    tone.Bok,
		DiffAddBase:  tone.Pickle,
		DiffDelFg:    tone.Salmon,
		DiffDelBase:  tone.Pom,
	}
}
