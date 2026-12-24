package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	Version           = "0.1.0"
	maxLineBytes      = 10 * 1024 * 1024 // matches Toad's 10 MiB stdout limit
	defaultTermMaxBuf = 256 * 1024
	maxStderrBuf      = 64 * 1024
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
	EventUsage
	EventPermission
	EventTerminal
	EventError
	EventExit
)

// Event is pushed from Client to any frontend (TUI or headless runner).
type Event struct {
	Kind      EventKind
	Text      string
	ToolCall  ToolCall
	Plan      []PlanEntry
	Commands  []AvailableCommand
	ModeID    string
	Modes     *SessionModeState
	Used      int
	Size      int
	Cost      *Cost
	PermID    string
	PermOpts  []PermissionOption
	PermReply chan RequestPermissionOutcome
	TermID    string
	TermCmd   string
	TermOut   string
	TermExit  *int
	Err       error
	SessionID string
}

// Client manages one ACP agent session over line-delimited JSON-RPC 2.0.
type Client struct {
	ProjectRoot string
	AgentName   string
	Command     string
	SessionID   string
	Events      chan Event

	Capabilities AgentCapabilities
	Modes        *SessionModeState

	ctx       context.Context
	cancel    context.CancelFunc
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    io.ReadCloser
	stderrBuf *cappedBuffer
	stderrDone chan struct{}

	writeMu sync.Mutex
	nextID  atomic.Int64
	pending sync.Map // normalized id string -> chan rpcMessage
	logMu   sync.Mutex
	logFile *os.File

	toolMu    sync.Mutex
	toolCalls map[string]ToolCall

	termMu    sync.Mutex
	termSeq   int
	terminals map[string]*managedTerminal

	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}
	doneOnce sync.Once
}

type managedTerminal struct {
	id       string
	cmd      *exec.Cmd
	buf      *cappedBuffer
	done     chan struct{}
	exitCode *int
	signal   *string
	mu       sync.Mutex
}

type cappedBuffer struct {
	mu        sync.Mutex
	limit     int
	data      []byte
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if b.limit > 0 && len(b.data) > b.limit {
		drop := len(b.data) - b.limit
		b.data = append([]byte(nil), b.data[drop:]...)
		b.truncated = true
	}
	return len(p), nil
}

func (b *cappedBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data), b.truncated
}

// NewClient constructs an ACP Client for a subprocess command.
func NewClient(projectRoot, agentName, command, resumeSessionID string) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	return &Client{
		ProjectRoot: projectRoot,
		AgentName:   agentName,
		Command:     command,
		SessionID:   resumeSessionID,
		Events:      make(chan Event, 512),
		ctx:         ctx,
		cancel:      cancel,
		stderrBuf:   &cappedBuffer{limit: maxStderrBuf},
		toolCalls:   make(map[string]ToolCall),
		terminals:   make(map[string]*managedTerminal),
		stopCh:      make(chan struct{}),
		done:        make(chan struct{}),
	}
}

// NewPipeClient attaches a Client to existing streams (for unit tests).
func NewPipeClient(projectRoot, agentName string, stdout io.ReadCloser, stdin io.WriteCloser) *Client {
	c := NewClient(projectRoot, agentName, "", "")
	c.stdout = stdout
	c.stdin = stdin
	return c
}

// Start spawns the subprocess, starts the stderr drainer and reader loop, and
// performs initialize plus session/new (or session/load).
func (c *Client) Start() error {
	if c.stdin == nil || c.stdout == nil {
		if err := c.openLog(); err != nil {
			// Logging failure must not block running an agent.
			c.logMu.Lock()
			c.logFile = nil
			c.logMu.Unlock()
		}
		shellBin, shellFlag := "sh", "-c"
		if runtime.GOOS == "windows" {
			shellBin, shellFlag = "cmd", "/C"
		}
		cmd := exec.CommandContext(c.ctx, shellBin, shellFlag, c.Command)
		cmd.Dir = c.ProjectRoot
		cmd.Env = append(os.Environ(), "COFFIN_CWD="+c.ProjectRoot)
		setProcessGroup(cmd)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start %s: %w", c.AgentName, err)
		}
		c.cmd = cmd
		c.stdin = stdin
		c.stdout = stdout
		c.stderr = stderr
		c.stderrDone = make(chan struct{})
		// Continuously drain stderr so verbose agents (e.g. agy acp) never deadlock on a full pipe.
		go func() {
			defer close(c.stderrDone)
			_, _ = io.Copy(c.stderrBuf, stderr)
		}()
	}

	go c.readLoop()
	go c.handshake()
	return nil
}

func (c *Client) openLog() error {
	var path string
	if envPath := os.Getenv("COFFIN_LOG"); envPath != "" {
		path = envPath
	} else {
		base := os.Getenv("XDG_STATE_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			base = filepath.Join(home, ".local", "state")
		}
		dir := filepath.Join(base, "coffin", "logs")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		safe := strings.NewReplacer(" ", "_", "/", "_", ":", "_", ".", "_").Replace(c.AgentName)
		path = filepath.Join(dir, fmt.Sprintf("%s_%s.log", safe, time.Now().Format("20060102_150405")))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	c.logMu.Lock()
	c.logFile = f
	c.logMu.Unlock()
	return nil
}

func (c *Client) logLine(prefix, body string) {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	if c.logFile == nil {
		return
	}
	_, _ = fmt.Fprintf(c.logFile, "%s %s\n", prefix, strings.TrimSpace(body))
}

func (c *Client) emit(ev Event) {
	select {
	case c.Events <- ev:
	case <-c.stopCh:
	case <-c.done:
	}
}

func (c *Client) handshake() {
	var initResp InitializeResponse
	err := c.call(c.ctx, "initialize", InitializeParams{
		ProtocolVersion: ProtocolVersion,
		ClientCapabilities: ClientCapabilities{
			FS:       FileSystemCapability{ReadTextFile: true, WriteTextFile: true},
			Terminal: true,
		},
		ClientInfo: Implementation{Name: "coffin", Title: "Coffin", Version: Version},
	}, &initResp)
	if err != nil {
		if !isStopped(c.stopCh) {
			c.emit(Event{Kind: EventError, Err: fmt.Errorf("initialize failed: %w", err)})
		}
		return
	}
	c.Capabilities = initResp.AgentCapabilities

	if c.SessionID == "" {
		var resp NewSessionResponse
		err = c.call(c.ctx, "session/new", NewSessionParams{
			CWD:        c.ProjectRoot,
			MCPServers: []McpServer{},
		}, &resp)
		if err != nil {
			if !isStopped(c.stopCh) {
				hint := ""
				if strings.Contains(strings.ToLower(err.Error()), "auth") || strings.Contains(strings.ToLower(err.Error()), "login") {
					hint = " (run the agent's login command first)"
				}
				c.emit(Event{Kind: EventError, Err: fmt.Errorf("session/new failed: %w%s", err, hint)})
			}
			return
		}
		c.SessionID = resp.SessionID
		c.Modes = resp.Modes
	} else {
		if !c.Capabilities.LoadSession {
			c.emit(Event{Kind: EventError, Err: fmt.Errorf("%s does not support resuming sessions", c.AgentName)})
			return
		}
		var resp LoadSessionResponse
		err = c.call(c.ctx, "session/load", LoadSessionParams{
			CWD:        c.ProjectRoot,
			MCPServers: []McpServer{},
			SessionID:  c.SessionID,
		}, &resp)
		if err != nil {
			if !isStopped(c.stopCh) {
				c.emit(Event{Kind: EventError, Err: fmt.Errorf("session/load failed: %w", err)})
			}
			return
		}
		c.Modes = resp.Modes
	}
	if c.Modes != nil {
		c.emit(Event{Kind: EventModes, Modes: c.Modes, ModeID: c.Modes.CurrentModeID})
	}
	c.emit(Event{Kind: EventReady, SessionID: c.SessionID})
}

func isStopped(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (c *Client) readLoop() {
	defer func() {
		c.failPending(errors.New("agent connection closed"))
		var exitErr error
		if c.cmd != nil {
			waitErr := c.cmd.Wait()
			if c.stderrDone != nil {
				select {
				case <-c.stderrDone:
				case <-time.After(500 * time.Millisecond):
				}
			}
			stderrText, _ := c.stderrBuf.snapshot()
			stderrText = strings.TrimSpace(lastLines(stderrText, 8))
			if waitErr != nil && !isStopped(c.stopCh) {
				if stderrText != "" {
					exitErr = fmt.Errorf("%w: %s", waitErr, stderrText)
				} else {
					exitErr = waitErr
				}
			}
		}
		// Emit exit before closing done; stopCh unblocks immediately if caller stopped us.
		c.emit(Event{Kind: EventExit, Err: exitErr})
		c.doneOnce.Do(func() { close(c.done) })
	}()

	reader := bufio.NewReaderSize(c.stdout, 64*1024)
	for {
		line, err := readLineLimit(reader, maxLineBytes)
		if err != nil {
			return
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		c.logLine("[agent]", string(trimmed))

		if trimmed[0] == '[' {
			var batch []rpcMessage
			if err := json.Unmarshal(trimmed, &batch); err != nil {
				c.logLine("[error]", err.Error())
				continue
			}
			for _, msg := range batch {
				c.routeMessage(msg)
			}
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(trimmed, &msg); err != nil {
			c.logLine("[error]", err.Error())
			continue
		}
		c.routeMessage(msg)
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func readLineLimit(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if len(buf) > 0 && errors.Is(err, io.EOF) {
				return buf, nil
			}
			return nil, err
		}
		buf = append(buf, chunk...)
		if len(buf) > limit {
			return nil, errors.New("json-rpc line exceeds limit")
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

func normalizeID(raw json.RawMessage) string {
	return string(bytes.TrimSpace(raw))
}

func (c *Client) routeMessage(msg rpcMessage) {
	if msg.Method == "" && (len(msg.Result) > 0 || msg.Error != nil) {
		key := normalizeID(msg.ID)
		if ch, ok := c.pending.LoadAndDelete(key); ok {
			ch.(chan rpcMessage) <- msg
		}
		return
	}
	if msg.Method == "" {
		return
	}
	// Preserve exact wire ordering for session/update notifications.
	if msg.Method == "session/update" {
		c.handleIncoming(msg)
		return
	}
	// Blocking RPC requests (permission prompts, fs/*, terminal/*) run concurrently
	// so they never stall the reader loop.
	go c.handleIncoming(msg)
}

func (c *Client) failPending(err error) {
	c.pending.Range(func(k, v any) bool {
		c.pending.Delete(k)
		select {
		case v.(chan rpcMessage) <- rpcMessage{Error: &RPCError{Code: -32000, Message: err.Error()}}:
		default:
		}
		return true
	})
}

func (c *Client) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.logLine("[client]", string(data))
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdin == nil {
		return errors.New("agent stdin closed")
	}
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	id := strconv.FormatInt(c.nextID.Add(1), 10)
	rawID := json.RawMessage(id)
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan rpcMessage, 1)
	c.pending.Store(id, ch)
	if err := c.writeJSON(rpcMessage{JSONRPC: "2.0", ID: rawID, Method: method, Params: rawParams}); err != nil {
		c.pending.Delete(id)
		return err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 && !bytes.Equal(bytes.TrimSpace(resp.Result), []byte("null")) {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.pending.Delete(id)
		return ctx.Err()
	case <-c.stopCh:
		c.pending.Delete(id)
		return errors.New("agent stopped")
	case <-c.done:
		c.pending.Delete(id)
		return errors.New("agent exited")
	}
}

func (c *Client) notify(method string, params any) error {
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.writeJSON(rpcMessage{JSONRPC: "2.0", Method: method, Params: rawParams})
}

// SendPrompt builds content blocks (with @path embedding) and calls session/prompt.
func (c *Client) SendPrompt(ctx context.Context, text string) (PromptResponse, error) {
	blocks := BuildPrompt(c.ProjectRoot, text)
	var resp PromptResponse
	err := c.call(ctx, "session/prompt", PromptParams{
		SessionID: c.SessionID,
		Prompt:    blocks,
	}, &resp)
	return resp, err
}

// Cancel sends the session/cancel notification.
func (c *Client) Cancel() error {
	if c.SessionID == "" {
		return nil
	}
	return c.notify("session/cancel", map[string]any{"sessionId": c.SessionID})
}

// SetMode switches the agent's active session mode.
func (c *Client) SetMode(ctx context.Context, modeID string) error {
	return c.call(ctx, "session/set_mode", map[string]any{
		"sessionId": c.SessionID,
		"modeId":    modeID,
	}, nil)
}

// Stop terminates the agent subprocess tree and any active managed terminals.
func (c *Client) Stop() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	c.cancel()

	c.termMu.Lock()
	for _, t := range c.terminals {
		killProcessGroup(t.cmd)
	}
	c.termMu.Unlock()

	c.writeMu.Lock()
	if c.stdin != nil {
		_ = c.stdin.Close()
		c.stdin = nil
	}
	c.writeMu.Unlock()

	if c.cmd != nil {
		killProcessGroup(c.cmd)
	}

	c.logMu.Lock()
	if c.logFile != nil {
		_ = c.logFile.Close()
		c.logFile = nil
	}
	c.logMu.Unlock()
}

func setProcessGroup(cmd *exec.Cmd) {
	if runtime.GOOS != "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if runtime.GOOS != "windows" {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		time.AfterFunc(1500*time.Millisecond, func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		})
		return
	}
	_ = cmd.Process.Kill()
}

func (c *Client) reply(id json.RawMessage, result any, rpcErr *RPCError) {
	if len(id) == 0 {
		return
	}
	msg := rpcMessage{JSONRPC: "2.0", ID: id}
	if rpcErr != nil {
		msg.Error = rpcErr
	} else {
		if result == nil {
			result = map[string]any{}
		}
		raw, err := json.Marshal(result)
		if err != nil {
			msg.Error = &RPCError{Code: -32603, Message: err.Error()}
		} else {
			msg.Result = raw
		}
	}
	_ = c.writeJSON(msg)
}

func (c *Client) handleIncoming(msg rpcMessage) {
	switch msg.Method {
	case "session/update":
		var params SessionUpdateParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.logLine("[error]", "session/update: "+err.Error())
			return
		}
		c.handleSessionUpdate(params.Update)

	case "session/request_permission":
		var params RequestPermissionParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		tc := c.mergeToolCall(params.ToolCall)
		replyCh := make(chan RequestPermissionOutcome, 1)
		c.emit(Event{
			Kind:      EventPermission,
			PermID:    normalizeID(msg.ID),
			PermOpts:  params.Options,
			ToolCall:  tc,
			PermReply: replyCh,
		})
		select {
		case outcome := <-replyCh:
			c.reply(msg.ID, RequestPermissionResponse{Outcome: outcome}, nil)
		case <-c.stopCh:
			c.reply(msg.ID, RequestPermissionResponse{Outcome: RequestPermissionOutcome{Outcome: "cancelled"}}, nil)
		case <-c.ctx.Done():
			c.reply(msg.ID, RequestPermissionResponse{Outcome: RequestPermissionOutcome{Outcome: "cancelled"}}, nil)
		}

	case "fs/read_text_file":
		var params FSReadParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		content, err := c.readTextFile(params)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		c.reply(msg.ID, map[string]string{"content": content}, nil)

	case "fs/write_text_file":
		var params FSWriteParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		if err := c.writeTextFile(params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		c.reply(msg.ID, map[string]any{}, nil)

	case "terminal/create":
		var params TerminalCreateParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		tid, err := c.terminalCreate(params)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		c.reply(msg.ID, map[string]string{"terminalId": tid}, nil)

	case "terminal/output":
		var params TerminalIDParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		resp, err := c.terminalOutput(params.TerminalID)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		c.reply(msg.ID, resp, nil)

	case "terminal/kill":
		var params TerminalIDParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		c.terminalKill(params.TerminalID)
		c.reply(msg.ID, map[string]any{}, nil)

	case "terminal/wait_for_exit":
		var params TerminalIDParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		status, err := c.terminalWait(params.TerminalID)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		c.reply(msg.ID, status, nil)

	case "terminal/release":
		var params TerminalIDParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32602, Message: err.Error()})
			return
		}
		c.terminalRelease(params.TerminalID)
		c.reply(msg.ID, map[string]any{}, nil)

	default:
		if len(msg.ID) > 0 {
			c.reply(msg.ID, nil, &RPCError{Code: -32601, Message: "method not found: " + msg.Method})
		}
	}
}

func (c *Client) handleSessionUpdate(raw json.RawMessage) {
	ev, ok := ParseSessionUpdate(raw)
	if !ok {
		return
	}
	if ev.Kind == EventToolCall || ev.Kind == EventToolCallUpdate {
		ev.ToolCall = c.mergeToolCall(ev.ToolCall)
	}
	c.emit(ev)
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

func (c *Client) mergeToolCall(in ToolCall) ToolCall {
	c.toolMu.Lock()
	defer c.toolMu.Unlock()
	cur, ok := c.toolCalls[in.ToolCallID]
	if !ok {
		cur = ToolCall{ToolCallID: in.ToolCallID, Title: "Tool call"}
	}
	if in.Title != "" {
		cur.Title = in.Title
	}
	if in.Kind != "" {
		cur.Kind = in.Kind
	}
	if in.Status != "" {
		cur.Status = in.Status
	}
	if len(in.Content) > 0 {
		cur.Content = in.Content
	}
	if len(in.Locations) > 0 {
		cur.Locations = in.Locations
	}
	if len(in.RawInput) > 0 {
		cur.RawInput = in.RawInput
	}
	if len(in.RawOutput) > 0 {
		cur.RawOutput = in.RawOutput
	}
	c.toolCalls[in.ToolCallID] = cur
	return cur
}

func (c *Client) readTextFile(p FSReadParams) (string, error) {
	resolved, err := ResolveWithinRoot(c.ProjectRoot, p.Path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", err
	}
	text := string(data)
	if p.Line != nil {
		lines := strings.Split(text, "\n")
		start := max(0, *p.Line-1)
		if start >= len(lines) {
			return "", nil
		}
		end := len(lines)
		if p.Limit != nil && *p.Limit >= 0 && start+*p.Limit < end {
			end = start + *p.Limit
		}
		text = strings.Join(lines[start:end], "\n")
	}
	return text, nil
}

func (c *Client) writeTextFile(p FSWriteParams) error {
	resolved, err := ResolveWithinRoot(c.ProjectRoot, p.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return err
	}
	return os.WriteFile(resolved, []byte(p.Content), 0o644)
}

func (c *Client) terminalCreate(p TerminalCreateParams) (string, error) {
	c.termMu.Lock()
	c.termSeq++
	id := fmt.Sprintf("terminal-%d", c.termSeq)
	c.termMu.Unlock()

	cwd := c.ProjectRoot
	if p.CWD != "" {
		resolved, err := ResolveWithinRoot(c.ProjectRoot, p.CWD)
		if err != nil {
			return "", err
		}
		cwd = resolved
	}
	limit := p.OutputByteLimit
	if limit <= 0 {
		limit = defaultTermMaxBuf
	}
	cmd := exec.CommandContext(c.ctx, p.Command, p.Args...)
	cmd.Dir = cwd
	setProcessGroup(cmd)
	env := os.Environ()
	for _, ev := range p.Env {
		env = append(env, ev.Name+"="+ev.Value)
	}
	cmd.Env = env
	buf := &cappedBuffer{limit: limit}
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		return "", err
	}

	mt := &managedTerminal{id: id, cmd: cmd, buf: buf, done: make(chan struct{})}
	c.termMu.Lock()
	c.terminals[id] = mt
	c.termMu.Unlock()

	displayCmd := strings.TrimSpace(p.Command + " " + strings.Join(p.Args, " "))
	c.emit(Event{Kind: EventTerminal, TermID: id, TermCmd: displayCmd})

	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		mt.mu.Lock()
		mt.exitCode = &code
		mt.mu.Unlock()
		close(mt.done)
		out, _ := buf.snapshot()
		c.emit(Event{Kind: EventTerminal, TermID: id, TermCmd: displayCmd, TermOut: out, TermExit: &code})
	}()

	return id, nil
}

func (c *Client) getTerminal(id string) (*managedTerminal, error) {
	c.termMu.Lock()
	defer c.termMu.Unlock()
	t, ok := c.terminals[id]
	if !ok {
		return nil, fmt.Errorf("unknown terminal %q", id)
	}
	return t, nil
}

func (c *Client) terminalOutput(id string) (TerminalOutputResponse, error) {
	t, err := c.getTerminal(id)
	if err != nil {
		return TerminalOutputResponse{}, err
	}
	out, trunc := t.buf.snapshot()
	resp := TerminalOutputResponse{Output: out, Truncated: trunc}
	t.mu.Lock()
	if t.exitCode != nil {
		resp.ExitStatus = &TerminalExitStatus{ExitCode: t.exitCode, Signal: t.signal}
	}
	t.mu.Unlock()
	return resp, nil
}

func (c *Client) terminalKill(id string) {
	t, err := c.getTerminal(id)
	if err != nil {
		return
	}
	killProcessGroup(t.cmd)
}

func (c *Client) terminalWait(id string) (TerminalExitStatus, error) {
	t, err := c.getTerminal(id)
	if err != nil {
		return TerminalExitStatus{}, err
	}
	select {
	case <-t.done:
	case <-c.stopCh:
		return TerminalExitStatus{}, errors.New("agent stopped")
	case <-c.ctx.Done():
		return TerminalExitStatus{}, c.ctx.Err()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return TerminalExitStatus{ExitCode: t.exitCode, Signal: t.signal}, nil
}

func (c *Client) terminalRelease(id string) {
	c.terminalKill(id)
	c.termMu.Lock()
	delete(c.terminals, id)
	c.termMu.Unlock()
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
