# Coffin — Final Reliability Audit (v1.0 Readiness)

**Date:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`

---

## Confirmed Issues Reproduced Against Current Code

### 1. P1 — Windows Job Object Assignment Race
- **Location:** `internal/tui/shell_windows.go` (`attachShellHandle`), `internal/tui/shell.go`
- **Root cause:** `attachShellHandle(cmd)` creates the Job Object and assigns the process *after* `exec.Cmd.Start()` returns. A fast shell (`cmd /C ...`) can spawn descendant processes in the window between process start and `AssignProcessToJobObject`, allowing those children to escape the job and survive cancellation.
- **Reproduction:** Launch a shell that immediately spawns a child under high CPU load and cancel immediately after `Start()`.
- **Severity:** Critical (orphan processes on Windows).
- **Solution:** On Windows, create the Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) *before* launching the process. Spawn via Win32 `CreateProcessW` with `CREATE_SUSPENDED`, assign the suspended process handle to the Job Object, then call `ResumeThread` (terminating and closing all handles on any partial failure). Redirect stdout/stderr via inheritable pipes copied into `shellBuffer`.
- **Regression test:** `internal/tui/shell_windows_test.go` (`//go:build windows`) — parent+child cancellation, concurrent executions, startup failure cleanup, normal completion. (Cross-compiled on Linux; native Windows runtime execution noted as environment limit.)

### 2. P1 — Legacy History Silent Data Loss After First Append
- **Location:** `internal/store/db.go` (`LoadHistory`, `History.Append`)
- **Root cause:** When the new hashed history file does not exist yet, `LoadHistory` reads entries from the legacy unhashed path while leaving `h.path` set to the new hashed path. The first `Append()` creates the new hashed file containing *only* the new entry. On restart, `os.Stat(newPath)` succeeds so the legacy file is never read again, making all prior history disappear.
- **Reproduction:** Write entries to legacy `<state>/history/<legacy>/prompt.jsonl` → `LoadHistory` → `Append("new")` → `LoadHistory` again. Only `"new"` remains.
- **Severity:** Critical (user data loss).
- **Solution:** Implement deterministic, idempotent, atomic legacy-to-hashed migration in `LoadHistory()` (preserving legacy file intact on disk). Merge legacy + new entries deterministically without duplicates, write atomically via temp file + `Sync()` + `Close()` + `os.Rename()`, and record `<newPath>.legacy-migrated` so future loads skip re-migration. If migration fails, keep legacy entries visible in memory and record `h.lastErr` so migration retries safely.
- **Regression tests:** `internal/store/db_extra_test.go` (`TestLegacyHistoryMigrationAndMerge`, empty/missing/malformed legacy files, retry after failure, restart idempotency, concurrent access).

### 3. P2 — Inconsistent Conversation Block Identity
- **Location:** `internal/tui/app.go:163`, `internal/tui/sessions.go` (11 direct `s.blocks = append(...)` sites + `s.toolIndex` slice-index map)
- **Root cause:** Only shell blocks and `EventReady` used `s.appendBlock()`. Twelve other creation sites appended `&block{...}` directly with `id == 0`, and `s.toolIndex` stored mutable slice indexes instead of block IDs.
- **Reproduction:** Inspect any ACP-created message/tool/error block; `b.id == 0`.
- **Severity:** High (invariant violation).
- **Solution:** Route every single block creation through `s.appendBlock()`. Change `s.toolIndex` from `map[string]int` to `map[string]uint64` and update tool calls via `s.findBlockByID()`. Route `/clear` through `s.clearBlocks()` without resetting `s.nextBlockID`.
- **Regression tests:** `TestUniversalBlockIdentityInvariant` in `internal/tui/shell_test.go` verifying every block type (including ACP events and tool updates) receives a unique non-zero ID that survives updates and is never reused after `/clear`.

### 4. P2 — Uncertain History Write/Close Duplicate Risk
- **Location:** `internal/store/db.go` (`History.Append`)
- **Root cause:** If `f.Write(payload)` succeeds on disk but `f.Close()` returns an error, `Append()` returns the error without updating `h.items`. Retrying the same entry blindly appends a duplicate line to the JSONL file.
- **Reproduction:** Simulate `Write` returning `len(payload), nil` followed by `Close()` returning an error, then retry `Append(text)`.
- **Severity:** High (history corruption/duplicates).
- **Solution:** Attach a unique entry `id` to newly written JSONL entries (backward compatible with legacy `{"text","at"}` lines). Track `uncertainID`/`uncertainText` when `Write` succeeds and `Close()` fails. On retry, check whether the file already contains `uncertainID`; if found, reconcile in-memory state and return `nil` without writing a duplicate.
- **Regression test:** `TestHistoryCloseFailureRetryNoDuplicate` in `internal/store/db_extra_test.go`.

---

## Verified Existing Fixes (No Regressions Found)
- Root confinement & dangling symlink rejection (`internal/acp/prompt.go`).
- Bounded file reads via `io.LimitReader` on open descriptor (`internal/acp/fs_terminal.go`).
- Atomic `writeTextFile` preserving file permissions (`internal/acp/fs_terminal.go`).
- Atomic terminal slot reservation (`internal/acp/fs_terminal.go`).
- Bounded incoming RPC request semaphore (`internal/acp/client.go`).
- Transactional SQLite schema creation/migration + `CheckHealth()` (`internal/store/db.go`).
- Non-destructive `CheckLogWritable()` + expanded `coffin doctor` (`internal/acp/lifecycle.go`, `main.go`).
- TUI database error propagation (`internal/tui/navigation.go`, `internal/tui/sessions.go`).
