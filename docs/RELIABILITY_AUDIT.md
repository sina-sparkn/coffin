# Coffin — Reliability & Production Hardening Audit

**Date:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`  
**Scope:** Complete verification of `main.go`, `AGENTS.md`, `internal/acp/`, `internal/agents/`, `internal/store/`, `internal/styles/`, `internal/tui/`, and `tests/`.

---

## 1. Confirmed Defects & Root Causes

### P1 — Critical

| # | Area | Location | Confirmed Defect & Root Cause | Fix |
| --- | --- | --- | --- | --- |
| 1 | **Shell block identity race** | `internal/tui/sessions.go`, `internal/tui/app.go`, `internal/tui/conversation.go` | `runShellCmd` addresses its destination block using a mutable slice index (`idx := len(s.blocks)`). Running `/clear` (or mutating `s.blocks`) while a command runs allows the old completion message to overwrite an unrelated new block at the same index. | Assign monotonic unique `id uint64` to every `block` (`s.nextBlockID`). Pass `blockID` in `runShellCmd`/`shellDoneMsg`, verify `sessionID`, `blockID`, `b.kind == blockShell`, and clear `shellCancel` only when `s.shellRunID == msg.runID`. |
| 2 | **History persistence consistency** | `internal/store/db.go` | `History.Append()` appends to `h.items` *before* creating the directory, opening, writing, and closing the file. If persistence fails and the user retries the same text, dedup matches the in-memory item and skips disk write forever. Also lacks mutex protection, short-write check, and malformed-line error reporting. | Protect `History` with `sync.Mutex`. Persist to disk (verifying `n == len(payload)` and `f.Close()`) *before* mutating `h.items`. Record malformed JSONL line errors in `LoadHistory()` (preserving valid entries). |
| 3 | **Ignored DB errors in TUI** | `internal/tui/navigation.go`, `internal/tui/sessions.go`, `internal/store/db.go` | Six mutations discard errors (`_ = m.db.RenameSession(...)`, `_ = m.db.DeleteSession(...)`, `_ = m.db.TouchSession(...)`), displaying success notices even when SQLite fails and mutating in-memory session state anyway. `reloadSessionsList()` also drops `SearchSessions` errors silently, and `SearchSessions` discards `json.Unmarshal` errors on `meta_json`. | Propagate all DB mutation/query errors, keep in-memory state unchanged on failure, show success notices only after DB success, surface error notices on failure, and validate `meta_json` decoding. |
| 4 | **Non-portable shell tests & Windows process tree cleanup** | `internal/tui/shell_test.go`, `internal/tui/shell_windows.go` | Shell tests invoke Unix-only `head`, `tr`, `/dev/zero`, and `sleep`. `shell_windows.go` calls `cmd.Process.Kill()`, which can orphan child processes launched under `cmd /C`. | Replace external Unix tools with a pure-Go self-invoked helper mode in `shell_test.go` using `os.Executable()`. Implement Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) in `shell_windows.go` so descendant processes terminate reliably. |
| 5 | **ACP incoming request concurrency & shutdown verification** | `internal/acp/client.go` | Incoming non-update requests use a bounded semaphore (`maxConcurrentRequests = 16`), which prevents unbounded goroutines, but needs stress coverage for blocked full-capacity queues, client cancellation, shutdown with pending requests, agent crash mid-request, repeated init/stop cycles, and concurrent permissions. | Verify and harden `routeMessage` and shutdown cleanup (ensuring `reqSem` slots always release on cancellation/exit and responses are never lost). Add comprehensive concurrency tests. |

### P2 — Important

| # | Area | Location | Confirmed Defect & Root Cause | Fix |
| --- | --- | --- | --- | --- |
| 6 | **Logging diagnostic accuracy & side effects** | `internal/acp/lifecycle.go`, `main.go`, `internal/tui/app.go` | `CheckLogWritable()` probes `os.CreateTemp(dir, ...)` even when `COFFIN_LOG` points to an existing read-only file, falsely reporting `"writable"`. It also calls `os.MkdirAll(dir, 0o700)` even when diagnosing a nonexistent directory. | Non-destructively open an existing configured log file (`O_WRONLY|O_APPEND`) and reject directories. When the target directory does not exist yet, check the nearest existing ancestor without creating directories. Expand `coffin doctor` with Go runtime version, TTY status, terminal dimensions, color caps, state dir accessibility, and DB migration health. |
| 7 | **Database migration transaction safety** | `internal/store/db.go` | `migrateSessions` runs `PRAGMA table_info` and `ALTER TABLE` outside a transaction. There is no `CheckHealth()` check to verify migrated schema readiness for `coffin doctor`. | Wrap schema setup and `migrateSessions` in a SQLite transaction (`Begin`/`Commit` with deferred `Rollback`). Add `DB.CheckHealth()`. Test fresh, legacy, re-open, failed, corrupt, read-only, and concurrent DB scenarios. |
| 8 | **Bounded file read & permission error coverage** | `internal/acp/fs_terminal.go` | `readBounded` already uses `io.LimitReader(f, limit+1)` on the open fd; needs explicit regression tests for changing/growing files, permission-denied files, and special/directory errors while preserving root confinement. | Verify and add targeted tests for growing files, permission errors, and symlink confinement. |
| 9 | **TUI layout regression gaps** | `internal/tui/layout_stress_test.go` | Existing stress tests do not cover Command Palette, empty states, loading states, error states, and dynamic resize while typing across `80×24`, `100×30`, `120×40`, and `160×50`. | Expand `layout_stress_test.go` with strict width and height assertions for every state and overlay plus resize-while-typing checks. |

---

## 2. Ignored Error Review (`_ = ...`)

Every remaining ignored error in non-test code was audited:

- **Safe to ignore**:
  - Cleanup `Close()` / `Remove()` on error rollback paths (`stdin.Close`, `stdout.Close`, `stderr.Close`, `tmp.Close`, `os.Remove(tmpName)`, `conn.Close`, `rows.Close`, `f.Close` after write error).
  - Best-effort `syscall.Kill` / `cmd.Process.Kill` during teardown.
  - Best-effort `io.Copy(c.stderrBuf, stderr)` drain goroutine.
  - Best-effort wire logging `fmt.Fprintf(c.logFile, ...)`.
  - Best-effort `s.client.Cancel()` notification on `esc`.
  - `filepath.WalkDir` callback skips unreadable entries intentionally.
- **Must propagate (fixed in this pass)**:
  - All `m.db.RenameSession`, `m.db.DeleteSession`, `m.db.TouchSession`, `m.db.SearchSessions` calls in `internal/tui/`.
  - `json.Unmarshal` of `meta_json` in `internal/store/db.go`.
  - `History.Append` / `LoadHistory` malformed lines and short writes in `internal/store/db.go`.
  - `c.reply` write errors? Handled best-effort on closed pipes; logged if `writeJSON` fails during shutdown.

---

## 3. Existing Fixes Preserved

The following prior improvements remain intact and are built upon rather than reverted:
- `ResolveWithinRoot` symlink & dangling-symlink confinement (`internal/acp/prompt.go`).
- Atomic `writeTextFile` preserving file permissions (`internal/acp/fs_terminal.go`).
- Atomic terminal slot reservation under `termMu` (`internal/acp/fs_terminal.go`).
- 30s ACP handshake timeout and safe PGID `SIGKILL` cancellation (`internal/acp/client.go`, `proc_unix.go`).
- Bounded `reqSem` incoming request concurrency limit (`internal/acp/client.go`).
- Bounded cancellable shell execution with timeout and status badges (`internal/tui/shell.go`).
- Non-empty migration error propagation in `store.Open()` (`internal/store/db.go`).
