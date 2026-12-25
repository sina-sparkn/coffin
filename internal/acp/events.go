package acp

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
)

// EventKind identifies an asynchronous notification emitted by Client.
type EventKind int

const (
	EventReady EventKind = iota
	EventUserChunk
	EventAgentChunk
	EventThoughtChunk
	EventToolCall
	EventToolCallUpdate
	EventPlan
	EventCommands
	EventMode
	EventModes
	EventModel
	EventModels
	EventThoughtLevels
	EventUsage
	EventPermission
	EventTerminal
	EventFileWrite
	EventError
	EventExit
)

// FileWriteSnapshot records pre-write state before fs/write_text_file updates a file.
// HasSnapshot is false when an existing file could not be read (e.g. >4 MiB or error),
// preventing /changes revert from overwriting it with empty content.
type FileWriteSnapshot struct {
	Path        string
	Existed     bool
	HasSnapshot bool
	OldContent  string
	NewContent  string
}

// Event is pushed from Client to any frontend (TUI or headless runner).
type Event struct {
	Kind          EventKind
	Text          string
	ToolCall      ToolCall
	Plan          []PlanEntry
	Commands      []AvailableCommand
	ModeID        string
	Modes         *SessionModeState
	ModelID       string
	Models        *SessionModelState
	ThoughtLevels *SessionThoughtState
	ThoughtLevel  string
	ConfigID      string
	Used          int
	Size          int
	Cost          *Cost
	PermID        string
	PermOpts      []PermissionOption
	PermReply     chan RequestPermissionOutcome
	TermID        string
	TermCmd       string
	TermOut       string
	TermExit      *int
	FileWrite     *FileWriteSnapshot
	Err           error
	SessionID     string
}

// ParseSessionUpdate decodes a single ACP session/update payload into an Event.
func ParseSessionUpdate(raw json.RawMessage) (Event, bool) {
	var head struct {
		SessionUpdate string `json:"sessionUpdate"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return Event{}, false
	}
	switch head.SessionUpdate {
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk":
		var u struct {
			Content ContentBlock `json:"content"`
		}
		if err := json.Unmarshal(raw, &u); err != nil || u.Content.Text == "" {
			return Event{}, false
		}
		kind := EventAgentChunk
		switch head.SessionUpdate {
		case "user_message_chunk":
			kind = EventUserChunk
		case "agent_thought_chunk":
			kind = EventThoughtChunk
		}
		return Event{Kind: kind, Text: u.Content.Text}, true

	case "tool_call", "tool_call_update":
		var tc ToolCall
		if err := json.Unmarshal(raw, &tc); err != nil || tc.ToolCallID == "" {
			return Event{}, false
		}
		kind := EventToolCall
		if head.SessionUpdate == "tool_call_update" {
			kind = EventToolCallUpdate
		}
		return Event{Kind: kind, ToolCall: tc}, true

	case "plan":
		var u struct {
			Entries []PlanEntry `json:"entries"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		return Event{Kind: EventPlan, Plan: u.Entries}, true

	case "available_commands_update":
		var u struct {
			AvailableCommands []AvailableCommand `json:"availableCommands"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		return Event{Kind: EventCommands, Commands: u.AvailableCommands}, true

	case "current_mode_update":
		var u struct {
			CurrentModeID string `json:"currentModeId"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		return Event{Kind: EventMode, ModeID: u.CurrentModeID}, true

	case "current_model_update":
		var u struct {
			CurrentModelID string `json:"currentModelId"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		return Event{Kind: EventModel, ModelID: u.CurrentModelID}, true

	case "config_option_update":
		var u struct {
			ConfigOptions []ConfigOption `json:"configOptions"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		if ms, cfgID := modelStateFromConfigOptions(u.ConfigOptions); ms != nil {
			return Event{Kind: EventModels, Models: ms, ModelID: ms.CurrentModelID, ConfigID: cfgID}, true
		}
		if modes, cfgID := modeStateFromConfigOptions(u.ConfigOptions); modes != nil {
			return Event{Kind: EventModes, Modes: modes, ModeID: modes.CurrentModeID, ConfigID: cfgID}, true
		}
		if ts, cfgID := thoughtStateFromConfigOptions(u.ConfigOptions); ts != nil {
			return Event{Kind: EventThoughtLevels, ThoughtLevels: ts, ThoughtLevel: ts.CurrentLevelID, ConfigID: cfgID}, true
		}
		return Event{}, false

	case "usage_update":
		var u struct {
			Used int   `json:"used"`
			Size int   `json:"size"`
			Cost *Cost `json:"cost,omitempty"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			return Event{}, false
		}
		return Event{Kind: EventUsage, Used: u.Used, Size: u.Size, Cost: u.Cost}, true
	}
	return Event{}, false
}

// ReplayLog replays `[agent] {...}` session/update lines from a Toad or Coffin
// ACP wire log file, invoking fn for every decoded event.
func ReplayLog(path string, fn func(Event)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxLineBytes)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "[agent] ") {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "[agent] ")), &msg); err != nil {
			continue
		}
		if msg.Method == "session/update" {
			var p SessionUpdateParams
			if json.Unmarshal(msg.Params, &p) == nil {
				if ev, ok := ParseSessionUpdate(p.Update); ok {
					fn(ev)
				}
			}
		}
	}
	return sc.Err()
}
