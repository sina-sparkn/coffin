# Changelog

## 1.0.0 — Productivity, Themes & Visual Polish

### Added
- **Scrollable permission diff**: Added `pgup`/`pgdn` (and `ctrl+u`/`ctrl+d`) scrolling, `f` full-screen toggle, line range indicator (`lines X–Y of Z`), and `+N −M` summary counts in permission dialogs.
- **Prompt queue**: Type and submit prompts while the agent is busy; queued bar displays above the composer with `alt+e` edit, `alt+d` drop, `/queue clear`, and automatic dispatch on clean turn completion.
- **Attention signals**: Terminal bell (`\a`) and native Bubble Tea v2 desktop notifications (`tea.SendNotification`) when a background tab finishes or any session asks for permission (configurable in `config.json`).
- **Saved local transcripts**: Added SQLite `messages` table (`SaveMessage`, `LoadMessages`, `SearchMessages`), automatic transcript restore on resume, and `/search <query>` modal across all saved sessions.
- **Changes panel (`ctrl+y` / `/changes`)**: Tracks pre-write snapshots from ACP `fs/write_text_file` (`EventFileWrite`), lists touched files with `+N −M`, previews unified diffs, copies diffs (`c`), and reverts with confirmation (`r`, confined to project root; shell edits excluded).
- **Search in conversation (`ctrl+f` / `/find`)**: Live inline search with `all`, `prompts`, `errors`, and `tools` filter cycling (`tab`) and jump navigation (`enter` / `shift+enter`).
- **Config file (`internal/config/`)**: JSON config at `$XDG_CONFIG_HOME/coffin/config.json` for `default_agent`, `theme`, `sidebar_open`, `notifications`, and `keybindings`.
- **Light, high-contrast & `NO_COLOR` themes**: Added `Light()`, `HighContrast()`, `COLORFGBG` auto-detection, and full `NO_COLOR` support in `internal/styles/themes.go`.

### Changed (Visual Cleanup)
- **Header**: Stops repeating directory, branch, mode, and context percentage when the info sidebar is open.
- **Footer**: Simplified from 7 hints to 3 (`<contextual>`, `^k cmds`, `^g help`).
- **Launcher**: Floats installed agents first and collapses missing agents under `▸ Not installed (N) · ^f toggle`.
- **Tabs**: Distinct unread marker (`•`) separate from busy (`·`), asking (`?`), and exited (`×`), with overflow indicators (`‹ N more` / `N more ›`).
- **Tool cards**: Collapse completed calls to one line and auto-expand failed calls (`ctrl+o` still expands globally).

## 1.0.0-rc1 — Final Reliability Pass

### Fixed
- **Windows Job Object suspended launch**: `internal/tui/shell_windows.go` now creates the Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) *before* launching `cmd.exe` with `CREATE_SUSPENDED`, assigns the suspended process to the job, and only then calls `ResumeThread` — eliminating the race where fast child processes could escape cancellation.
- **Legacy history migration & idempotent writes**: `LoadHistory()` atomically migrates and deterministically merges legacy unhashed history into the new hashed path (writing a `.legacy-migrated` marker and leaving the legacy file untouched), aborts without overwriting unreadable destination or legacy files, and automatically recovers if the destination file disappears while the marker still exists. `History.Append()` attaches an optional unique entry `id` and reconciles uncertain `Write`-succeeded/`Close`-failed attempts before retrying so duplicates are prevented. Cross-process history access is serialized via advisory OS file locking (`flock` on Unix, `LockFileEx` on Windows).
- **Windows wait & exit-code error propagation**: `internal/tui/shell_windows.go` now propagates `WaitForSingleObject` and `GetExitCodeProcess` failures instead of swallowing them.
- **Strengthened Windows Job Object test**: `internal/tui/shell_windows_test.go` verifies exact child PID termination via `OpenProcess`/`GetExitCodeProcess`, non-zero exit codes, invalid-cwd startup failure, and concurrent cancellations.
- **Universal conversation block identity**: Routed all remaining direct `s.blocks = append(...)` calls through `s.appendBlock()`, switched `s.toolIndex` to `map[string]uint64` (block IDs rather than slice indexes), and added `s.clearBlocks()` preserving `nextBlockID` so IDs are never reused after `/clear`.

## 0.2.1 — Reliability & Production Hardening

### Fixed
- **Shell block identity**: Replaced mutable `blockIdx` targeting with stable monotonic block IDs (`uint64`) validated alongside `sessionID`, `blockShell` kind, and `shellRunID` so `/clear`, tab switches, and out-of-order completions can never overwrite unrelated blocks.
- **History consistency & concurrency**: `History.Append()` now persists (with short-write and close checks) *before* updating in-memory `h.items`, protected by `sync.Mutex`, so failed writes remain retryable. `LoadHistory()` reports malformed JSONL lines while preserving valid entries.
- **Database error propagation**: Removed silent ignores on `RenameSession`, `DeleteSession`, `TouchSession`, `SearchSessions`, and `meta_json` decoding; UI preserves state and displays error notices when DB operations fail.
- **Transactional SQLite migrations**: Wrapped schema creation and `migrateSessions` in a transaction and added `DB.CheckHealth()`.
- **Non-destructive log diagnostics**: `CheckLogWritable()` now checks existing files with `O_WRONLY|O_APPEND`, rejects directories, and checks nearest existing ancestor without creating missing directories. Expanded `coffin doctor` with Go runtime version, state dir perms, TTY status, and DB schema health.
- **Windows process tree cleanup**: Implemented Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) in `internal/tui/shell_windows.go` with zero new dependencies.
- **Portable shell & expanded tests**: Replaced Unix-only shell test commands with a pure-Go `TestMain` helper mode; added `db_errors_test.go`, history retry/concurrency/corrupt-DB tests, `TestRepeatedInitAndShutdown`, and overlay/state/resize-while-typing layout stress tests.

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
