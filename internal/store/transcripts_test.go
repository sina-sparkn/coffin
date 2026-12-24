package store

import (
	"path/filepath"
	"testing"
)

func TestSavedTranscriptsAndSearch(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "tr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sid, err := db.CreateSession("Auth Refactor", "Claude Code", "claude.com", "s1", "/repo", "claude-agent-acp")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMessage(sid, 1, "user", "Fix JWT expiry bug", "{}"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMessage(sid, 2, "agent", "Updated token validation", "{}"); err != nil {
		t.Fatal(err)
	}
	// Updating existing (session_id, block_id) replaces content instead of duplicating.
	if err := db.SaveMessage(sid, 2, "agent", "Updated token validation in middleware.go", "{}"); err != nil {
		t.Fatal(err)
	}

	msgs, err := db.LoadMessages(sid, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[1].Content != "Updated token validation in middleware.go" {
		t.Fatalf("unexpected loaded messages: %+v", msgs)
	}

	hits, err := db.SearchMessages("middleware", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].SessionTitle != "Auth Refactor" || hits[0].Role != "agent" {
		t.Fatalf("unexpected transcript search hits: %+v", hits)
	}
}
