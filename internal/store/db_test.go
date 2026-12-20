package store

import (
	"path/filepath"
	"testing"
)

func TestSQLiteSessions(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	id, err := db.CreateSession("Initial", "Claude Code", "claude.com", "sess-1", "/tmp/proj", "claude-agent-acp")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := db.TouchSession(id, true); err != nil {
		t.Fatalf("TouchSession: %v", err)
	}
	if err := db.RenameSession(id, "Renamed"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	list, err := db.ListSessions(10)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(list) != 1 || list[0].Title != "Renamed" || list[0].PromptCount != 1 || list[0].AgentSessionID != "sess-1" {
		t.Fatalf("unexpected sessions list: %+v", list)
	}
}

func TestHistoryDedupAndReload(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	h := LoadHistory("/tmp/demo-proj", "prompt")
	h.Append("first")
	h.Append("first")
	h.Append("second")

	reloaded := LoadHistory("/tmp/demo-proj", "prompt")
	got := reloaded.Items()
	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("unexpected reloaded history: %v", got)
	}
}
