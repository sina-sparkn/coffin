package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"coffin/internal/acp"
	"coffin/internal/config"
	"coffin/internal/store"
)

func TestPhase2RevertRefusesOverwritingPostAgentEdits(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "existing.txt")
	if err := os.WriteFile(existing, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("agent-write\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: root})
	s := makeTestSession(1, "Rev", "Agent", root, stateIdle, 100, 30)
	s.changes = make(map[string]*fileChange)
	s.recordFileChange(&acp.FileWriteSnapshot{
		Path:       "existing.txt",
		Existed:    true,
		OldContent: "original\n",
		NewContent: "agent-write\n",
	})

	// User edits the file AFTER the agent's write.
	if err := os.WriteFile(existing, []byte("user-edit-after-agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.revertFileChange(s, s.changes["existing.txt"]); err == nil {
		t.Fatal("expected revert to refuse overwriting edits made after agent's write")
	}
	data, _ := os.ReadFile(existing)
	if string(data) != "user-edit-after-agent\n" {
		t.Fatalf("user edits were overwritten: got %q", string(data))
	}

	// Newly created file modified by user after agent write must also refuse delete.
	created := filepath.Join(root, "created.txt")
	if err := os.WriteFile(created, []byte("user-added-stuff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.recordFileChange(&acp.FileWriteSnapshot{
		Path:       "created.txt",
		Existed:    false,
		OldContent: "",
		NewContent: "agent-new\n",
	})
	if err := m.revertFileChange(s, s.changes["created.txt"]); err == nil {
		t.Fatal("expected revert to refuse deleting newly created file modified after agent write")
	}
	if _, err := os.Stat(created); err != nil {
		t.Fatal("user-modified new file was deleted")
	}
}

func TestPhase2TranscriptConfigSwitchAndDeleteCommand(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "coffin.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 1. SaveTranscripts=false disables saving messages.
	off := false
	cfg := config.Default()
	cfg.SaveTranscripts = &off
	m := New(Options{CWD: root, DB: db, Config: &cfg})
	s := makeTestSession(1, "NoTrans", "Agent", root, stateIdle, 100, 30)
	pk, err := db.CreateSession("NoTrans", "Agent", "agent", "s1", root, "agent")
	if err != nil {
		t.Fatal(err)
	}
	s.sessionPK = pk
	m.sessions = []*session{s}
	m.mode = modeChat

	m.persistBlock(s, &block{id: 1, kind: blockUser, text: "do not persist"})
	msgs, _ := db.LoadMessages(pk, 10)
	if len(msgs) != 0 {
		t.Fatalf("expected 0 saved messages when SaveTranscripts=false, got %d", len(msgs))
	}

	// 2. /transcripts delete removes saved messages for current session.
	if err := db.SaveMessage(pk, 1, "user", "saved msg", "{}"); err != nil {
		t.Fatal(err)
	}
	next, _ := m.submitInput("/transcripts delete")
	m = next.(Model)
	if !strings.Contains(strings.ToLower(m.notice), "deleted") {
		t.Fatalf("expected deleted confirmation notice, got %q", m.notice)
	}
	msgs, _ = db.LoadMessages(pk, 10)
	if len(msgs) != 0 {
		t.Fatalf("expected 0 messages after /transcripts delete, got %d", len(msgs))
	}
}
