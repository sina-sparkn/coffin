# Coffin — Reliability & Production Hardening Report

**Date:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`

## 1. Confirmed Bugs Fixed

1. **Shell result vs conversation block identity race** ([types.go](file:///home/sina/Projects/coffin/internal/tui/types.go), [conversation.go](file:///home/sina/Projects/coffin/internal/tui/conversation.go), [shell.go](file:///home/sina/Projects/coffin/internal/tui/shell.go), [sessions.go](file:///home/sina/Projects/coffin/internal/tui/sessions.go), [app.go](file:///home/sina/Projects/coffin/internal/tui/app.go))
   - Replaced mutable slice index targeting (`blockIdx int`) with monotonic unique block IDs (`id uint64`, `appendBlock`, `findBlockByID`).
   - `shellDoneMsg` validates `sessionID`, `blockID`, `b.kind == blockShell`, and `b.shellRunID == msg.runID` before mutating a block, and only clears `s.shellCancel` when `s.shellRunID == msg.runID`.
2. **History persistence consistency & concurrency** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - Protected `History` with `sync.Mutex` (`Items()` returns a defensive copy).
   - `Append()` now creates directories, opens, writes, verifies `n == len(payload)` (`io.ErrShortWrite`), and closes *before* appending to `h.items`, so failed writes can be retried cleanly without dedup masking them.
   - `LoadHistory()` tracks malformed JSONL line counts in `h.lastErr` (preserving valid entries) and checks `sc.Err()` and `f.Close()`.
3. **Database error propagation in TUI & store** ([navigation.go](file:///home/sina/Projects/coffin/internal/tui/navigation.go), [sessions.go](file:///home/sina/Projects/coffin/internal/tui/sessions.go), [db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - Removed silent `_ = m.db.RenameSession/DeleteSession/TouchSession` ignores; kept in-memory state unchanged on failure and showed error notices instead of false success notices.
   - `reloadSessionsList()` returns `error` so search/reload failures surface cleanly.
   - `SearchSessions()` now propagates `json.Unmarshal` errors on corrupt `meta_json`.
4. **Cross-platform shell execution & Windows Job Objects** ([shell_windows.go](file:///home/sina/Projects/coffin/internal/tui/shell_windows.go), [shell_unix.go](file:///home/sina/Projects/coffin/internal/tui/shell_unix.go), [shell.go](file:///home/sina/Projects/coffin/internal/tui/shell.go), [shell_test.go](file:///home/sina/Projects/coffin/internal/tui/shell_test.go))
   - Implemented Windows Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` + `TerminateJobObject`) via `syscall.NewLazyDLL("kernel32.dll")` with zero new dependencies.
   - Replaced Unix-only test commands (`head`, `tr`, `/dev/zero`, `sleep`) with a pure-Go self-invoking `TestMain` helper mode (`COFFIN_SHELL_HELPER=flood|sleep|pwd`).
5. **Non-destructive logging diagnostics & expanded `coffin doctor`** ([lifecycle.go](file:///home/sina/Projects/coffin/internal/acp/lifecycle.go), [main.go](file:///home/sina/Projects/coffin/main.go), [app.go](file:///home/sina/Projects/coffin/internal/tui/app.go))
   - `CheckLogWritable()` now checks existing configured files via non-destructive `O_WRONLY|O_APPEND`, rejects directories, and checks nearest existing ancestor directory without creating missing directories.
   - `coffin doctor` reports Go runtime version, OS/arch, state dir permissions, TTY availability (`stdin`/`stdout`), `TERM`/`COLORTERM`/`NO_COLOR`, log writability, DB schema health (`CheckHealth()`), metadata-only session semantics, and installed agents.
6. **Transactional database migrations & health check** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - Wrapped schema creation and `migrateSessions` inside a SQLite transaction (`Begin`/`Commit` with deferred `Rollback`).
   - Added `DB.CheckHealth()` verifying connectivity and presence of required `archived` column.

## 2. Regression Tests Added

- `internal/tui/shell_test.go`: `TestShellCommandOutputCap`, `TestShellCommandWorkingDir`, `TestShellCommandTimeout`, `TestShellCommandCancellation`, `TestShellBlockStatusBadges`, `TestShellResultIdentityAfterClearAndSwitch`.
- `internal/tui/db_errors_test.go`: `TestDatabaseErrorsPropagateInTUI`.
- `internal/store/db_extra_test.go`: Retry-after-failed-append, malformed JSONL warning, `TestHistoryConcurrentAppendAndRead`, `TestCorruptDBAndCheckHealth`.
- `internal/acp/reliability_test.go`: Expanded `TestCheckLogWritable` (non-destructive missing dir + directory target rejection), `TestRepeatedInitAndShutdown` (10 cycles), plus existing `TestIncomingRequestConcurrencyLimit`, `TestShutdownDuringActiveToolRequest`, `TestTerminalConcurrentLimit`, and `TestReadTextFileSizeCap`.
- `internal/tui/layout_stress_test.go`: `TestOverlaysAndStatesFitAllSizes` (empty, loading, error, command palette, doctor at `80×24`..`160×50`) and `TestResizeWhileTypingPreservesInput`.
- `tests/smoke_test.go`: Extended `TestCLISmoke/doctor` assertions (`runtime:`, `tty(in/out)=`, `schema ok`, `metadata only`, `loadSession`).

## 3. Actual Verification Results

- **`./tests/run.sh`** (`go vet . ./internal/... ./tests/...` + `go test -race . ./internal/... ./tests/...`): **PASS**
  - `coffin/internal/acp`: `ok` (`1.319s`)
  - `coffin/internal/agents`: `ok` (cached)
  - `coffin/internal/store`: `ok` (`1.101s`)
  - `coffin/internal/styles`: `ok` (cached)
  - `coffin/internal/tui`: `ok` (`5.417s`)
  - `coffin/tests`: `ok` (`2.668s`)
- **Cross-platform builds**: **PASS** (`linux/amd64`, `darwin/arm64`, `windows/amd64`, plus `GOOS=windows GOARCH=amd64 go test -c ./internal/tui`).
- **Known limitation**: `go test ./...` fails only because `inspires/terminal-icons/tests/TestItems/foo.go` is an empty non-Go fixture inside the module root (`inspires/` is gitignored and intentionally left untouched; `./tests/run.sh` excludes it). Windows runtime execution of Job Objects was verified by cross-compilation only on this Linux host.
