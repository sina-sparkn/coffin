# Coffin Project Rules

- **Mandatory UI stack**: Always build and maintain Coffin's terminal UI using Charm's ecosystem:
  - **Bubble Tea** (`charm.land/bubbletea/v2`) for the Elm architecture, alt-screen views, window titles, and key handling.
  - **Lipgloss** (`charm.land/lipgloss/v2`) for all borders, boxes, alignment, gradients, CIELAB blending, truncation widths, and layout composition.
  - **Bubbles** (`charm.land/bubbles/v2`) for `textarea`, `textinput`, `viewport`, and `spinner`.
  - **Glamour** (`charm.land/glamour/v2`) for Markdown rendering.
  - **Charmtone** (`charm.land/tone`) for color tokens (Charmtone Pantera palette, matching `charmbracelet/crush`).
  - **Gum design grammar** (inspired by `charmbracelet/gum`): rounded cards, cohesive pill badges, styled `filter` inputs, `choose`-style list selection with descriptions, `confirm`-style colored action pills, animated `spinner` states, crisp padding, and unmistakable focus rings.
- Never replace these components with raw ANSI escape hacks or hand-drawn ASCII boxes.
- Keep diffs minimal, tests passing with `go test -race ./...`, and `fs/*` + `@file` operations strictly confined to the project root.
