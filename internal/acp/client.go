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
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Version                 = "0.2.0"
	maxLineBytes            = 10 * 1024 * 1024 // matches Toad's 10 MiB stdout limit
	defaultTermMaxBuf       = 256 * 1024
	maxStderrBuf            = 64 * 1024
	maxConcurrentRequests   = 16
	defaultHandshakeTimeout = 30 * time.Second
)

// Client manages one ACP agent session over line-delimited JSON-RPC 2.0.
type Client struct {
	ProjectRoot      string
	AgentName        string
	Command          string
	SessionID        string
	HandshakeTimeout time.Duration
	Events           chan Event
	// OnBeforeWrite is optionally invoked before fs/write_text_file overwrites
	// a project file, providing the pre-write snapshot for revert/diff panels.
	OnBeforeWrite func(path string, existed bool, oldContent, newContent string)
	// OnTerminalPolicyAlways is invoked when the user chooses "allow_always"
	// on a terminal/create confirmation dialog so the frontend can persist it.
	OnTerminalPolicyAlways func()

	termPolicyMu     sync.Mutex
	terminalPolicy   string // "ask" (default), "session", "always"
	termSessionAllow bool

	Capabilities    AgentCapabilities
	AgentInfo       *Implementation
	TierName        string
	Modes           *SessionModeState
	Models          *SessionModelState
	ThoughtLevels   *SessionThoughtState
	ConfigOptions   []ConfigOption
	modelConfigID   string
	modeConfigID    string
	thoughtConfigID string
	AuthMethods     []AuthMethod

	cmdMu              sync.Mutex
	commands           []AvailableCommand
	commandsFromUpdate bool
	resumedVia         string

	ctx        context.Context
	cancel     context.CancelFunc
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	stderr     io.ReadCloser
	stderrBuf  *cappedBuffer
	stderrDone chan struct{}
	procDone   chan struct{}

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

	reqSem chan struct{}

	stopCh   chan struct{}
	stopOnce sync.Once
	done     chan struct{}
	doneOnce sync.Once
}

// NewClient constructs an ACP Client for a subprocess command.
func NewClient(projectRoot, agentName, command, resumeSessionID string) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	return &Client{
		ProjectRoot:      projectRoot,
		AgentName:        agentName,
		Command:          command,
		SessionID:        resumeSessionID,
		HandshakeTimeout: defaultHandshakeTimeout,
		Events:           make(chan Event, 512),
		ctx:              ctx,
		cancel:           cancel,
		stderrBuf:        &cappedBuffer{limit: maxStderrBuf},
		toolCalls:        make(map[string]ToolCall),
		terminals:        make(map[string]*managedTerminal),
		reqSem:           make(chan struct{}, maxConcurrentRequests),
		stopCh:           make(chan struct{}),
		done:             make(chan struct{}),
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
			_ = stdin.Close()
			return err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			_ = stdin.Close()
			_ = stdout.Close()
			return err
		}
		if err := cmd.Start(); err != nil {
			_ = stdin.Close()
			_ = stdout.Close()
			_ = stderr.Close()
			return fmt.Errorf("start %s: %w", c.AgentName, err)
		}
		c.cmd = cmd
		c.stdin = stdin
		c.stdout = stdout
		c.stderr = stderr
		c.stderrDone = make(chan struct{})
		c.procDone = make(chan struct{})
		// Continuously drain stderr so verbose agents never deadlock on a full pipe.
		go func() {
			defer close(c.stderrDone)
			_, _ = io.Copy(c.stderrBuf, stderr)
		}()
	}

	go c.readLoop()
	go c.handshake()
	return nil
}

func (c *Client) emit(ev Event) {
	select {
	case c.Events <- ev:
	case <-c.stopCh:
	case <-c.done:
	}
}

func (c *Client) handshake() {
	timeout := c.HandshakeTimeout
	if timeout <= 0 {
		timeout = defaultHandshakeTimeout
	}
	hsCtx, hsCancel := context.WithTimeout(c.ctx, timeout)
	defer hsCancel()

	var initResp InitializeResponse
	err := c.call(hsCtx, "initialize", InitializeParams{
		ProtocolVersion: ProtocolVersion,
		ClientCapabilities: ClientCapabilities{
			FS:       FileSystemCapability{ReadTextFile: true, WriteTextFile: true},
			Terminal: true,
		},
		ClientInfo: Implementation{Name: "coffin", Title: "Coffin", Version: Version},
	}, &initResp)
	if err != nil {
		if !isStopped(c.stopCh) {
			msg := fmt.Errorf("initialize failed: %w", err)
			if errors.Is(err, context.DeadlineExceeded) {
				msg = fmt.Errorf("initialize timed out after %s — check that %s speaks ACP on stdio", timeout, c.AgentName)
			}
			c.emit(Event{Kind: EventError, Err: msg})
			c.Stop()
		}
		return
	}
	c.Capabilities = initResp.AgentCapabilities
	c.AgentInfo = initResp.AgentInfo
	c.AuthMethods = initResp.AuthMethods

	var setupCommands []AvailableCommand
	if c.SessionID == "" {
		var resp NewSessionResponse
		err = c.call(hsCtx, "session/new", NewSessionParams{
			CWD:        c.ProjectRoot,
			MCPServers: []McpServer{},
		}, &resp)
		if err != nil {
			if !isStopped(c.stopCh) {
				hint := ""
				lower := strings.ToLower(err.Error())
				if strings.Contains(lower, "auth") || strings.Contains(lower, "login") {
					hint = " (run the agent's login command first)"
				} else if errors.Is(err, context.DeadlineExceeded) {
					hint = fmt.Sprintf(" (timed out after %s)", timeout)
				}
				c.emit(Event{Kind: EventError, Err: fmt.Errorf("session/new failed: %w%s", err, hint)})
				c.Stop()
			}
			return
		}
		c.SessionID = resp.SessionID
		c.Modes = resp.Modes
		c.Models = resp.Models
		c.ConfigOptions = resp.ConfigOptions
		c.TierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
		if len(resp.ConfigOptions) > 0 {
			if c.Models == nil {
				c.Models, c.modelConfigID = modelStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modelStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modelConfigID = cfgID
			}
			if c.Modes == nil {
				c.Modes, c.modeConfigID = modeStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modeStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modeConfigID = cfgID
			}
			c.ThoughtLevels, c.thoughtConfigID = thoughtStateFromConfigOptions(resp.ConfigOptions)
		}
	} else if c.Capabilities.CanResumeSession() {
		var resp ResumeSessionResponse
		err = c.call(hsCtx, "session/resume", ResumeSessionParams{
			CWD:        c.ProjectRoot,
			MCPServers: []McpServer{},
			SessionID:  c.SessionID,
		}, &resp)
		if err != nil {
			if !isStopped(c.stopCh) {
				c.emit(Event{Kind: EventError, Err: fmt.Errorf("session/resume failed: %w", err)})
				c.Stop()
			}
			return
		}
		if resp.SessionID != "" {
			c.SessionID = resp.SessionID
		}
		c.cmdMu.Lock()
		c.resumedVia = "resume"
		c.cmdMu.Unlock()
		c.Modes = resp.Modes
		c.Models = resp.Models
		c.ConfigOptions = resp.ConfigOptions
		c.TierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
		if len(resp.ConfigOptions) > 0 {
			if c.Models == nil {
				c.Models, c.modelConfigID = modelStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modelStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modelConfigID = cfgID
			}
			if c.Modes == nil {
				c.Modes, c.modeConfigID = modeStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modeStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modeConfigID = cfgID
			}
			c.ThoughtLevels, c.thoughtConfigID = thoughtStateFromConfigOptions(resp.ConfigOptions)
		}
	} else {
		if !c.Capabilities.CanLoadSession() {
			c.emit(Event{Kind: EventError, Err: fmt.Errorf("%s does not support resuming sessions", c.AgentName)})
			c.Stop()
			return
		}
		var resp LoadSessionResponse
		err = c.call(hsCtx, "session/load", LoadSessionParams{
			CWD:        c.ProjectRoot,
			MCPServers: []McpServer{},
			SessionID:  c.SessionID,
		}, &resp)
		if err != nil {
			if !isStopped(c.stopCh) {
				c.emit(Event{Kind: EventError, Err: fmt.Errorf("session/load failed: %w", err)})
				c.Stop()
			}
			return
		}
		c.cmdMu.Lock()
		c.resumedVia = "load"
		c.cmdMu.Unlock()
		c.Modes = resp.Modes
		c.Models = resp.Models
		c.ConfigOptions = resp.ConfigOptions
		c.TierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
		if len(resp.ConfigOptions) > 0 {
			if c.Models == nil {
				c.Models, c.modelConfigID = modelStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modelStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modelConfigID = cfgID
			}
			if c.Modes == nil {
				c.Modes, c.modeConfigID = modeStateFromConfigOptions(resp.ConfigOptions)
			} else if _, cfgID := modeStateFromConfigOptions(resp.ConfigOptions); cfgID != "" {
				c.modeConfigID = cfgID
			}
			c.ThoughtLevels, c.thoughtConfigID = thoughtStateFromConfigOptions(resp.ConfigOptions)
		}
	}
	if len(setupCommands) > 0 {
		c.cmdMu.Lock()
		useSetup := !c.commandsFromUpdate
		if useSetup {
			c.commands = setupCommands
		}
		c.cmdMu.Unlock()
		if useSetup {
			c.emit(Event{Kind: EventCommands, Commands: setupCommands})
		}
	}
	if c.Modes != nil {
		c.emit(Event{Kind: EventModes, Modes: c.Modes, ModeID: c.Modes.CurrentModeID, ConfigID: c.modeConfigID})
	}
	if c.Models != nil {
		c.emit(Event{Kind: EventModels, Models: c.Models, ModelID: c.Models.CurrentModelID, ConfigID: c.modelConfigID})
	}
	if c.ThoughtLevels != nil {
		c.emit(Event{Kind: EventThoughtLevels, ThoughtLevels: c.ThoughtLevels, ThoughtLevel: c.ThoughtLevels.CurrentLevelID, ConfigID: c.thoughtConfigID})
	}
	c.emit(Event{Kind: EventReady, SessionID: c.SessionID})
}

func (c *Client) readLoop() {
	defer func() {
		c.failPending(errors.New("agent connection closed"))
		var exitErr error
		if c.cmd != nil {
			waitErr := c.cmd.Wait()
			if c.procDone != nil {
				close(c.procDone)
			}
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
		// Always attempt to deliver EventExit even if stopCh closed (e.g. handshake timeout),
		// falling back non-blockingly only if the frontend stopped draining Events.
		select {
		case c.Events <- Event{Kind: EventExit, Err: exitErr}:
		default:
		}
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
	// Run blocking RPC requests with a bounded worker semaphore so a misbehaving
	// agent cannot spawn unbounded goroutines or stall the reader loop.
	select {
	case c.reqSem <- struct{}{}:
		go func(m rpcMessage) {
			defer func() { <-c.reqSem }()
			c.handleIncoming(m)
		}(msg)
	default:
		if len(msg.ID) > 0 {
			c.reply(msg.ID, nil, &RPCError{Code: -32001, Message: "too many concurrent requests"})
		} else {
			c.logLine("[error]", "dropping incoming notification: worker limit reached")
		}
	}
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

// ResumedVia returns "resume", "load", or "" depending on how the session was opened.
func (c *Client) ResumedVia() string {
	c.cmdMu.Lock()
	defer c.cmdMu.Unlock()
	return c.resumedVia
}

// ListSessions calls ACP session/list with optional cwd filter and pagination cursor.
func (c *Client) ListSessions(ctx context.Context, cwd, cursor string) (ListSessionsResponse, error) {
	var resp ListSessionsResponse
	err := c.call(ctx, "session/list", ListSessionsParams{CWD: cwd, Cursor: cursor}, &resp)
	return resp, err
}

// ListAllSessions fetches up to maxPages pages of sessions from session/list.
func (c *Client) ListAllSessions(ctx context.Context, cwd string, maxPages int) ([]SessionInfo, error) {
	if maxPages <= 0 {
		maxPages = 10
	}
	var out []SessionInfo
	seenCursors := make(map[string]bool)
	cursor := ""
	for page := 0; page < maxPages; page++ {
		resp, err := c.ListSessions(ctx, cwd, cursor)
		if err != nil {
			return out, err
		}
		out = append(out, resp.Sessions...)
		if resp.NextCursor == "" || seenCursors[resp.NextCursor] {
			break
		}
		seenCursors[resp.NextCursor] = true
		cursor = resp.NextCursor
	}
	return out, nil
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

// SetMode switches the agent's active session mode via session/set_mode or
// session/set_config_option when modes came from configOptions.
func (c *Client) SetMode(ctx context.Context, modeID string) error {
	if c.modeConfigID != "" {
		var resp SetConfigOptionResponse
		err := c.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": c.SessionID,
			"configId":  c.modeConfigID,
			"value":     modeID,
		}, &resp)
		if err == nil {
			c.applyConfigOptions(resp.ConfigOptions)
		}
		return err
	}
	return c.call(ctx, "session/set_mode", map[string]any{
		"sessionId": c.SessionID,
		"modeId":    modeID,
	}, nil)
}

// SetModel switches the agent's active model via session/set_config_option
// (ACP v1 standard) or legacy session/set_model.
func (c *Client) SetModel(ctx context.Context, modelID string) error {
	if c.modelConfigID != "" {
		var resp SetConfigOptionResponse
		err := c.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": c.SessionID,
			"configId":  c.modelConfigID,
			"value":     modelID,
		}, &resp)
		if err == nil {
			c.applyConfigOptions(resp.ConfigOptions)
		}
		return err
	}
	return c.call(ctx, "session/set_model", map[string]any{
		"sessionId": c.SessionID,
		"modelId":   modelID,
	}, nil)
}

// SetThoughtLevel switches the agent's thinking/effort level via session/set_config_option.
func (c *Client) SetThoughtLevel(ctx context.Context, levelID string) error {
	cfgID := c.thoughtConfigID
	if cfgID == "" {
		cfgID = "thought_level"
	}
	var resp SetConfigOptionResponse
	err := c.call(ctx, "session/set_config_option", map[string]any{
		"sessionId": c.SessionID,
		"configId":  cfgID,
		"value":     levelID,
	}, &resp)
	if err == nil {
		c.applyConfigOptions(resp.ConfigOptions)
	}
	return err
}

// CloseSession sends session/close when supported by the agent.
func (c *Client) CloseSession(ctx context.Context) error {
	if c.SessionID == "" || !c.Capabilities.CanCloseSession() {
		return nil
	}
	return c.call(ctx, "session/close", map[string]any{"sessionId": c.SessionID}, nil)
}

// ForkSession forks the current session via session/fork when supported.
func (c *Client) ForkSession(ctx context.Context, cwd string) (string, error) {
	if c.SessionID == "" || !c.Capabilities.CanForkSession() {
		return "", errors.New("agent does not support session/fork")
	}
	var resp ForkSessionResponse
	err := c.call(ctx, "session/fork", ForkSessionParams{SessionID: c.SessionID, CWD: cwd}, &resp)
	return resp.SessionID, err
}

func (c *Client) applyConfigOptions(opts []ConfigOption) {
	if len(opts) == 0 {
		return
	}
	c.ConfigOptions = opts
	if ms, cfgID := modelStateFromConfigOptions(opts); ms != nil {
		c.Models = ms
		c.modelConfigID = cfgID
		c.emit(Event{Kind: EventModels, Models: ms, ModelID: ms.CurrentModelID, ConfigID: cfgID})
	}
	if modes, cfgID := modeStateFromConfigOptions(opts); modes != nil {
		c.Modes = modes
		c.modeConfigID = cfgID
		c.emit(Event{Kind: EventModes, Modes: modes, ModeID: modes.CurrentModeID, ConfigID: cfgID})
	}
	if ts, cfgID := thoughtStateFromConfigOptions(opts); ts != nil {
		c.ThoughtLevels = ts
		c.thoughtConfigID = cfgID
		c.emit(Event{Kind: EventThoughtLevels, ThoughtLevels: ts, ThoughtLevel: ts.CurrentLevelID, ConfigID: cfgID})
	}
}

// Stop terminates the agent subprocess tree and any active managed terminals.
func (c *Client) Stop() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	c.cancel()

	c.termMu.Lock()
	for _, t := range c.terminals {
		killProcessGroup(t.cmd, t.done)
	}
	c.termMu.Unlock()

	c.writeMu.Lock()
	if c.stdin != nil {
		_ = c.stdin.Close()
		c.stdin = nil
	}
	c.writeMu.Unlock()

	if c.cmd != nil {
		killProcessGroup(c.cmd, c.procDone)
	}

	c.logMu.Lock()
	if c.logFile != nil {
		_ = c.logFile.Close()
		c.logFile = nil
	}
	c.logMu.Unlock()
}

// Wait blocks until the client's reader loop finishes or ctx expires.
func (c *Client) Wait(ctx context.Context) error {
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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

// SetTerminalPolicy configures confirmation policy for terminal/create
// ("ask", "session", or "always"). Default is "ask".
func (c *Client) SetTerminalPolicy(policy string) {
	c.termPolicyMu.Lock()
	defer c.termPolicyMu.Unlock()
	p := strings.ToLower(strings.TrimSpace(policy))
	if p == "" {
		p = "ask"
	}
	c.terminalPolicy = p
	c.termSessionAllow = p == "session" || p == "always"
}

func (c *Client) formatTerminalCommand(p TerminalCreateParams) string {
	parts := make([]string, 0, 1+len(p.Args))
	parts = append(parts, p.Command)
	for _, a := range p.Args {
		if strings.ContainsAny(a, " \t\n\"'") {
			parts = append(parts, strconv.Quote(a))
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

func (c *Client) confirmTerminalCreate(msgID json.RawMessage, p TerminalCreateParams) (bool, error) {
	if strings.TrimSpace(p.Command) == "" {
		return false, errors.New("empty command")
	}
	cwd := c.ProjectRoot
	if p.CWD != "" {
		resolved, err := ResolveWithinRoot(c.ProjectRoot, p.CWD)
		if err != nil {
			return false, err
		}
		cwd = resolved
	}
	c.termPolicyMu.Lock()
	allowed := c.terminalPolicy == "always" || c.terminalPolicy == "session" || c.termSessionAllow
	c.termPolicyMu.Unlock()
	if allowed {
		return true, nil
	}

	fullCmd := c.formatTerminalCommand(p)
	dangerLevel, dangerReason := ClassifyCommand(p.Command, p.Args)
	replyCh := make(chan RequestPermissionOutcome, 1)
	c.emit(Event{
		Kind:   EventPermission,
		PermID: "term-" + normalizeID(msgID),
		PermOpts: []PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "allow_session", Name: "Allow for session", Kind: "allow_session"},
			{OptionID: "allow_always", Name: "Allow always (save to config)", Kind: "allow_always"},
			{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
		},
		ToolCall: ToolCall{
			ToolCallID: "term-" + normalizeID(msgID),
			Title:      "Run terminal command: " + fullCmd,
			Kind:       "execute",
			RawInput: map[string]any{
				"command": fullCmd,
				"cwd":     cwd,
				"risk":    string(dangerLevel) + " (" + dangerReason + ")",
			},
		},
		PermReply: replyCh,
	})
	select {
	case outcome := <-replyCh:
		if outcome.Outcome != "selected" {
			return false, nil
		}
		switch outcome.OptionID {
		case "allow_once":
			return true, nil
		case "allow_session":
			c.termPolicyMu.Lock()
			c.termSessionAllow = true
			c.termPolicyMu.Unlock()
			return true, nil
		case "allow_always":
			c.termPolicyMu.Lock()
			c.terminalPolicy = "always"
			c.termSessionAllow = true
			c.termPolicyMu.Unlock()
			if c.OnTerminalPolicyAlways != nil {
				c.OnTerminalPolicyAlways()
			}
			return true, nil
		default:
			return false, nil
		}
	case <-c.stopCh:
		return false, errors.New("agent stopped")
	case <-c.ctx.Done():
		return false, c.ctx.Err()
	}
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
		ok, err := c.confirmTerminalCreate(msg.ID, params)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		if !ok {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: "terminal command rejected by user"})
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
	var head struct {
		SessionUpdate string         `json:"sessionUpdate"`
		ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
	}
	if json.Unmarshal(raw, &head) == nil && head.SessionUpdate == "config_option_update" && len(head.ConfigOptions) > 0 {
		c.applyConfigOptions(head.ConfigOptions)
		return
	}
	ev, ok := ParseSessionUpdate(raw)
	if !ok {
		return
	}
	if ev.Kind == EventCommands {
		c.cmdMu.Lock()
		c.commands = ev.Commands
		c.commandsFromUpdate = true
		c.cmdMu.Unlock()
	}
	if ev.Kind == EventToolCall || ev.Kind == EventToolCallUpdate {
		ev.ToolCall = c.mergeToolCall(ev.ToolCall)
	}
	if ev.Kind == EventModels {
		c.Models = ev.Models
		if ev.ConfigID != "" {
			c.modelConfigID = ev.ConfigID
		}
	}
	if ev.Kind == EventModel && c.Models != nil {
		c.Models.CurrentModelID = ev.ModelID
	}
	if ev.Kind == EventModes {
		c.Modes = ev.Modes
		if ev.ConfigID != "" {
			c.modeConfigID = ev.ConfigID
		}
	}
	if ev.Kind == EventMode && c.Modes != nil {
		c.Modes.CurrentModeID = ev.ModeID
	}
	c.emit(ev)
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
