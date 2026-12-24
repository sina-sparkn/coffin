# Coffin — Architecture

Coffin follows the Elm architecture via Bubble Tea v2 with clear boundaries between protocol handling, agent discovery, persistence, design tokens, and presentation.

## Package Map

```text
main.go                     Cobra CLI (default TUI, acp, agents, sessions, doctor, replay)
internal/
  acp/
    protocol.go             ACP v1 JSON-RPC 2.0 wire types
    events.go               Event enum, ParseSessionUpdate, ReplayLog
    lifecycle.go            Process groups, safe PGID teardown, cappedBuffer, log handling
    fs_terminal.go          Root-confined fs/* (4 MiB read cap, atomic writes), managed terminals (16 cap)
    prompt.go               @path extraction, ResolveWithinRoot, 2 MiB ContentBlock embedding
    client.go               Client transport, handshake timeout, request correlation, tool merging
  agents/
    catalog.go              22 bundled ACP agents, Find, Custom
    discovery.go            PATH binary resolution (DiscoverAll) and Filter (ready-first, installed-only)
  store/
    db.go                   SQLite sessions (WAL, single conn, archive/search/rename/delete/latest)
                            + collision-resistant JSONL prompt/shell history
  styles/
    tokens.go               Spacing scale, Unicode glyphs, semantic Charmtone Palette
    styles.go               Theme, Bubble Tea widget styles, gradient, anim frame, header, diff
    components.go           Card, Panel, Badge, KeyHint, SectionHeader, EmptyState, Toast,
                            StatusDot, ProgressBar, ConfirmPills, FormatCount
  tui/
    types.go                Model, session, messages, slash commands, palette actions
    app.go                  New, Init, Update (window, mouse wheel, events), View, layout math, doctor
    navigation.go           Key routing for launcher, chat, dir finder, palette, sessions, permissions
    sessions.go             Session lifecycle, ACP event reduction, auto-title, /copy, /export, completions
    launcher.go             Agent Store view with installed filter, detail card, install hints, resume last
    chat.go                 Conversation screen, empty state, sidebar with context meter, completion popups
    conversation.go         Message/thought/shell/error blocks, expandable ToolCards, Markdown export
    overlays.go             Permission dialog, Session Browser, Command Palette, Diagnostics, Help
    dirfinder.go            Collapsible file & directory browser
    icons.go                Generated devblackops Nerd Font glyph table
tests/
  smoke_test.go             CLI smoke tests (help, agents, sessions, doctor, unknown agent, replay)
  run.sh                    go vet + go test -race excluding inspires/
```

## Key Invariants

- **Strict project-root confinement**: `fs/read_text_file`, `fs/write_text_file`, `@file` embedding, `@file` attaching from `dirFinder` in chat mode, and `/export` all pass through `acp.ResolveWithinRoot`, rejecting traversal (`../`), outside absolute paths, and escaping/dangling symlinks.
- **Reliable ACP lifecycle**: Handshake enforces a 30s timeout and stops the subprocess on failure. `killProcessGroup` cancels `SIGKILL` escalation when `procDone` closes, preventing recycled-PGID kills. Incoming non-update requests are bounded by a 16-slot non-blocking semaphore (`reqSem`) while keeping `session/update` ordered inline. `Stop()` cancels pending calls and unblocks `SendPrompt`.
- **Safe shell execution**: Interactive `!cmd`/`$cmd` commands run with a cancellable context, 2m timeout, 256 KiB bounded output buffer, universal monotonic block IDs (every block created via `appendBlock()`, `toolIndex` keyed by block ID, `clearBlocks()` never resets `nextBlockID`), Unix process-group teardown, and Windows Job Objects assigned while `CREATE_SUSPENDED` before `ResumeThread`.
- **Consistent persistence**: SQLite schema creation and migrations execute inside a transaction with `DB.CheckHealth()`. All TUI DB mutations propagate errors and leave state untouched on failure. `History` uses cross-process advisory file locking (`flock` on Unix, `LockFileEx` on Windows), atomically migrates/merges legacy unhashed files into hashed directories without overwriting unreadable files or deleting legacy data, recovers if the destination disappears, updates in-memory state only after disk write & close succeed, and reconciles uncertain `Close()` failures via entry IDs to prevent duplicates.
- **Single source of truth for rendering**: All layout widths, borders, gradients, truncation, and colors flow through Lipgloss v2 and Charmtone tokens (`internal/styles/`).
- **Backward-compatible storage**: SQLite migrations add the `archived` column if missing; `LoadHistory` hashes directory keys to eliminate collisions while reading legacy directories if present.
