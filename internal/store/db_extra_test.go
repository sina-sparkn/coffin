package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSearchArchiveDeleteAndLatest(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	id1, _ := db.CreateSession("Refactor Auth", "Claude Code", "claude.com", "s1", "/repo/one", "claude-agent-acp")
	id2, _ := db.CreateSession("Fix Layout", "OpenCode", "opencode.ai", "s2", "/repo/two", "opencode acp")

	if err := db.ArchiveSession(id1, true); err != nil {
		t.Fatalf("ArchiveSession: %v", err)
	}
	active, _ := db.SearchSessions("", false, 10)
	if len(active) != 1 || active[0].ID != id2 {
		t.Fatalf("expected only unarchived session, got %+v", active)
	}
	withArch, _ := db.SearchSessions("auth", true, 10)
	if len(withArch) != 1 || withArch[0].ID != id1 || !withArch[0].Archived {
		t.Fatalf("expected archived session matched by search, got %+v", withArch)
	}
	if err := db.DeleteSession(id2); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	remaining, _ := db.SearchSessions("", true, 10)
	if len(remaining) != 1 || remaining[0].ID != id1 {
		t.Fatalf("expected only id1 remaining, got %+v", remaining)
	}
}

func TestHistoryHashPreventsCollision(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	h1 := LoadHistory("/a/b-c", "prompt")
	h2 := LoadHistory("/a-b/c", "prompt")
	h1.Append("from-first")
	h2.Append("from-second")

	r1 := LoadHistory("/a/b-c", "prompt").Items()
	r2 := LoadHistory("/a-b/c", "prompt").Items()
	if len(r1) != 1 || r1[0] != "from-first" {
		t.Fatalf("unexpected h1: %v", r1)
	}
	if len(r2) != 1 || r2[0] != "from-second" {
		t.Fatalf("unexpected h2: %v", r2)
	}
}

func TestMigrateLegacySchemaAddsArchived(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	const oldSchema = `
CREATE TABLE sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	agent TEXT NOT NULL,
	agent_identity TEXT NOT NULL,
	agent_session_id TEXT NOT NULL,
	title TEXT NOT NULL,
	protocol TEXT NOT NULL DEFAULT 'acp',
	prompt_count INTEGER NOT NULL DEFAULT 0,
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	last_used TEXT NOT NULL
);`
	if _, err := raw.Exec(oldSchema); err != nil {
		_ = raw.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if _, err := raw.Exec(
		`INSERT INTO sessions (agent, agent_identity, agent_session_id, title, protocol, prompt_count, meta_json, created_at, last_used)
		 VALUES ('Claude Code', 'claude.com', 'legacy-1', 'Old Session', 'acp', 3, '{"cwd":"/old"}', '2026-01-01T00:00:00Z', '2026-01-02T00:00:00Z')`,
	); err != nil {
		_ = raw.Close()
		t.Fatalf("insert legacy row: %v", err)
	}
	_ = raw.Close()

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy db: %v", err)
	}
	defer db.Close()

	list, err := db.ListSessions(10)
	if err != nil {
		t.Fatalf("ListSessions after migration: %v", err)
	}
	if len(list) != 1 || list[0].Title != "Old Session" || list[0].PromptCount != 3 || list[0].Archived {
		t.Fatalf("unexpected migrated session: %+v", list)
	}
	if err := db.ArchiveSession(list[0].ID, true); err != nil {
		t.Fatalf("ArchiveSession after migration: %v", err)
	}
	// Re-opening an already migrated database must remain a clean no-op.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("re-Open migrated db: %v", err)
	}
	defer db2.Close()
	arch, err := db2.SearchSessions("", true, 10)
	if err != nil || len(arch) != 1 || !arch[0].Archived {
		t.Fatalf("expected archived state preserved across re-open: %+v (err=%v)", arch, err)
	}
}

func TestOpenReturnsMigrationError(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "broken.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	// Create a view named sessions so ALTER TABLE fails while CREATE TABLE IF NOT EXISTS succeeds.
	if _, err := raw.Exec(`CREATE VIEW sessions AS SELECT 1 AS id`); err != nil {
		_ = raw.Close()
		t.Fatalf("create view: %v", err)
	}
	_ = raw.Close()

	db, err := Open(dbPath)
	if err == nil {
		_ = db.Close()
		t.Fatal("expected migration error from Open(), got nil")
	}
	if db != nil {
		t.Fatal("expected nil DB when migration fails")
	}
}

func TestHistoryReportsLoadAndAppendErrors(t *testing.T) {
	// 1. LoadHistory reports scanner errors (line exceeding 1 MiB token cap).
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	hashed, _ := historyDirName("/proj/oversize")
	histFile := filepath.Join(stateDir, "coffin", "history", hashed, "prompt.jsonl")
	if err := os.MkdirAll(filepath.Dir(histFile), 0o700); err != nil {
		t.Fatal(err)
	}
	hugeLine := `{"text":"` + strings.Repeat("a", 1024*1024+16) + `"}` + "\n"
	if err := os.WriteFile(histFile, []byte(hugeLine), 0o600); err != nil {
		t.Fatal(err)
	}
	h := LoadHistory("/proj/oversize", "prompt")
	if h.Err() == nil {
		t.Fatal("expected LoadHistory to record scanner error for oversized line")
	}

	// 2. Append returns and records persistence errors when parent path is a file.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := &History{path: filepath.Join(blocker, "prompt.jsonl")}
	if err := bad.Append("hello"); err == nil {
		t.Fatal("expected Append to return error when directory creation fails")
	}
	if bad.Err() == nil {
		t.Fatal("expected History.Err() to record Append error")
	}
	// Failed append must NOT update in-memory items, so retrying succeeds.
	if got := bad.Items(); len(got) != 0 {
		t.Fatalf("expected in-memory history unchanged on failed write, got %v", got)
	}
	bad.path = filepath.Join(t.TempDir(), "prompt.jsonl")
	if err := bad.Append("hello"); err != nil {
		t.Fatalf("expected retry of same entry to persist after recovery: %v", err)
	}
	if got := bad.Items(); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("expected retried item persisted, got %v", got)
	}

	// 3. Malformed JSONL lines are reported while valid entries remain loaded.
	hashed2, _ := historyDirName("/proj/malformed")
	malFile := filepath.Join(stateDir, "coffin", "history", hashed2, "prompt.jsonl")
	if err := os.MkdirAll(filepath.Dir(malFile), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "{\"text\":\"good-1\"}\n{broken json\n{\"text\":\"good-2\"}\n"
	if err := os.WriteFile(malFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	mh := LoadHistory("/proj/malformed", "prompt")
	if mh.Err() == nil || !strings.Contains(mh.Err().Error(), "malformed") {
		t.Fatalf("expected malformed history warning, got %v", mh.Err())
	}
	if got := mh.Items(); len(got) != 2 || got[0] != "good-1" || got[1] != "good-2" {
		t.Fatalf("expected valid entries preserved, got %v", got)
	}
}

func TestHistoryConcurrentAppendAndRead(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	h := LoadHistory("/proj/concurrent", "prompt")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			_ = h.Append(strings.Repeat("x", n+1))
		}(i)
		go func() {
			defer wg.Done()
			_ = h.Items()
			_ = h.Err()
		}()
	}
	wg.Wait()
	if h.Err() != nil {
		t.Fatalf("unexpected concurrent history error: %v", h.Err())
	}
	if len(h.Items()) != 20 {
		t.Fatalf("expected 20 entries, got %d", len(h.Items()))
	}
}

func TestCorruptDBAndCheckHealth(t *testing.T) {
	corruptPath := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("definitely not sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if db, err := Open(corruptPath); err == nil {
		_ = db.Close()
		t.Fatal("expected error opening corrupt database")
	}

	okDB, err := Open(filepath.Join(t.TempDir(), "ok.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer okDB.Close()
	if err := okDB.CheckHealth(); err != nil {
		t.Fatalf("CheckHealth failed on fresh DB: %v", err)
	}
}

func TestLegacyHistoryMigrationAndMerge(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)

	proj := "/proj/legacy-migrate"
	hashed, legacy := historyDirName(proj)
	legacyFile := filepath.Join(stateDir, "coffin", "history", legacy, "prompt.jsonl")
	newFile := filepath.Join(stateDir, "coffin", "history", hashed, "prompt.jsonl")
	if err := os.MkdirAll(filepath.Dir(legacyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	legacyBody := strings.Join([]string{
		`{"text":"old-1","at":"2026-01-01T00:00:00Z"}`,
		`{malformed line`,
		`{"text":"old-2","at":"2026-01-01T00:01:00Z"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(legacyFile, []byte(legacyBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Load migrates legacy entries, warns on malformed line, keeps legacy file intact.
	h := LoadHistory(proj, "prompt")
	if h.Err() == nil || !strings.Contains(h.Err().Error(), "malformed") {
		t.Fatalf("expected malformed line warning, got %v", h.Err())
	}
	if got := h.Items(); len(got) != 2 || got[0] != "old-1" || got[1] != "old-2" {
		t.Fatalf("expected legacy entries loaded, got %v", got)
	}
	if _, err := os.Stat(legacyFile); err != nil {
		t.Fatalf("expected legacy file preserved intact: %v", err)
	}

	// 2. Append a new entry, then reload (simulating restart).
	if err := h.Append("new-3"); err != nil {
		t.Fatalf("Append: %v", err)
	}
	reloaded := LoadHistory(proj, "prompt")
	want := []string{"old-1", "old-2", "new-3"}
	got := reloaded.Items()
	if len(got) != len(want) {
		t.Fatalf("lost history after restart: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entry[%d]: got %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}

	// 3. Re-loading must not duplicate entries even if marker is removed.
	_ = os.Remove(newFile + ".legacy-migrated")
	remerged := LoadHistory(proj, "prompt")
	if len(remerged.Items()) != 3 {
		t.Fatalf("expected no duplicates on repeated migration, got %v", remerged.Items())
	}

	// 4. Empty legacy file migrates cleanly with zero entries.
	emptyProj := "/proj/legacy-empty"
	_, emptyLegacy := historyDirName(emptyProj)
	emptyFile := filepath.Join(stateDir, "coffin", "history", emptyLegacy, "prompt.jsonl")
	if err := os.MkdirAll(filepath.Dir(emptyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eh := LoadHistory(emptyProj, "prompt")
	if eh.Err() != nil || len(eh.Items()) != 0 {
		t.Fatalf("unexpected empty legacy migration result: items=%v err=%v", eh.Items(), eh.Err())
	}
}

func TestHistoryCloseFailureRetryNoDuplicate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt.jsonl")
	calls := 0
	h := &History{
		path: path,
		appendFn: func(p string, payload []byte) (bool, error) {
			calls++
			// Simulate bytes reaching disk before Close() returns an error on attempt 1.
			_, err := defaultAppendFile(p, payload)
			if err != nil {
				return false, err
			}
			if calls == 1 {
				return true, errors.New("simulated close error")
			}
			return true, nil
		},
	}

	if err := h.Append("critical-prompt"); err == nil {
		t.Fatal("expected simulated close error on first append")
	}
	if len(h.Items()) != 0 {
		t.Fatalf("expected in-memory history untouched on close error, got %v", h.Items())
	}

	// Retry must detect the entry ID already on disk and reconcile without writing a duplicate.
	if err := h.Append("critical-prompt"); err != nil {
		t.Fatalf("expected retry reconciliation to succeed: %v", err)
	}
	if got := h.Items(); len(got) != 1 || got[0] != "critical-prompt" {
		t.Fatalf("unexpected reconciled history: %v", got)
	}
	entries, _, err := readHistoryFile(path)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected exactly 1 line on disk (no duplicate), got %d (err=%v)", len(entries), err)
	}
}

func TestHistoryMigrationDoesNotOverwriteUnreadableAndRecoversDeleted(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)

	// 1. Recovery when destination file disappears while .legacy-migrated marker still exists.
	proj := "/proj/recover-deleted"
	hashed, legacy := historyDirName(proj)
	legacyFile := filepath.Join(stateDir, "coffin", "history", legacy, "prompt.jsonl")
	newFile := filepath.Join(stateDir, "coffin", "history", hashed, "prompt.jsonl")
	markerFile := newFile + ".legacy-migrated"
	if err := os.MkdirAll(filepath.Dir(legacyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFile, []byte(`{"text":"recovered-entry","at":"2026-01-01T00:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(markerFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markerFile, []byte("2026-01-01T00:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Destination file is missing, so LoadHistory must re-migrate from legacyPath.
	rh := LoadHistory(proj, "prompt")
	if got := rh.Items(); len(got) != 1 || got[0] != "recovered-entry" {
		t.Fatalf("expected recovery from legacy after destination disappeared, got %v (err=%v)", got, rh.Err())
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("expected destination file recreated: %v", err)
	}

	// 2. Unreadable existing destination file must NOT be overwritten by migration.
	unreadableProj := "/proj/unreadable-dest"
	uHashed, uLegacy := historyDirName(unreadableProj)
	uLegacyFile := filepath.Join(stateDir, "coffin", "history", uLegacy, "prompt.jsonl")
	uNewFile := filepath.Join(stateDir, "coffin", "history", uHashed, "prompt.jsonl")
	if err := os.MkdirAll(filepath.Dir(uLegacyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(uNewFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uLegacyFile, []byte(`{"text":"legacy-one","at":"2026-01-01T00:00:00Z"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Write a >1 MiB line in destination so readHistoryFile fails with scanner error.
	origDest := `{"text":"` + strings.Repeat("Z", 1024*1024+32) + `"}` + "\n"
	if err := os.WriteFile(uNewFile, []byte(origDest), 0o600); err != nil {
		t.Fatal(err)
	}
	uh := LoadHistory(unreadableProj, "prompt")
	if uh.Err() == nil || !strings.Contains(uh.Err().Error(), "aborted") {
		t.Fatalf("expected migration aborted error on unreadable destination, got %v", uh.Err())
	}
	after, err := os.ReadFile(uNewFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != origDest {
		t.Fatal("migration overwrote unreadable destination file!")
	}
}

func TestHistoryCrossProcessLockSerializes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt.jsonl")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			payload := []byte(`{"text":"entry-` + string(rune('a'+n)) + `"}` + "\n")
			if wrote, err := defaultAppendFile(path, payload); err != nil || !wrote {
				t.Errorf("defaultAppendFile %d failed: wrote=%v err=%v", n, wrote, err)
			}
		}(i)
	}
	wg.Wait()
	entries, malformed, err := readHistoryFile(path)
	if err != nil || malformed != 0 || len(entries) != 8 {
		t.Fatalf("expected 8 clean locked entries, got %d malformed=%d err=%v", len(entries), malformed, err)
	}
}
