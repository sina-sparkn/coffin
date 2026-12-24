# Coffin — Final Reliability Pass & 1.0 Readiness Report

**Date:** 2026-12-24  
**Go toolchain:** `go version go1.27.5-X:nodwarf5 linux/amd64`

---

## 1. Fixes Implemented (Final 7-Item Checklist)

1. **Prevent migration from overwriting unreadable files** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - `LoadHistory()` aborts migration and refuses to overwrite `path` or write `.legacy-migrated` whenever reading an existing destination file or legacy file fails with a non-`ErrNotExist` error.
2. **Recoverable migration when destination disappears** ([db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - `needMigration := markerErr != nil || errors.Is(curStatErr, os.ErrNotExist)` ensures missing destination files are automatically re-migrated from the intact legacy file even if `.legacy-migrated` already exists.
3. **Cross-process history synchronization** ([lock_unix.go](file:///home/sina/Projects/coffin/internal/store/lock_unix.go), [lock_windows.go](file:///home/sina/Projects/coffin/internal/store/lock_windows.go), [db.go](file:///home/sina/Projects/coffin/internal/store/db.go))
   - Serializes `LoadHistory()` migration/reads and `defaultAppendFile()` appends using a sibling `.lock` file (`syscall.Flock` on Unix, Win32 `LockFileEx`/`UnlockFileEx` on Windows). Zero new dependencies.
   - Only locks on load when either the destination or legacy file exists so unused projects do not create empty state directories.
4. **Strengthened Windows subprocess integration tests** ([shell_windows_test.go](file:///home/sina/Projects/coffin/internal/tui/shell_windows_test.go))
   - Covers normal exit `0`, explicit non-zero exit code (`42`), invalid-cwd startup failure, parent+child PID termination verified via `OpenProcess`/`GetExitCodeProcess` (`STILL_ACTIVE`), and concurrent timeout cancellations.
5. **Windows wait and exit-code error propagation** ([shell_windows.go](file:///home/sina/Projects/coffin/internal/tui/shell_windows.go))
   - Propagates `WaitForSingleObject` errors / non-`WAIT_OBJECT_0` results and `GetExitCodeProcess` errors instead of ignoring them.
6. **Prior reliability fixes preserved**
   - Suspended Windows Job Object creation & assignment before `ResumeThread`.
   - Universal monotonic conversation block IDs (`appendBlock()`, `clearBlocks()`, `toolIndex` keyed by `uint64`).
   - Idempotent history entry IDs reconciling uncertain `Write`-ok/`Close`-err retries.
   - Transactional SQLite migrations, `DB.CheckHealth()`, TUI DB error propagation.
   - Bounded `fs/read_text_file` (`4 MiB`), atomic `fs/write_text_file`, atomic terminal slot limit (`16`), bounded ACP request semaphore (`16`), non-destructive `CheckLogWritable()`.

## 2. Verification Results

- **`./tests/run.sh`** (`go vet . ./internal/... ./tests/...` + `go test -race . ./internal/... ./tests/...`): **PASS**
  - `coffin/internal/acp`: `ok` (cached)
  - `coffin/internal/agents`: `ok` (cached)
  - `coffin/internal/store`: `ok` (`1.112s`, includes `TestHistoryMigrationDoesNotOverwriteUnreadableAndRecoversDeleted` and `TestHistoryCrossProcessLockSerializes`)
  - `coffin/internal/styles`: `ok` (cached)
  - `coffin/internal/tui`: `ok` (`4.567s`)
  - `coffin/tests`: `ok` (cached)
- **Cross-platform builds & Windows test binaries**: **PASS**
  - `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`
  - `GOOS=windows GOARCH=amd64 go test -c ./internal/tui`
  - `GOOS=windows GOARCH=amd64 go test -c ./internal/store`

## 3. Environment Limitations

- **Native Windows runtime tests**: This host is `linux/amd64`; `TestWindowsJobObjectCancelsTreeAndNormalCompletion` and `LockFileEx` were cross-compiled cleanly, not executed natively on Windows. Run `go test -v -race ./internal/tui ./internal/store` on a Windows host before tagging `v1.0.0`.
- **Module-root `go test ./...`**: Still fails only because `inspires/terminal-icons/tests/TestItems/foo.go` is an empty non-Go fixture inside the gitignored `inspires/` directory (`./tests/run.sh` excludes it).
- **Session storage**: SQLite persists session metadata only; transcript restoration requires agent ACP `loadSession`.
- **Icons**: File-type icons in `internal/tui/icons.go` assume a Nerd Font terminal.
