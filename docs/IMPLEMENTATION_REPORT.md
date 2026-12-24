# Coffin — Final Reliability Pass & 1.0 Readiness Report

**Date:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`

---

## 1. Issues Confirmed and Fixed

1. **P1 — Windows Job Object assignment race** ([shell_windows.go](file:///home/sina/Projects/coffin/internal/tui/shell_windows.go), [shell.go](file:///home/sina/Projects/coffin/internal/tui/shell.go), [shell_unix.go](file:///home/sina/Projects/coffin/internal/tui/shell_unix.go))
   - Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) is now created *before* spawning `cmd.exe`.
   - Process is launched suspended (`CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT`) with inheritable stdout/stderr pipe (`StdOutput` + `StdErr`), parent read handle marked non-inheritable.
   - Process handle is assigned to the Job Object *before* `ResumeThread`; partial initialization failures terminate the process and close all handles.
   - Completion drains pipe output and terminates any remaining job members before closing `job` and `pi.Process`.
2. **P1 — Legacy history silent loss on first append** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - `LoadHistory()` performs a one-time atomic migration/merge from the legacy unhashed path into the new hashed path (`writeHistoryAtomic` with temp file + `Sync()` + `Close()` + `os.Rename()`), writing a `.legacy-migrated` marker and leaving the legacy file untouched.
   - Handles empty, missing, and malformed legacy entries without dropping valid entries.
   - Deterministic merge prevents duplicates even when both files exist or migration is repeated.
   - If migration fails, legacy entries remain visible in memory and `h.lastErr` records the failure so retry works cleanly.
3. **P2 — Universal conversation block identity invariant** ([types.go](file:///home/sina/Projects/coffin/internal/tui/types.go), [conversation.go](file:///home/sina/Projects/coffin/internal/tui/conversation.go), [app.go](file:///home/sina/Projects/coffin/internal/tui/app.go), [sessions.go](file:///home/sina/Projects/coffin/internal/tui/sessions.go))
   - Eliminated all 12 remaining direct `s.blocks = append(...)` sites; every block creation now routes through `s.appendBlock()`.
   - Switched `s.toolIndex` from `map[string]int` to `map[string]uint64` (block IDs rather than mutable slice indexes).
   - Added `s.clearBlocks()` preserving `s.nextBlockID` so IDs are never reused after `/clear`.
4. **P2 — Uncertain history write/close duplicate prevention** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - Added backward-compatible optional `id` field on JSONL history entries (`{"id","text","at"}`).
   - Tracks `uncertainID`/`uncertainText` when `Write()` completes bytes but `Close()` returns an error.
   - On retry, checks whether `uncertainID` already landed on disk (`fileContainsEntryID`); if present, reconciles in-memory state and returns `nil` without writing a duplicate.
5. **Cross-platform struct typo caught by compiler**
   - Fixed `syscall.StartupInfo` field name `StdError` → `StdErr` in `internal/tui/shell_windows.go`.

## 2. Issues Investigated (No Regression Found)
- Root confinement & dangling symlink rejection (`internal/acp/prompt.go`).
- Bounded file reads via `io.LimitReader` on open descriptor (`internal/acp/fs_terminal.go`).
- Atomic `writeTextFile` preserving file permissions (`internal/acp/fs_terminal.go`).
- Atomic terminal slot reservation (`internal/acp/fs_terminal.go`).
- Bounded `reqSem` incoming RPC request concurrency (`internal/acp/client.go`).
- Transactional SQLite schema creation/migration + `DB.CheckHealth()` (`internal/store/db.go`).
- Non-destructive `CheckLogWritable()` + expanded `coffin doctor` (`internal/acp/lifecycle.go`, `main.go`).
- TUI database error propagation (`internal/tui/navigation.go`, `internal/tui/sessions.go`).

## 3. New Regression Tests Added
- [internal/store/db_extra_test.go](file:///home/sina/Projects/coffin/internal/store/db_extra_test.go): `TestLegacyHistoryMigrationAndMerge`, `TestHistoryCloseFailureRetryNoDuplicate`.
- [internal/tui/shell_test.go](file:///home/sina/Projects/coffin/internal/tui/shell_test.go): `TestUniversalBlockIdentityInvariant`.
- [internal/tui/shell_windows_test.go](file:///home/sina/Projects/coffin/internal/tui/shell_windows_test.go): `TestWindowsJobObjectCancelsTreeAndNormalCompletion` (`//go:build windows`).

## 4. Verification Status
- `./tests/run.sh` (`go vet . ./internal/... ./tests/...` + `go test -race . ./internal/... ./tests/...`): **PASS** (`internal/tui` `5.706s`; `internal/acp`, `internal/agents`, `internal/store`, `internal/styles`, `tests` all `ok`).
- **Cross-platform builds** (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`, and `GOOS=windows GOARCH=amd64 go test -c ./internal/tui`): **PASS** (`ALL 6 PLATFORM BUILDS + WINDOWS TEST BINARY OK`).

## 5. Blocked by Environment / Known Limitations
- **Native Windows runtime tests**: `TestWindowsJobObjectCancelsTreeAndNormalCompletion` cannot execute natively on this Linux host (cross-compilation verified only). Run `go test -v -race ./internal/tui` on a Windows machine before tagging final `v1.0.0`.
- **Module-root `go test ./...`**: Still fails only due to the empty non-Go fixture `inspires/terminal-icons/tests/TestItems/foo.go` inside the gitignored `inspires/` directory (`./tests/run.sh` excludes it).
- **Local conversation transcript storage**: SQLite stores session metadata only; resuming transcripts depends on agent ACP `loadSession`.
- **Nerd Font dependency**: `internal/tui/icons.go` assumes a Nerd Font terminal.
