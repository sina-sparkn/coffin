# Coffin

**Universal ACP AI agent shell for your terminal.**

Coffin is a fast, cohesive Go terminal environment built on the Charm v2 stack (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`, `glamour/v2`, `charm.land/tone`) for running, switching, and managing AI coding agents that speak the **Agent Client Protocol (ACP v1)** over stdio JSON-RPC 2.0.

---

## Features

- **Universal ACP v1 client**: Connect to any of **22 bundled agents** (including Antigravity, Claude Code, Codex CLI, Gemini CLI, OpenCode, Cursor, Copilot, Goose, Kimi, Kiro, OpenHands, Mistral Vibe, and more) or launch any custom ACP command via `coffin acp <command...>`.
- **Charm-inspired TUI**: Rounded Gum-style cards, semantic Charmtone Pantera palette, pill badges, horizontal wordmark gradient, inline animated loading bar, CIELAB-blended diffs, and Markdown rendering via Glamour v2.
- **Multi-session tabs**: Run multiple agents side by side, jump with `alt+1..9` or `ctrl+[`/`ctrl+]`, and watch tab status dots (busy, waiting for permission, exited).
- **Command Palette (`ctrl+k`)**: Fuzzy-searchable action launcher for sessions, panels, tool expansion, thoughts, copy, export, diagnostics, and help.
- **Agent Store Launcher**: Ready agents floated to the top, `ctrl+f` installed-only filter, selected agent detail card with description and install hints for missing tools, and `alt+r` quick resume of the last session.
- **Session Browser (`ctrl+r`)**: Live search across title/agent/directory, inline rename (`F2`), two-step confirmed delete (`ctrl+x` / `Delete`), archive filter (`ctrl+a`), and automatic session titling from the first prompt.
- **Structured Tool Cards & Permissions**: Expandable/collapsible tool cards (`ctrl+o`) with semantic status borders, unified diffs, and trust-critical permission dialogs showing working directory, deterministic sorted inputs, consequence notes for `allow_always` / `reject_always`, and `500ms` type-ahead protection.
- **Interactive Shell (`!cmd` / `$cmd`)**: Bounded output buffer (`256 KiB`), context cancellation (`esc`), `2m` default timeout, monotonic block IDs (immune to `/clear` or tab switches), Unix process-group teardown, and Windows Job Objects.
- **Context & Files**: Left collapsible file & directory finder (`ctrl+b`, `tab`/`shift+tab`) with Nerd Font icons, fuzzy `@file` embedding (up to `2 MiB`), slash command completion (`/cmd`), mouse wheel scrolling, and a right info sidebar (`ctrl+d`) with plan checklist, mode, token meter, cost, and active terminals.
- **Productivity & Diagnostics**: `/copy` (OSC 52 clipboard), `/export [path]` (Markdown export confined to the project root), `/doctor` in-app modal, and `coffin doctor` CLI check.

---

## Requirements

- **Go** `1.27+` (matches `go.mod`)
- A terminal with 256-color/truecolor support (Nerd Font recommended for file icons in the left files panel)
- At least one ACP-compatible agent CLI on `PATH` (run `coffin agents` or `coffin doctor` to inspect)

---

## Build & Install

```bash
go build -o coffin .
```

Optional: install to your `GOPATH/bin`:

```bash
go install .
```

Cross-platform builds:

```bash
GOOS=linux GOARCH=amd64 go build -o coffin-linux-amd64 .
GOOS=darwin GOARCH=arm64 go build -o coffin-darwin-arm64 .
GOOS=windows GOARCH=amd64 go build -o coffin-windows-amd64.exe .
```

---

## Usage

```bash
# Open the Agent Store launcher in the current directory
coffin

# Open in a specific project directory
coffin /path/to/project

# Launch a bundled agent directly by short name, identity, or name
coffin --agent claude
coffin -a agy

# Launch any custom ACP command (all args after binary pass through)
coffin acp my-agent --stdio

# List bundled ACP agents and PATH availability
coffin agents

# List saved SQLite sessions
coffin sessions

# Diagnose runtime, terminal, TTY, log writability, DB schema, and agents
coffin doctor

# Replay session/update events from a Coffin or Toad wire log
coffin replay /path/to/session.log
```

> In the launcher, prefix a query with `:` (e.g. `:opencode acp`) to launch a custom ACP command directly.

---

## Keybindings

| Key | Action |
| --- | --- |
| `ctrl+k` | Open Command Palette |
| `f1` / `ctrl+g` | Toggle shortcut help overlay |
| `ctrl+n` | Open Agent Store to start a new session |
| `ctrl+r` | Open Session Browser (search, rename, delete, archive, resume) |
| `alt+r` | Resume last session (from launcher) |
| `ctrl+f` | Toggle installed-only filter (in launcher) |
| `ctrl+b` | Toggle left files panel (auto-collapses below 100 cols) |
| `tab` / `shift+tab` | Switch focus to/from files panel |
| `ctrl+d` | Toggle right info sidebar (session, mode, context bar, plan, terminals) |
| `ctrl+y` | Open Changes Panel (diff, copy, revert ACP file writes) |
| `ctrl+f` | Search in conversation (chat) / toggle uninstalled agents (launcher) |
| `alt+e` / `alt+d` | Edit / drop last queued prompt (while agent works) |
| `ctrl+o` | Expand / collapse tool cards (completed collapse to 1 line; failures auto-expand) |
| `ctrl+[` / `ctrl+]` | Previous / next session tab |
| `alt+1..9` | Jump to session tab `1..9` |
| `ctrl+w` | Delete word (or close tab when input is empty) |
| `enter` | Send prompt / launch agent / open dir or attach `@file` |
| `shift/alt+enter` / `ctrl+j` | Insert newline in prompt |
| `↑` / `↓` | Navigate lists or recall prompt history |
| `pgup` / `pgdn` / `home` / `end` | Scroll conversation (also mouse wheel) |
| `esc` | Cancel active shell command, connecting handshake, or turn; close overlay |
| `ctrl+c` | Stop agents and quit |

### Permission Dialog Keys

| Key | Action |
| --- | --- |
| `↑`/`k`, `↓`/`j` | Move selection |
| `enter` | Confirm highlighted choice (after `500ms` type-ahead grace period) |
| `pgup` / `pgdn` | Scroll diff output (and `ctrl+u`/`ctrl+d`) |
| `f` | Toggle full-screen diff view |
| `a` / `A` | Allow once / Allow always (if offered by agent) |
| `r` / `R` | Reject once / Reject always (if offered by agent) |
| `esc` | Cancel request |

---

## Slash Commands & Prefixes

| Input | Description |
| --- | --- |
| `@file` | Fuzzy-pick and embed project files (strictly confined to session root) |
| `!cmd` / `$cmd` | Run a local shell command in the session's working directory |
| `/help` | Show keybindings and commands |
| `/palette` | Open Command Palette |
| `/new` | Open Agent Store |
| `/sessions` | Open Session Browser |
| `/search <query>` | Search saved local SQLite transcripts across sessions |
| `/changes` | Open Changes Panel (ACP file writes only; copy/revert) |
| `/find` | Search within active conversation (`all`, `prompts`, `errors`, `tools`) |
| `/queue [clear]` | Inspect or clear queued prompts |
| `/rename <title>` | Rename the active session |
| `/mode [id]` | List or switch agent modes (when exposed by the agent) |
| `/tools` | Toggle expanded tool cards |
| `/thoughts` | Toggle agent reasoning blocks |
| `/copy` | Copy the last assistant reply to the clipboard (OSC 52) |
| `/export [path]` | Export the conversation to Markdown (confined to project root) |
| `/doctor` | Open in-app environment diagnostics |
| `/clear` | Clear local conversation view |
| `/close` | Close current session tab |
| `/quit` | Exit Coffin |

Agent-advertised slash commands received via ACP `available_commands_update` also appear automatically in the `/` popup.

---

## Storage, Logging & Security

- **State directory**: `$XDG_STATE_HOME/coffin` (defaults to `~/.local/state/coffin`).
- **Session database**: `coffin.db` (SQLite, WAL mode, single connection, transactional migrations). Stores session metadata **and** local conversation transcripts (`messages` table) for `/search` and instant history display on resume. Full agent-side context restoration still depends on the agent advertising ACP `loadSession`.
- **Config file**: `$XDG_CONFIG_HOME/coffin/config.json` (defaults to `~/.config/coffin/config.json`) supporting `default_agent`, `theme` (`auto`, `dark`, `light`, `high-contrast`; respects `NO_COLOR` and `COLORFGBG`), `sidebar_open`, `notifications` (`bell`, `desktop`), and `keybindings` overrides.
- **Prompt & shell history**: Stored per project as JSONL under `history/<sanitized>-<sha256-8>/` with cross-process OS advisory locking (`flock` / `LockFileEx`), atomic one-time migration from legacy unhashed directories (never overwriting unreadable files and recovering if the destination disappears), idempotent entry IDs to prevent duplicates on uncertain close errors, and in-memory updates only after persistence succeeds.
- **Wire logs**: Written to `$XDG_STATE_HOME/coffin/logs/` with `0700`/`0600` permissions. Override path with `COFFIN_LOG=/path/to/file.log`, or disable logging with `COFFIN_LOG=off`.
- **Project-root confinement**: `fs/read_text_file` (`4 MiB` bounded read on the open descriptor), `fs/write_text_file` (atomic temp-file + rename preserving permissions), `@file` embedding (`2 MiB` cap), chat-mode `@file` attachment from the files panel, and `/export` all pass through `acp.ResolveWithinRoot`, rejecting `../` traversal, outside absolute paths, and escaping or dangling symlinks.
- **Process & request bounds**: `30s` ACP handshake timeout, max `16` concurrent managed terminals with atomic slot reservation, max `16` concurrent incoming non-update RPC requests (returning `-32001` non-blockingly when saturated while keeping `session/update` strictly ordered inline), safe PGID teardown on Unix, and Job Objects on Windows.

---

## Development & Testing

```bash
# Recommended check script (runs go vet and go test -race, excluding inspires/)
./tests/run.sh
```

> Note: `inspires/` contains gitignored reference repositories (including non-Go fixtures under `inspires/terminal-icons/`), so `./tests/run.sh` explicitly runs `. ./internal/... ./tests/...`.

---

## Documentation

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — Package layout and invariants
- [docs/DESIGN_SYSTEM.md](docs/DESIGN_SYSTEM.md) — Charmtone tokens, spacing, components, and responsive rules
- [docs/PRODUCT_AUDIT.md](docs/PRODUCT_AUDIT.md) — Initial product & technical audit
- [docs/RELIABILITY_AUDIT.md](docs/RELIABILITY_AUDIT.md) — Deep reliability audit and ignored-error review
- [docs/IMPLEMENTATION_ROADMAP.md](docs/IMPLEMENTATION_ROADMAP.md) — Transformation phases and status
- [docs/IMPLEMENTATION_REPORT.md](docs/IMPLEMENTATION_REPORT.md) — Hardening changes and verification report
- [docs/CHANGELOG.md](docs/CHANGELOG.md) — Version history

---

## Architecture Overview

```text
main.go                     Cobra CLI (coffin, acp, agents, sessions, doctor, replay)
internal/acp/               ACP v1 JSON-RPC 2.0 client, lifecycle, bounded FS/terminals, replay
internal/agents/            22-agent catalog and PATH discovery/filtering
internal/store/             SQLite session metadata (WAL + transactional migrations) & JSONL history
internal/styles/            Charmtone Pantera tokens, theme, Gum-inspired Lipgloss components
internal/tui/               Bubble Tea v2 shell (launcher, chat, dir finder, overlays, shell runner)
tests/                      CLI smoke tests and vet/race runner
```
