# Coffin — Consolidated Audit & Hardening Summary

**Updated:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`

This document consolidates the previous overlapping audits (`PRODUCT_AUDIT.md`, `RELIABILITY_AUDIT.md`, `FINAL_RELIABILITY_AUDIT.md`, `IMPLEMENTATION_ROADMAP.md`, and `IMPLEMENTATION_REPORT.md`) and removes stale claims.

---

## 1. Live ACP Wire Verification (`agy acp` 1.6.4)

Captured directly against `agy acp`:

- **`initialize`**: advertises `protocolVersion: 1`, `loadSession: true` (and `load_session`), `sessionCapabilities: {resume, close, load, list, additionalDirectories, fork}` (and `session_capabilities`), `promptCapabilities: {image, audio, embeddedContext}`, `mcpCapabilities: {http}`, and `auth: {logout}`.
- **`session/new`**: returns `sessionId`, `models`, `modes`, and `configOptions` (`model`, `thought_level`, `mode`). Does **not** include `availableCommands` in the `session/new` response body for `agy acp` 1.6.4.
- **Notifications**: immediately emits `session/update` with `available_commands_update` (34 slash commands on this host) and `usage_update` (`used: 0`, `size: 1048576`).
- **`session/list`**: accepts `{"cwd": "..."}` (and optional `cursor`) and returns `{"sessions": [{"sessionId", "cwd", "title", "updatedAt"}]}` (and optional `nextCursor`).
- **Other agents**: `codex` and `amp` appear as available in `coffin agents` only because `npx` is on `PATH`; no other bundled agent binary is installed locally on this host.

---

## 2. Hardening & Fixes Completed

### Slash Commands & Resume
- Parses both camelCase and snake_case `sessionCapabilities` (`list`, `resume`, `load`, `close`, `fork`) and `loadSession`.
- Consumes `availableCommands` from `session/new`, `session/load`, `session/resume`, and `available_commands_update`, including updates arriving before `EventReady` (both orderings tested).
- Added built-in `/resume`:
  - Uses paginated `session/list` filtered by `cwd` when advertised.
  - Restores via `session/resume` (displaying local transcript because `session/resume` does not replay history) or `session/load` according to advertised capabilities.
  - Otherwise lists Coffin's saved sessions for the active agent and states clearly what cannot be restored.
  - Never sends `/resume` to the agent as prompt text.
- Completion popup resets selection to index `0` on every query change, ranks exact > prefix > substring across built-in and agent commands together, shows colliding built-in + agent entries labeled by source, and supports `/agent:<cmd>` to run the agent's version.
- Unknown `/commands` are no longer sent silently; Coffin opens a confirmation offering **Send as text** or **Cancel**.
- Pressing Enter while connecting queues the prompt (drained on `EventReady`); pressing Enter after exit keeps the prompt text in the composer.
- Replaced the monolithic command switch with a single registry (`internal/tui/commands.go`) driving Help, Command Palette, `/` popup, and dispatch.

### Safety & Reliability
- **`terminal/create` policy**: defaults to `ask`, displaying the exact command and resolved `cwd` with choices for `Allow once`, `Allow for session`, `Allow always (save to config)`, and `Reject`.
- **Process-group teardown**: `killProcessGroup` (`internal/acp/proc_unix.go`) and `killShellProcessGroup` (`internal/tui/shell_unix.go`) synchronously wait up to the grace window and escalate to `SIGKILL` before returning, killing agents and child processes that ignore `SIGTERM`.
- **Safe revert in `/changes`**: checks current disk content against `fc.newContent` and refuses to overwrite or delete files modified after the agent's write.
- **Local transcript privacy**: SQLite DB and `-wal`/`-shm` sidecars are enforced to `0600` permissions; `save_transcripts` config switch (default `true`) disables persistence when `false`; `/transcripts delete [all]` removes saved transcripts.
- **Existing invariants preserved**: root-confined `fs/*`, `@file`, and `/export` (`ResolveWithinRoot`); `4 MiB` bounded `fs/read_text_file`; atomic `fs/write_text_file`; `30s` ACP handshake timeout; max `16` concurrent terminals and incoming non-update RPC requests; monotonic conversation block IDs; cross-process locked JSONL history with atomic legacy migration and idempotent entry IDs; transactional SQLite migrations and `DB.CheckHealth()`; non-destructive `CheckLogWritable()`.

### Visual Polish & Maintainability
- Single brand accent (`tone.Charple`) across dark and light themes; semantic colors reserved strictly for state; dark `FgMuted` raised for WCAG AA contrast (`>= 4.5:1`); `NO_COLOR` color leaks fixed in prompt icons, pending icons, plan active text, `CoffinAnimFrame`, and `ProgressBar`.
- Unified list modal component (`renderListModal`) shared across Sessions, Command Palette, Model/Mode/Resume/Unknown-command pickers, and Transcript Search with consistent keys, scrolling, empty/loading/error states, and no nested boxes.
- Completion popup overlays the bottom of the center pane with zero layout jump and renders 4 aligned columns (`name`, `argument hint`, `description`, `source`), match highlighting, and `N/M` counter.
- `footerLeft` no longer repeats model name; empty chat card no longer repeats `cwd` or `model`; footer shows at most 3 hints for the current state.
- `gofmt` enforced in `tests/run.sh`; `navigation.go` and `sessions.go` split into `commands.go`, `navigation.go`, `modal_keys.go`, `sessions.go`, and `submit.go`.

---

## 3. Known Limitations

- **Native Windows execution**: Windows Job Object creation/termination and `LockFileEx` tests are cross-compiled on Linux; native Windows test execution is not available on this host.
- **Other ACP agents**: Only `agy` (`1.6.4`) is installed locally.
- **Module-root `go test ./...`**: Excluded via `./tests/run.sh` because gitignored `inspires/terminal-icons/tests/TestItems/foo.go` is a non-Go fixture.
- **Nerd Font icons**: File-type icons in `internal/tui/icons.go` assume a Nerd Font terminal.
