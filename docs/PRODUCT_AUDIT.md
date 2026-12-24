# Coffin — Technical & Product Audit

**Date:** 2026-12-24  
**Scope:** Complete inspection of `main.go`, `AGENTS.md`, `go.mod`, `internal/acp/`, `internal/agents/`, `internal/store/`, `internal/styles/`, `internal/tui/`, `tests/`, `.githooks/`, and reference patterns under `inspires/`.

---

## 1. Existing Architecture & Functionality

Coffin is a Go terminal shell built on the Charm v2 stack (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`, `glamour/v2`, `charm.land/tone`), `cobra`, and `modernc.org/sqlite`.

| Package | Files | Lines | Responsibility |
| --- | --- | ---: | --- |
| `main` | `main.go` | 177 | Cobra CLI (`coffin`, `acp`, `agents`, `sessions`, `replay`) |
| `internal/acp` | `protocol.go`, `client.go`, `prompt.go` | 1,445 | JSON-RPC 2.0 stdio ACP v1 client, `@path` embedding, root-confined `fs/*`, managed `terminal/*`, log replay |
| `internal/agents` | `catalog.go` | 272 | 22 bundled ACP agents, `Find`, `Custom`, `PATH` availability check |
| `internal/store` | `db.go` | 215 | SQLite session metadata table + per-project JSONL prompt/shell history |
| `internal/styles` | `styles.go` | 462 | Charmtone Pantera tokens, Gum-style boxes/badges, Crush gradient & spinner frame, diff renderer |
| `internal/tui` | `app.go`, `conversation.go`, `dirfinder.go`, `icons.go`, `overlays.go` | 3,062 | Single Bubble Tea v2 model, launcher, multi-tab chat, dir/file finder, Nerd Font icons, overlays |
| `tests` | `smoke_test.go`, `run.sh` | 121 | CLI smoke tests and vet/race test runner |

### Baseline test & vet results

- `go vet . ./internal/... ./tests/...` — **PASS**
- `go test -race . ./internal/... ./tests/...` — **PASS** (19 unit tests + 5 CLI smoke subtests)
- `go test ./...` — **FAIL** due to empty non-Go fixture `inspires/terminal-icons/tests/TestItems/foo.go` inside the module directory. (`tests/run.sh` intentionally excludes `inspires/`.)

---

## 2. Reference Patterns (`inspires/`)

- **From Crush (`inspires/crush`)**: Charmtone Pantera color tokens, horizontal Dolly→Charple wordmark gradient, `╱╱╱` diagonal header bar, 15-cell scrambled-rune animated loading bar, CIELAB-blended diff tints, single-connection SQLite WAL configuration.
- **From Toad (`inspires/toad`)**: ACP v1 JSON-RPC 2.0 wire contract (`initialize`, `session/new`, `session/load`, `session/prompt`, `session/cancel`, `session/set_mode`, `session/update`, `session/request_permission`, `fs/*`, `terminal/*`), bundled 22-agent catalog metadata, SQLite session table columns, `[agent]`/`[client]` wire log format.
- **From Terminal Icons (`inspires/terminal-icons`)**: Generated devblackops Nerd Font glyph table in `internal/tui/icons.go`.

Note: Coffin currently mirrors Crush's header/spinner closely. The redesign should preserve the Charm ecosystem DNA while establishing a clearer, more coherent Coffin identity.

---

## 3. Confirmed Defects & Bugs

### High Priority
1. **Unbounded `fs/read_text_file` (`internal/acp/client.go`)** — Unlike `BuildPrompt` (which caps embedded files at 2 MiB), `readTextFile` calls `os.ReadFile` with no size limit. An agent reading a large binary/log file can spike memory or exceed the 10 MiB JSON-RPC line limit.
2. **Active session `cwd` mismatch with `@file` completion (`internal/tui/app.go`)** — Switching directories in `dirFinder` updates `m.cwd` and re-indexes `m.files`, but open sessions retain their original `s.cwd`. In chat mode, selecting a file from `dirFinder` or `@file` attaches a path relative to `m.cwd`, while `s.client.SendPrompt` resolves `@path` against `s.cwd`. Attachments silently fail to embed or embed the wrong file.
3. **No handshake timeout & uncancelable `stateConnecting` (`internal/acp/client.go`, `internal/tui/app.go`)** — If an agent hangs before replying to `initialize` or `session/new`, the session stays stuck in `stateConnecting` forever. Pressing `esc` only cancels `stateBusy`, not `stateConnecting`. If `session/new` returns an error, the subprocess is left running until the user manually closes the tab.
4. **PGID reuse race in `killProcessGroup` (`internal/acp/client.go`)** — `time.AfterFunc(1500*time.Millisecond, ...)` unconditionally sends `SIGKILL` to `-pid` even after `cmd.Wait()` has reaped the process, risking killing an unrelated process group if the OS recycles the PID quickly.
5. **Discarded auto-clear timer for notices (`internal/tui/app.go`)** — Multiple handlers assign `m.notice = ...` directly instead of returning `m.setNotice(...)`, leaving transient notices stuck on screen until another action overwrites them.

### Medium Priority
6. **Non-atomic `fs/write_text_file` (`internal/acp/client.go`)** — Writes directly with `os.WriteFile`, risking partial/truncated files if interrupted.
7. **Missing `session/load` / `sessions` persistence capabilities (`internal/store/db.go`, `internal/tui/app.go`)** — Sessions cannot be deleted, searched, filtered, or renamed in the sessions overlay. New sessions all default to the agent's short name (e.g. `"claude"`), making multiple saved sessions indistinguishable.
8. **Composer height mismatch on multiline input (`internal/tui/app.go`)** — `chatHeight()` hardcodes composer height as 5 lines regardless of multiline input growth or terminal dimensions.
9. **No mouse support (`internal/tui/app.go`)** — `View()` does not enable mouse mode (`tea.MouseModeCellMotion`), preventing mouse-wheel scrolling of long conversations or clicking tabs/list items.
10. **Session context not updated from `promptDoneMsg` / cancellation (`internal/tui/app.go`)** — `SendPrompt` runs with `context.Background()` instead of a cancellable per-turn context; `ctrl+w` behavior isn't obvious; no `/export` or `/copy`.
11. **Hardcoded diff tint hex colors (`internal/styles/styles.go`)** — `#629657` and `#a45c59` are inline literals instead of centralized semantic tokens.
12. **`store.LoadHistory` path collision (`internal/store/db.go`)** — Replacing `/`, `\`, `:` with `-` maps distinct paths (e.g. `/a/b-c` and `/a-b/c`) to the same history file.
13. **Terminal exit status & signal reporting (`internal/acp/client.go`)** — `managedTerminal.signal` is never populated on signal termination.
14. **Windows custom command quoting (`main.go`)** — `commandLine` joins multiple args on Windows without quoting args containing spaces or quotes.
15. **Unbounded terminal count (`internal/acp/client.go`)** — Agents can spawn unlimited concurrent managed terminals without a cap.

### Low Priority
16. **Unused/unnecessary `glamour` rebuilds (`internal/tui/app.go`)** — `newMarkdownRenderer` is reconstructed on every resize/toggle even when `chatWidth()` is unchanged.
17. **Generated `icons.go` relies on Nerd Font glyphs** — Works well in Nerd Font terminals; terminals without Nerd Fonts render tofu glyphs unless fallback is considered (noted as future option, not broken on Nerd Font setups).
18. **Log files never rotate and record raw payloads (`internal/acp/client.go`)** — File permissions are properly `0o600`, which is good, but raw prompts, file contents, and tool outputs can accumulate indefinitely on disk.

---

## 4. UX Weaknesses

1. **First-launch experience lacks context** — The Agent Store shows 22 rows with only a dot and name; unselected rows hide command and all rows hide descriptions and install hints for missing agents. There is no "Installed only" toggle and no "Resume last session" shortcut on the launcher.
2. **Fresh chat session has an empty void** — Instead of a welcoming empty state with quick tips, capabilities, and sample prompts, the user only sees `"Connecting…"` and `"Ready • session …"`.
3. **Tool calls are flat and non-interactive** — Diffs and outputs are always expanded and truncated at 1,200 runes with no expand/collapse toggle (`ctrl+o` / toggle), no structured card framing, and no clear summary badge for status/kind/location count.
4. **Permission dialogs lack operational clarity** — Working directory is not displayed; consequences of `allow_always` vs `allow_once` are not clearly conveyed; non-diff `RawInput` keys iterate in nondeterministic Go map order!
5. **No unified Command Palette** — Users must memorize `ctrl+n`, `ctrl+r`, `ctrl+b`, `ctrl+d`, `ctrl+g`, and slash commands. A fuzzy Command Palette (`ctrl+k` / `ctrl+p`) unifies navigation, actions, session switching, and agent switching in 1–2 keystrokes.
6. **Session browser lacks productivity controls** — No live search/filter, no agent or project badges, no prompt count, no inline rename, no confirmed delete, no last-activity relative timestamps.
7. **Narrow terminal ergonomics (80×24)** — Defaulting `dirs.open = true` consumes 20 columns on an 80-col terminal, leaving only ~57 cols for the launcher or chat. At 80×24 the file finder should default to closed (easily toggled with `ctrl+b` or `tab`) so the primary workspace breathes.
8. **Missing copy & export workflows** — No easy way to export a conversation to Markdown (`/export`) or copy the latest assistant reply / tool output (`/copy`).
9. **No CLI diagnostics (`coffin doctor`)** — Users have no single command to inspect installed agents, SQLite DB health, log directory, terminal/color environment, and config paths.

---

## 5. Security Audit

| Area | Status | Notes |
| --- | --- | --- |
| `fs/read_text_file` traversal & symlinks | Strong | `ResolveWithinRoot` rejects `../`, outside abs paths, and escaping/dangling symlinks. |
| `fs/read_text_file` size limit | **Weak (fix)** | Unbounded `os.ReadFile`; must enforce cap (e.g. 4 MiB). |
| `fs/write_text_file` atomicity | **Moderate (fix)** | Direct `os.WriteFile`; switch to atomic temp-file + rename in same dir. |
| `@file` embedding | Strong | `BuildPrompt` uses `ResolveWithinRoot` and 2 MiB cap, skips dirs and invalid files. |
| `dirFinder` vs active session root | **Moderate (fix)** | Index and relative path display must track active session `s.cwd` in chat mode. |
| `terminal/create` execution | Strong | Uses `exec.CommandContext(ctx, cmd, args...)` directly (no shell), root-confines `cwd`, caps output buffer. Add concurrent terminal cap + clean shutdown. |
| Subprocess cleanup | **Moderate (fix)** | PGID `SIGKILL` timer race; stop timer on exit & terminate child tree cleanly on handshake error. |
| Wire logging | Acceptable / Improve | Uses `0o700` dir and `0o600` file, but records full raw payloads without rotation or redaction toggle (`COFFIN_LOG=off` support helpful). |
| SQLite safety | Strong | Parameterized queries everywhere, WAL + `busy_timeout=5000`, `SetMaxOpenConns(1)`, `0o700` dir. |
| `coffin acp <cmd>` quoting | Moderate | Proper POSIX quoting on Unix; improve Windows quoting. |

---

## 6. Architectural Problems

1. **Oversized `internal/tui/app.go` (1,937 lines)** — Mixes state definitions, Bubble Tea update routing, key handlers for 4 modes/overlays, ACP event reduction, shell command execution, file indexing, responsive layout math, and rendering of launcher/chat/sidebar/popups.
2. **Oversized `internal/acp/client.go` (1,051 lines)** — Mixes transport, handshake/lifecycle, event parsing, tool-call merging, root-confined FS operations, managed terminal processes, and log replay.
3. **Inline styling & missing component primitives** — Badges, cards, empty states, status bars, permission dialogs, and command palette should live in cohesive reusable modules under `internal/styles/` and `internal/tui/`.
4. **No centralized session service / metadata** — SQLite operations lack delete, search, project filtering, archive flag, and message/prompt preview helpers; auto-titling from the first user prompt is missing.
5. **No agent discovery/capability metadata layer** — `internal/agents` only checks `exec.LookPath`; adding binary path resolution, cached availability, filter helpers, and recommendation/install info makes the launcher and `doctor` command fast and accurate.

---

## 7. Prioritized Recommendations

1. **P0 (Correctness & Security)**: Cap `fs/read_text_file`, atomic `fs/write_text_file`, handshake timeout & cleanup on error, fix PGID `SIGKILL` timer race, fix `setNotice` discarded commands, fix `dirFinder` vs `s.cwd` mismatch, sort `RawInput` keys deterministically in permission dialogs, fix `store.LoadHistory` hashing, cap managed terminals.
2. **P1 (Design System & UX)**: Centralize semantic tokens & reusable components (`Card`, `Badge`, `EmptyState`, `StatusBar`, `Toast`, `ToolCard`), redesign Launcher (installed filter, description, install hint, Resume Last), redesign Conversation (empty state, structured tool cards with expand/collapse, clear message hierarchy, crisp code/diff presentation), redesign Permission Dialog (cwd, risk hints, deterministic inputs, clear action pills), add responsive defaults for `80×24`..`160×50`, enable mouse wheel scrolling.
3. **P2 (Productivity & Architecture)**: Add fuzzy Command Palette (`ctrl+k`), upgrade Session Browser (search, rename, delete with confirm, archive, project/agent tags), auto-title sessions from first prompt, add `/export` (Markdown), `/copy` (clipboard via OSC 52 / platform clipboard), `/tools` toggle expand/collapse, `coffin doctor` diagnostics CLI, and refactor `internal/acp/` and `internal/tui/` along clean package/file boundaries.
4. **P3 (Verification & Docs)**: Add comprehensive unit, integration, TUI resize (`80×24`, `100×30`, `120×40`, `160×50`), and reliability tests (crash, malformed JSON-RPC, timeout, cancellation, shutdown, DB failure). Keep `docs/` aligned with reality and verify cross-platform builds.
