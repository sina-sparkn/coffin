package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhase2DBPermissionsAndDeleteTranscripts(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "coffin.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("Stat db: %v", err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("expected DB permissions 0600 (no group/other access), got %04o", perm)
	}

	sid1, err := db.CreateSession("s1", "Agent", "agent", "as1", "/tmp", "agent")
	if err != nil {
		t.Fatal(err)
	}
	sid2, err := db.CreateSession("s2", "Agent", "agent", "as2", "/tmp", "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMessage(sid1, 1, "user", "secret1", "{}"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMessage(sid2, 1, "user", "secret2", "{}"); err != nil {
		t.Fatal(err)
	}

	if err := db.DeleteMessages(sid1); err != nil {
		t.Fatalf("DeleteMessages: %v", err)
	}
	m1, _ := db.LoadMessages(sid1, 10)
	m2, _ := db.LoadMessages(sid2, 10)
	if len(m1) != 0 || len(m2) != 1 {
		t.Fatalf("expected sid1 empty and sid2 intact, got len1=%d len2=%d", len(m1), len(m2))
	}

	if err := db.DeleteAllMessages(); err != nil {
		t.Fatalf("DeleteAllMessages: %v", err)
	}
	m2, _ = db.LoadMessages(sid2, 10)
	if len(m2) != 0 {
		t.Fatalf("expected all messages deleted, got %d", len(m2))
	}
}
