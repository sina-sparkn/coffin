package store

import (
	"path/filepath"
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
