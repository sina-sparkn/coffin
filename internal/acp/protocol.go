// Package acp implements the Agent Client Protocol (v1) over stdio JSON-RPC 2.0,
// matching the wire contract observed in Toad while confining fs/* operations to
// the project root.
package acp

import "encoding/json"

const ProtocolVersion = 1

// JSON-RPC 2.0 envelope.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return e.Message
}

type ClientCapabilities struct {
	FS       FileSystemCapability `json:"fs"`
	Terminal bool                 `json:"terminal"`
}

type FileSystemCapability struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type PromptCapabilities struct {
	Audio           bool `json:"audio,omitempty"`
	EmbeddedContent bool `json:"embeddedContent,omitempty"`
	Image           bool `json:"image,omitempty"`
}

type SessionCapabilities struct {
	List                  *json.RawMessage `json:"list,omitempty"`
	Resume                *json.RawMessage `json:"resume,omitempty"`
	Load                  *json.RawMessage `json:"load,omitempty"`
	Close                 *json.RawMessage `json:"close,omitempty"`
	Fork                  *json.RawMessage `json:"fork,omitempty"`
	AdditionalDirectories *json.RawMessage `json:"additionalDirectories,omitempty"`
}

type AgentCapabilities struct {
	LoadSession              bool                `json:"loadSession,omitempty"`
	LoadSessionSnake         bool                `json:"load_session,omitempty"`
	SessionCapabilities      SessionCapabilities `json:"sessionCapabilities,omitempty"`
	SessionCapabilitiesSnake SessionCapabilities `json:"session_capabilities,omitempty"`
	PromptCapabilities       PromptCapabilities  `json:"promptCapabilities,omitempty"`
}

// CanLoadSession reports whether the agent supports session/load.
func (c AgentCapabilities) CanLoadSession() bool {
	return c.LoadSession || c.LoadSessionSnake || c.SessionCapabilities.Load != nil || c.SessionCapabilitiesSnake.Load != nil
}

// CanListSessions reports whether the agent supports session/list.
func (c AgentCapabilities) CanListSessions() bool {
	return c.SessionCapabilities.List != nil || c.SessionCapabilitiesSnake.List != nil
}

// CanResumeSession reports whether the agent supports session/resume.
func (c AgentCapabilities) CanResumeSession() bool {
	return c.SessionCapabilities.Resume != nil || c.SessionCapabilitiesSnake.Resume != nil
}

// CanCloseSession reports whether the agent supports session/close.
func (c AgentCapabilities) CanCloseSession() bool {
	return c.SessionCapabilities.Close != nil || c.SessionCapabilitiesSnake.Close != nil
}

// CanForkSession reports whether the agent supports session/fork.
func (c AgentCapabilities) CanForkSession() bool {
	return c.SessionCapabilities.Fork != nil || c.SessionCapabilitiesSnake.Fork != nil
}

type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type InitializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
	ClientInfo         Implementation     `json:"clientInfo"`
}

type InitializeResponse struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities,omitempty"`
	AgentInfo         *Implementation   `json:"agentInfo,omitempty"`
	AuthMethods       []AuthMethod      `json:"authMethods,omitempty"`
}

type McpServer struct {
	Name    string        `json:"name"`
	Command string        `json:"command"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
}

type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Mode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SessionModeState struct {
	AvailableModes []Mode `json:"availableModes"`
	CurrentModeID  string `json:"currentModeId"`
}

type ModelInfo struct {
	ModelID     string `json:"modelId"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

type SessionModelState struct {
	AvailableModels []ModelInfo `json:"availableModels"`
	CurrentModelID  string      `json:"currentModelId"`
}

// ModelDisplayName returns the human-readable name for modelID, falling back to modelID.
func (s *SessionModelState) ModelDisplayName(modelID string) string {
	if modelID == "" && s != nil {
		modelID = s.CurrentModelID
	}
	if s != nil {
		for _, m := range s.AvailableModels {
			if m.ModelID == modelID && m.Name != "" {
				return m.Name
			}
		}
	}
	return modelID
}

type ConfigOptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

type ConfigOptionGroup struct {
	Group   string              `json:"group,omitempty"`
	Name    string              `json:"name,omitempty"`
	Options []ConfigOptionValue `json:"options,omitempty"`
}

// ConfigOption represents an ACP v1 session config option (select or boolean).
// CurrentValue and Options are RawMessage so boolean values or grouped option
// arrays never break decoding of session/new or session/load responses.
type ConfigOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name,omitempty"`
	Category     string          `json:"category,omitempty"`
	Type         string          `json:"type,omitempty"`
	CurrentValue json.RawMessage `json:"currentValue,omitempty"`
	Options      json.RawMessage `json:"options,omitempty"`
}

// CurrentString returns CurrentValue if it is a JSON string, else "".
func (o ConfigOption) CurrentString() string {
	var s string
	if len(o.CurrentValue) > 0 && json.Unmarshal(o.CurrentValue, &s) == nil {
		return s
	}
	return ""
}

// ParsedOptions decodes both flat SessionConfigSelectOption arrays and grouped
// SessionConfigSelectGroup arrays into a flat slice of ConfigOptionValue.
func (o ConfigOption) ParsedOptions() []ConfigOptionValue {
	if len(o.Options) == 0 {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(o.Options, &items); err != nil {
		return nil
	}
	var out []ConfigOptionValue
	for _, raw := range items {
		var grp ConfigOptionGroup
		if json.Unmarshal(raw, &grp) == nil && len(grp.Options) > 0 {
			groupLabel := grp.Name
			if groupLabel == "" {
				groupLabel = grp.Group
			}
			for _, ov := range grp.Options {
				if ov.Description == "" && groupLabel != "" {
					ov.Description = groupLabel
				}
				out = append(out, ov)
			}
			continue
		}
		var ov ConfigOptionValue
		if json.Unmarshal(raw, &ov) == nil && ov.Value != "" {
			out = append(out, ov)
		}
	}
	return out
}

// modelStateFromConfigOptions extracts a SessionModelState from ACP v1
// configOptions when an agent exposes model selection there.
func modelStateFromConfigOptions(opts []ConfigOption) (*SessionModelState, string) {
	for _, opt := range opts {
		if opt.Category == "model" || opt.ID == "model" {
			st := &SessionModelState{CurrentModelID: opt.CurrentString()}
			for _, ov := range opt.ParsedOptions() {
				st.AvailableModels = append(st.AvailableModels, ModelInfo{
					ModelID:     ov.Value,
					Name:        ov.Name,
					Description: ov.Description,
				})
			}
			return st, opt.ID
		}
	}
	return nil, ""
}

// modeStateFromConfigOptions extracts a SessionModeState from ACP v1
// configOptions when an agent exposes mode selection there.
func modeStateFromConfigOptions(opts []ConfigOption) (*SessionModeState, string) {
	for _, opt := range opts {
		if opt.Category == "mode" || opt.ID == "mode" {
			st := &SessionModeState{CurrentModeID: opt.CurrentString()}
			for _, ov := range opt.ParsedOptions() {
				name := ov.Name
				if name == "" {
					name = ov.Value
				}
				st.AvailableModes = append(st.AvailableModes, Mode{
					ID:          ov.Value,
					Name:        name,
					Description: ov.Description,
				})
			}
			return st, opt.ID
		}
	}
	return nil, ""
}

// SessionThoughtState tracks thinking/effort level options advertised via configOptions.
type SessionThoughtState struct {
	AvailableLevels []ConfigOptionValue
	CurrentLevelID  string
}

// thoughtStateFromConfigOptions extracts a SessionThoughtState from ACP v1
// configOptions (e.g. Antigravity's "thought_level" selector).
func thoughtStateFromConfigOptions(opts []ConfigOption) (*SessionThoughtState, string) {
	for _, opt := range opts {
		if opt.Category == "thought_level" || opt.ID == "thought_level" {
			st := &SessionThoughtState{
				CurrentLevelID:  opt.CurrentString(),
				AvailableLevels: opt.ParsedOptions(),
			}
			return st, opt.ID
		}
	}
	return nil, ""
}

// extractAntigravityTier reads _meta.antigravity.tier.name when present.
func extractAntigravityTier(meta json.RawMessage) string {
	if len(meta) == 0 {
		return ""
	}
	var m struct {
		Antigravity struct {
			Tier struct {
				Name string `json:"name"`
			} `json:"tier"`
		} `json:"antigravity"`
	}
	if json.Unmarshal(meta, &m) == nil {
		return m.Antigravity.Tier.Name
	}
	return ""
}

// SetConfigOptionResponse represents the optional payload returned by
// session/set_config_option.
type SetConfigOptionResponse struct {
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

type NewSessionParams struct {
	CWD        string      `json:"cwd"`
	MCPServers []McpServer `json:"mcpServers"`
}

type NewSessionResponse struct {
	SessionID         string             `json:"sessionId"`
	Modes             *SessionModeState  `json:"modes,omitempty"`
	Models            *SessionModelState `json:"models,omitempty"`
	ConfigOptions     []ConfigOption     `json:"configOptions,omitempty"`
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
	Meta              json.RawMessage    `json:"_meta,omitempty"`
}

type LoadSessionParams struct {
	CWD        string      `json:"cwd"`
	MCPServers []McpServer `json:"mcpServers"`
	SessionID  string      `json:"sessionId"`
}

type LoadSessionResponse struct {
	Modes             *SessionModeState  `json:"modes,omitempty"`
	Models            *SessionModelState `json:"models,omitempty"`
	ConfigOptions     []ConfigOption     `json:"configOptions,omitempty"`
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
	Meta              json.RawMessage    `json:"_meta,omitempty"`
}

type ResumeSessionParams struct {
	CWD        string      `json:"cwd"`
	MCPServers []McpServer `json:"mcpServers"`
	SessionID  string      `json:"sessionId"`
}

type ResumeSessionResponse struct {
	SessionID         string             `json:"sessionId,omitempty"`
	Modes             *SessionModeState  `json:"modes,omitempty"`
	Models            *SessionModelState `json:"models,omitempty"`
	ConfigOptions     []ConfigOption     `json:"configOptions,omitempty"`
	AvailableCommands []AvailableCommand `json:"availableCommands,omitempty"`
	Meta              json.RawMessage    `json:"_meta,omitempty"`
}

type ForkSessionParams struct {
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd,omitempty"`
}

type ForkSessionResponse struct {
	SessionID string `json:"sessionId"`
}

type SessionInfo struct {
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd,omitempty"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ListSessionsParams struct {
	CWD    string `json:"cwd,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

type ListSessionsResponse struct {
	Sessions   []SessionInfo `json:"sessions"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type ContentBlock struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	Resource *EmbeddedResource `json:"resource,omitempty"`
	Data     string            `json:"data,omitempty"`
	MimeType string            `json:"mimeType,omitempty"`
}

type EmbeddedResource struct {
	URI      string `json:"uri"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type PromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

type PromptResponse struct {
	StopReason string `json:"stopReason"`
	Usage      *Usage `json:"usage,omitempty"`
}

type Usage struct {
	TotalTokens       int `json:"total_tokens"`
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	ThoughtTokens     int `json:"thought_tokens,omitempty"`
	CachedReadTokens  int `json:"cached_read_tokens,omitempty"`
	CachedWriteTokens int `json:"cached_write_tokens,omitempty"`
}

type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

type ToolCallContent struct {
	Type       string        `json:"type"` // "content", "diff", "terminal"
	Content    *ContentBlock `json:"content,omitempty"`
	Path       string        `json:"path,omitempty"`
	OldText    *string       `json:"oldText,omitempty"`
	NewText    string        `json:"newText,omitempty"`
	TerminalID string        `json:"terminalId,omitempty"`
}

type ToolCallLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

type ToolCall struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	Status     string             `json:"status,omitempty"`
	Content    []ToolCallContent  `json:"content,omitempty"`
	Locations  []ToolCallLocation `json:"locations,omitempty"`
	RawInput   map[string]any     `json:"rawInput,omitempty"`
	RawOutput  map[string]any     `json:"rawOutput,omitempty"`
}

type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status"` // "pending", "in_progress", "completed"
}

type AvailableCommandInput struct {
	Hint string `json:"hint"`
}

type AvailableCommand struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Input       *AvailableCommandInput `json:"input,omitempty"`
}

type SessionUpdateParams struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	Options   []PermissionOption `json:"options"`
	ToolCall  ToolCall           `json:"toolCall"`
}

type RequestPermissionOutcome struct {
	Outcome  string `json:"outcome"` // "selected" or "cancelled"
	OptionID string `json:"optionId,omitempty"`
}

type RequestPermissionResponse struct {
	Outcome RequestPermissionOutcome `json:"outcome"`
}

type FSReadParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line,omitempty"`
	Limit     *int   `json:"limit,omitempty"`
}

type FSWriteParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

type TerminalCreateParams struct {
	Command         string        `json:"command"`
	Args            []string      `json:"args,omitempty"`
	CWD             string        `json:"cwd,omitempty"`
	Env             []EnvVariable `json:"env,omitempty"`
	OutputByteLimit int           `json:"outputByteLimit,omitempty"`
	SessionID       string        `json:"sessionId,omitempty"`
}

type TerminalIDParams struct {
	SessionID  string `json:"sessionId,omitempty"`
	TerminalID string `json:"terminalId"`
}

type TerminalExitStatus struct {
	ExitCode *int    `json:"exitCode,omitempty"`
	Signal   *string `json:"signal,omitempty"`
}

type TerminalOutputResponse struct {
	Output     string              `json:"output"`
	Truncated  bool                `json:"truncated"`
	ExitStatus *TerminalExitStatus `json:"exitStatus,omitempty"`
}
