# Changelog

## 0.2.0 — Product Transformation

### Added
- **Design System (`internal/styles/`)**: Centralized semantic Charmtone tokens (`tokens.go`) and reusable Gum-inspired Lipgloss components (`components.go`: `Card`, `Panel`, `Badge`, `KeyHint`, `SectionHeader`, `EmptyState`, `Toast`, `StatusDot`, `ProgressBar`, `ConfirmPills`, `FormatCount`). Eliminated hardcoded diff hex literals.
- **Command Palette (`ctrl+k`)**: Fuzzy-searchable action palette unifying navigation, session switching, tools/thoughts toggles, copy, export, diagnostics, and help.
- **Upgraded Session Browser (`ctrl+r`)**: Live search/filter across title, agent, and directory; inline rename (`F2`); two-step confirmed delete (`ctrl+x` / `Delete`); archive toggle (`ctrl+a`); prompt count and directory preview.
- **Redesigned Launcher**: Ready agents floated to the top, `ctrl+f` installed-only filter, selected agent detail card with description and install hint for missing agents, and `alt+r` quick resume of the last session.
- **Conversation & Tool UX**: Welcoming empty state card showing advertised ACP capabilities, structured ToolCards with semantic status borders and `ctrl+o` expand/collapse toggle, context usage progress bar in sidebar, dynamic multiline composer height (3–6 lines), and mouse wheel scrolling.
- **Productivity Features**: Automatic session titling from first prompt, `/copy` (OSC 52 clipboard via Bubble Tea v2), `/export [path]` (Markdown export confined to project root), `/doctor` in-app diagnostics modal, and `coffin doctor` CLI command.
- **Agent Discovery (`internal/agents/discovery.go`)**: `ResolveBinary`, `DiscoverAll`, and `Filter`.
- **SQLite Extensions (`internal/store/db.go`)**: Forward-compatible `archived` column migration, `SearchSessions`, `ArchiveSession`, `DeleteSession`, `LatestSession`, `Ping`.
- **Documentation**: `docs/PRODUCT_AUDIT.md`, `docs/IMPLEMENTATION_ROADMAP.md`, `docs/ARCHITECTURE.md`, `docs/DESIGN_SYSTEM.md`, `docs/CHANGELOG.md`.

### Fixed & Hardened
- Capped `fs/read_text_file` at 4 MiB to prevent unbounded reads / RPC line overflow.
- Made `fs/write_text_file` atomic (temp file in target directory + rename) while preserving file permissions.
- Added 30s ACP handshake timeout and automatic subprocess cleanup on handshake failure or `esc` during `stateConnecting`.
- Fixed PGID reuse race in `killProcessGroup` by cancelling `SIGKILL` escalation once the process exits.
- Capped concurrent managed terminals at 16 and captured signal termination status.
- Added `COFFIN_LOG=off` option to disable raw wire logging.
- Fixed `dirFinder` `@file` attachment confinement against active session `s.cwd` rather than switched `m.cwd`.
- Fixed discarded auto-clear timers on transient notices.
- Fixed deterministic key ordering in permission dialogs, added active `cwd`, and added consequence hints for `allow_always` / `reject_always`.
- Fixed `store.LoadHistory` directory-key collisions using a short SHA-256 suffix with legacy fallback read.
- Fixed Windows argument quoting in `commandLine`.
- Split Unix/Windows subprocess group and signal helpers into `proc_unix.go` and `proc_windows.go` so Windows cross-compilation succeeds.
- Ensured `EventExit` is always attempted non-blockingly even after `Stop()` closes `stopCh` (caught by `TestHandshakeTimeoutStopsSubprocess`).
- Split oversized `internal/acp/client.go` and `internal/tui/app.go` into cohesive, testable files.
