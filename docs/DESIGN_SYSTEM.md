# Coffin — Design System

Coffin's terminal UI uses Charm's ecosystem exclusively (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`, `glamour/v2`, `charm.land/tone`) with rounded Gum-inspired geometry and a cohesive Charmtone Pantera palette.

## Semantic Tokens (`internal/styles/tokens.go`)

| Token | Charmtone Source | Usage |
| --- | --- | --- |
| `Primary` / `Focus` | `tone.Charple` | Active borders, focus rings, user message bar, primary pills |
| `Secondary` | `tone.Dolly` | Brand mark, assistant header, spinner gradient endpoint |
| `Accent` | `tone.Bok` | Keyboard shortcut hints, `you` label |
| `BgBase` / `BgSurface` / `BgElevated` | `tone.Pepper` / `tone.BBQ` / `tone.Char` | Base canvas, cards/dialogs, selection/tabs |
| `FgBase` / `FgSubtle` / `FgMuted` / `FgMostSubtle` | `tone.Sash` / `tone.Smoke` / `tone.Squid` / `tone.Oyster` | Primary text, body/diffs, metadata, placeholders |
| `Success` | `tone.Julep` | Ready dots, completed tools, allow action pill |
| `Warning` | `tone.Mustard` | Permission headings, waiting/asking state, notices |
| `Error` / `Destructive` | `tone.Sriracha` / `tone.Coral` | Errors, failed tools, reject/delete pills |
| `Info` | `tone.Malibu` | Active tool cards, info pills, diff hunks |
| `ShellAccent` | `tone.Hazy` | `!cmd` shell composer border and output block |
| `DiffAddFg` / `DiffAddBase` | `tone.Gator` / `tone.Pickle` | CIELAB-blended diff additions |
| `DiffDelFg` / `DiffDelBase` | `tone.Steak` / `tone.Pom` | CIELAB-blended diff deletions |

## Spacing & Geometry

- `SpaceNone = 0`, `SpaceXS = 1`, `SpaceSM = 2`, `SpaceMD = 3`
- Rounded borders (`lipgloss.RoundedBorder()`) for cards, panels, filter boxes, composer, and dialogs.
- Thin/thick left borders (`│`, `▌`) for conversation hierarchy (user messages, thoughts, shell blocks, tool cards).
- No raw ANSI escape sequences and no hand-drawn ASCII boxes.

## Reusable Components (`internal/styles/components.go`)

- `Card`, `Panel`, `Badge`, `KeyHint`, `SectionHeader`, `EmptyState`, `Toast`, `StatusDot`, `ProgressBar`, `ConfirmPills`, `FormatCount`.

## Responsive Rules

| Terminal Size | Behavior |
| --- | --- |
| `80×24` | Files panel defaults closed (toggle with `ctrl+b`/`tab`) so conversation and launcher keep full width. |
| `100×30` | Files panel open by default; selected agent detail card visible on launcher. |
| `120×40` | Files panel + optional right info sidebar (`ctrl+d`) comfortably fit side by side. |
| `160×50` | Generous spacing for diffs, Markdown, sidebar, and sessions overlay. |
