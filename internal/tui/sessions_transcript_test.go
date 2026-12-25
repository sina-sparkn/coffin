package tui

import (
	"fmt"
	"path/filepath"
	"testing"

	"coffin/internal/acp"
	"coffin/internal/store"
)

func TestTranscriptPersistsAgentRepliesAcrossToolCallsAndExit(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "tr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	root := t.TempDir()
	m := New(Options{CWD: root, DB: db})
	m.width = 100
	m.height = 30
	pk, err := db.CreateSession("Long Turn", "Antigravity", "antigravity", "s-turn", root, "agy acp")
	if err != nil {
		t.Fatal(err)
	}
	s := makeTestSession(1, "Long Turn", "Antigravity", root, stateBusy, 100, 30)
	s.sessionPK = pk
	m.sessions = []*session{s}
	m.mode = modeChat

	next, _ := m.handleACPEvent(1, acp.Event{Kind: acp.EventUserChunk, Text: "fix everything"})
	m = next.(Model)
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventAgentChunk, Text: "first reply"})
	m = next.(Model)
	// More than 4 tool calls between agent replies (previously caused "first reply" to be dropped!).
	for i := 1; i <= 6; i++ {
		next, _ = m.handleACPEvent(1, acp.Event{
			Kind:     acp.EventToolCall,
			ToolCall: acp.ToolCall{ToolCallID: fmt.Sprintf("tc-%d", i), Title: fmt.Sprintf("tool %d", i), Status: "completed"},
		})
		m = next.(Model)
	}
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventAgentChunk, Text: "final "})
	m = next.(Model)
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventAgentChunk, Text: "reply"})
	m = next.(Model)
	// Exit mid-stream without promptDoneMsg -> final streaming reply must still be saved.
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventExit})
	m = next.(Model)

	msgs, err := db.LoadMessages(pk, 50)
	if err != nil {
		t.Fatal(err)
	}
	var agentMsgs []string
	for _, msg := range msgs {
		if msg.Role == "agent" {
			agentMsgs = append(agentMsgs, msg.Content)
		}
	}
	if len(agentMsgs) != 2 || agentMsgs[0] != "first reply" || agentMsgs[1] != "final reply" {
		t.Fatalf("expected both agent replies persisted, got %#v (all msgs=%+v)", agentMsgs, msgs)
	}
}

func TestResumeLoadReplacesLocalPreviewWithoutDuplicates(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "replay.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	root := t.TempDir()
	pk, err := db.CreateSession("Resumed", "Antigravity", "antigravity", "s-res", root, "agy acp")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate sparse persisted block_ids (e.g. gaps from unpersisted system/error blocks).
	if err := db.SaveMessage(pk, 10, "user", "old local question", "{}"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveMessage(pk, 25, "agent", "old local answer", "{}"); err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: root, DB: db})
	m.width = 100
	m.height = 30
	s := makeTestSession(1, "Resumed", "Antigravity", root, stateConnecting, 100, 30)
	s.sessionPK = pk
	msgs, err := db.LoadMessages(pk, 2000)
	if err != nil {
		t.Fatal(err)
	}
	s.hasLocalTranscript = true
	for _, msg := range msgs {
		b := blockFromStoredMessage(msg)
		b.id = msg.BlockID
		if msg.BlockID > s.nextBlockID {
			s.nextBlockID = msg.BlockID
		}
		s.blocks = append(s.blocks, b)
	}
	if s.nextBlockID != 25 {
		t.Fatalf("expected nextBlockID=25, got %d", s.nextBlockID)
	}
	m.sessions = []*session{s}
	m.mode = modeChat

	// Simulate session/load replaying full conversation history while still connecting.
	next, _ := m.handleACPEvent(1, acp.Event{Kind: acp.EventUserChunk, Text: "replayed question"})
	m = next.(Model)
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventAgentChunk, Text: "replayed answer"})
	m = next.(Model)
	next, _ = m.handleACPEvent(1, acp.Event{Kind: acp.EventReady, SessionID: "s-res"})
	m = next.(Model)

	var users, agents []string
	for _, b := range s.blocks {
		switch b.kind {
		case blockUser:
			users = append(users, b.text)
		case blockAgent:
			agents = append(agents, b.text)
		}
	}
	if len(users) != 1 || users[0] != "replayed question" {
		t.Fatalf("expected single replayed user message without local duplicate, got %#v", users)
	}
	if len(agents) != 1 || agents[0] != "replayed answer" {
		t.Fatalf("expected single replayed agent message without local duplicate, got %#v", agents)
	}
	if s.nextBlockID <= 25 {
		t.Fatalf("expected nextBlockID to stay above stored max 25, got %d", s.nextBlockID)
	}
}
