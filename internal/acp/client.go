package acp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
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

	termPolicyMu       sync.Mutex
	terminalPolicy     string          // "ask" (default), "session" (non-danger), "always"
	termSessionAllowed map[string]bool // exact command+cwd+env+scriptHash entries approved for this session

	stateMu         sync.Mutex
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
	c.stateMu.Lock()
	c.Capabilities = initResp.AgentCapabilities
	c.AgentInfo = initResp.AgentInfo
	c.AuthMethods = initResp.AuthMethods
	caps := c.Capabilities
	c.stateMu.Unlock()

	var setupCommands []AvailableCommand
	var modes *SessionModeState
	var models *SessionModelState
	var thoughtLevels *SessionThoughtState
	var configOpts []ConfigOption
	var tierName string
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
		modes = resp.Modes
		models = resp.Models
		configOpts = resp.ConfigOptions
		tierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
	} else if caps.CanResumeSession() {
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
		modes = resp.Modes
		models = resp.Models
		configOpts = resp.ConfigOptions
		tierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
	} else {
		if !caps.CanLoadSession() {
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
		modes = resp.Modes
		models = resp.Models
		configOpts = resp.ConfigOptions
		tierName = extractAntigravityTier(resp.Meta)
		setupCommands = resp.AvailableCommands
	}
	c.stateMu.Lock()
	c.Modes = modes
	c.Models = models
	c.ConfigOptions = configOpts
	c.TierName = tierName
	if len(configOpts) > 0 {
		if c.Models == nil {
			c.Models, c.modelConfigID = modelStateFromConfigOptions(configOpts)
		} else if _, cfgID := modelStateFromConfigOptions(configOpts); cfgID != "" {
			c.modelConfigID = cfgID
		}
		if c.Modes == nil {
			c.Modes, c.modeConfigID = modeStateFromConfigOptions(configOpts)
		} else if _, cfgID := modeStateFromConfigOptions(configOpts); cfgID != "" {
			c.modeConfigID = cfgID
		}
		c.ThoughtLevels, c.thoughtConfigID = thoughtStateFromConfigOptions(configOpts)
	}
	modes = c.Modes
	models = c.Models
	thoughtLevels = c.ThoughtLevels
	modeCfgID := c.modeConfigID
	modelCfgID := c.modelConfigID
	thoughtCfgID := c.thoughtConfigID
	c.stateMu.Unlock()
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
	if modes != nil {
		c.emit(Event{Kind: EventModes, Modes: modes, ModeID: modes.CurrentModeID, ConfigID: modeCfgID})
	}
	if models != nil {
		c.emit(Event{Kind: EventModels, Models: models, ModelID: models.CurrentModelID, ConfigID: modelCfgID})
	}
	if thoughtLevels != nil {
		c.emit(Event{Kind: EventThoughtLevels, ThoughtLevels: thoughtLevels, ThoughtLevel: thoughtLevels.CurrentLevelID, ConfigID: thoughtCfgID})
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
	c.stateMu.Lock()
	cfgID := c.modeConfigID
	c.stateMu.Unlock()
	if cfgID != "" {
		var resp SetConfigOptionResponse
		err := c.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": c.SessionID,
			"configId":  cfgID,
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
	c.stateMu.Lock()
	cfgID := c.modelConfigID
	c.stateMu.Unlock()
	if cfgID != "" {
		var resp SetConfigOptionResponse
		err := c.call(ctx, "session/set_config_option", map[string]any{
			"sessionId": c.SessionID,
			"configId":  cfgID,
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
	c.stateMu.Lock()
	cfgID := c.thoughtConfigID
	c.stateMu.Unlock()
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
	c.stateMu.Lock()
	canClose := c.Capabilities.CanCloseSession()
	c.stateMu.Unlock()
	if c.SessionID == "" || !canClose {
		return nil
	}
	return c.call(ctx, "session/close", map[string]any{"sessionId": c.SessionID}, nil)
}

// ForkSession forks the current session via session/fork when supported.
func (c *Client) ForkSession(ctx context.Context, cwd string) (string, error) {
	c.stateMu.Lock()
	canFork := c.Capabilities.CanForkSession()
	c.stateMu.Unlock()
	if c.SessionID == "" || !canFork {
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
	var pending []Event
	c.stateMu.Lock()
	c.ConfigOptions = opts
	if ms, cfgID := modelStateFromConfigOptions(opts); ms != nil {
		c.Models = ms
		c.modelConfigID = cfgID
		pending = append(pending, Event{Kind: EventModels, Models: ms, ModelID: ms.CurrentModelID, ConfigID: cfgID})
	}
	if modes, cfgID := modeStateFromConfigOptions(opts); modes != nil {
		c.Modes = modes
		c.modeConfigID = cfgID
		pending = append(pending, Event{Kind: EventModes, Modes: modes, ModeID: modes.CurrentModeID, ConfigID: cfgID})
	}
	if ts, cfgID := thoughtStateFromConfigOptions(opts); ts != nil {
		c.ThoughtLevels = ts
		c.thoughtConfigID = cfgID
		pending = append(pending, Event{Kind: EventThoughtLevels, ThoughtLevels: ts, ThoughtLevel: ts.CurrentLevelID, ConfigID: cfgID})
	}
	c.stateMu.Unlock()
	for _, ev := range pending {
		c.emit(ev)
	}
}

// Stop terminates the agent subprocess tree and any active managed terminals concurrently.
func (c *Client) Stop() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	c.cancel()

	c.termMu.Lock()
	terms := make([]*managedTerminal, 0, len(c.terminals))
	for _, t := range c.terminals {
		terms = append(terms, t)
	}
	c.termMu.Unlock()

	c.writeMu.Lock()
	if c.stdin != nil {
		_ = c.stdin.Close()
		c.stdin = nil
	}
	c.writeMu.Unlock()

	var wg sync.WaitGroup
	for _, t := range terms {
		wg.Add(1)
		go func(mt *managedTerminal) {
			defer wg.Done()
			killProcessGroup(mt.cmd, mt.done)
		}(t)
	}
	if c.cmd != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			killProcessGroup(c.cmd, c.procDone)
		}()
	}
	wg.Wait()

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
	if p == "ask" {
		c.termSessionAllowed = nil
	}
}

func needsShellQuote(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '"' || r == '\'' {
			return true
		}
	}
	return false
}

func (c *Client) formatTerminalCommand(p TerminalCreateParams) string {
	parts := make([]string, 0, 1+len(p.Args))
	if needsShellQuote(p.Command) {
		parts = append(parts, strconv.Quote(p.Command))
	} else {
		parts = append(parts, p.Command)
	}
	for _, a := range p.Args {
		if needsShellQuote(a) {
			parts = append(parts, strconv.Quote(a))
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

func formatSortedEnv(env []EnvVariable) []string {
	if len(env) == 0 {
		return nil
	}
	out := make([]string, 0, len(env))
	for _, e := range env {
		out = append(out, e.Name+"="+e.Value)
	}
	sort.Strings(out)
	return out
}

// scriptFingerprint hashes only executed local scripts (not redirect targets
// or data arguments) so session approval is invalidated if an approved script
// is rewritten while commands like `echo ok > marker` stay approved.
func (c *Client) scriptFingerprint(cwd, command string, args []string) string {
	if c.ProjectRoot == "" {
		return ""
	}
	candidates := scriptTargetsFromInvocation(command, args)
	if len(candidates) == 0 {
		return ""
	}
	realRoot := realProjectRoot(c.ProjectRoot)
	seen := make(map[string]bool)
	var entries []string
	for _, tok := range candidates {
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		candidate := tok
		if !filepath.IsAbs(candidate) && cwd != "" {
			candidate = filepath.Join(cwd, candidate)
		}
		resolved, err := ResolveWithinRoot(c.ProjectRoot, candidate)
		if err != nil || seen[resolved] {
			continue
		}
		seen[resolved] = true
		info, err := os.Stat(resolved)
		if err != nil || info.IsDir() || info.Size() > maxReadFileBytes {
			continue
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		rel, rerr := filepath.Rel(realRoot, resolved)
		if rerr != nil {
			rel = resolved
		}
		entries = append(entries, rel+":"+hex.EncodeToString(sum[:]))
	}
	if len(entries) == 0 {
		return ""
	}
	sort.Strings(entries)
	h := sha256.Sum256([]byte(strings.Join(entries, "\n")))
	return hex.EncodeToString(h[:])
}

func scriptTargetsFromInvocation(command string, args []string) []string {
	var out []string
	collectExecutedScripts(command, args, 0, &out)
	return out
}

func isWrapperBin(base string) bool {
	switch base {
	case "env", "exec", "command", "time", "nohup", "nice", "sudo", "doas":
		return true
	}
	return false
}

func isShellBin(base string) bool {
	switch base {
	case "sh", "bash", "dash", "zsh", "ash", "ksh":
		return true
	}
	return false
}

func isScriptInterpreter(base string) bool {
	switch base {
	case "python", "python3", "node", "deno", "bun", "ruby", "perl", "php", "lua":
		return true
	}
	return false
}

func isEnvAssignment(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		ch := tok[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || (i > 0 && ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}

func isShortShellCFlag(tok string) bool {
	if len(tok) < 2 || tok[0] != '-' || strings.HasPrefix(tok, "--") {
		return false
	}
	return strings.ContainsRune(tok[1:], 'c')
}

func collectExecutedScripts(command string, args []string, depth int, out *[]string) {
	if depth > 4 {
		return
	}
	cmd := strings.TrimSpace(command)
	rest := args
	for cmd != "" {
		base := strings.ToLower(filepath.Base(cmd))
		if isEnvAssignment(cmd) {
			if len(rest) == 0 {
				return
			}
			cmd, rest = rest[0], rest[1:]
			continue
		}
		if isWrapperBin(base) {
			i := 0
			for i < len(rest) {
				tok := rest[i]
				if tok == "--" {
					i++
					break
				}
				if strings.HasPrefix(tok, "-") {
					// Skip wrapper flags that consume an argument (e.g. nice -n 10, env -u VAR).
					if (base == "nice" && tok == "-n") || (base == "env" && (tok == "-u" || tok == "-C" || tok == "-S")) || (base == "sudo" && tok == "-u") {
						i += 2
						continue
					}
					i++
					continue
				}
				if isEnvAssignment(tok) {
					i++
					continue
				}
				break
			}
			if i >= len(rest) {
				return
			}
			cmd, rest = rest[i], rest[i+1:]
			continue
		}
		break
	}
	if cmd == "" {
		return
	}
	*out = append(*out, cmd)
	base := strings.ToLower(filepath.Base(cmd))
	switch {
	case isShellBin(base):
		for i := 0; i < len(rest); i++ {
			tok := rest[i]
			if tok == "--" {
				if i+1 < len(rest) {
					*out = append(*out, rest[i+1])
				}
				return
			}
			if isShortShellCFlag(tok) && i+1 < len(rest) {
				for _, seg := range splitShellSegmentsQuoted(rest[i+1]) {
					words := stripShellRedirects(splitShellWords(seg))
					if len(words) > 0 {
						collectExecutedScripts(words[0], words[1:], depth+1, out)
					}
				}
				return
			}
			if strings.HasPrefix(tok, "-") {
				continue
			}
			*out = append(*out, tok)
			return
		}
	case isScriptInterpreter(base):
		for i := 0; i < len(rest); i++ {
			tok := rest[i]
			if tok == "--" {
				if i+1 < len(rest) {
					*out = append(*out, rest[i+1])
				}
				return
			}
			// Inline code execution (-c, -e, -m) has no script file argument.
			if tok == "-c" || tok == "-e" || tok == "-m" || tok == "--eval" {
				return
			}
			if strings.HasPrefix(tok, "-") {
				continue
			}
			if (base == "deno" || base == "bun") && tok == "run" {
				continue
			}
			*out = append(*out, tok)
			return
		}
	}
}

func splitShellSegmentsQuoted(s string) []string {
	var segs []string
	var cur strings.Builder
	var quote byte
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if quote != '\'' && ch == '\\' {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if quote != 0 {
			cur.WriteByte(ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == ';' || ch == '&' || ch == '|' || ch == '\n' {
			// Preserve fd redirections like >&2, 2>&1, &>, >| inside the segment.
			if ch == '&' && (cur.Len() > 0 && (cur.String()[cur.Len()-1] == '>' || cur.String()[cur.Len()-1] == '<')) {
				cur.WriteByte(ch)
				continue
			}
			if ch == '&' && i+1 < len(s) && s[i+1] == '>' {
				cur.WriteByte(ch)
				continue
			}
			if ch == '|' && cur.Len() > 0 && cur.String()[cur.Len()-1] == '>' {
				cur.WriteByte(ch)
				continue
			}
			if seg := strings.TrimSpace(cur.String()); seg != "" {
				segs = append(segs, seg)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if seg := strings.TrimSpace(cur.String()); seg != "" {
		segs = append(segs, seg)
	}
	return segs
}

func splitShellWords(s string) []string {
	var words []string
	var cur strings.Builder
	hasWord := false
	var quote byte
	escaped := false
	flush := func() {
		if hasWord {
			words = append(words, cur.String())
			cur.Reset()
			hasWord = false
		}
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			hasWord = true
			escaped = false
			continue
		}
		if quote != '\'' && ch == '\\' {
			escaped = true
			hasWord = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				cur.WriteByte(ch)
				hasWord = true
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			hasWord = true
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			flush()
			continue
		}
		if ch == '>' || ch == '<' {
			// Keep fd prefixes like 2> or &> attached to the operator token.
			curStr := cur.String()
			isPrefix := curStr == "&" || (len(curStr) > 0 && allDigits(curStr))
			if !isPrefix {
				flush()
			}
			cur.WriteByte(ch)
			hasWord = true
			for i+1 < len(s) && (s[i+1] == '>' || s[i+1] == '<' || s[i+1] == '&' || s[i+1] == '|') {
				i++
				cur.WriteByte(s[i])
			}
			flush()
			continue
		}
		cur.WriteByte(ch)
		hasWord = true
	}
	flush()
	return words
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isRedirectOperator(tok string) bool {
	if tok == "" {
		return false
	}
	if strings.HasPrefix(tok, "&>") || strings.HasPrefix(tok, ">") || strings.HasPrefix(tok, "<") {
		return true
	}
	// Match numeric fd prefixes like 2>, 1>>, 0<, 2>&1.
	i := 0
	for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
		i++
	}
	return i > 0 && i < len(tok) && (tok[i] == '>' || tok[i] == '<')
}

func stripShellRedirects(words []string) []string {
	out := make([]string, 0, len(words))
	for i := 0; i < len(words); i++ {
		tok := words[i]
		if isRedirectOperator(tok) {
			// Standalone operator consumes the following redirect target token.
			if tok == ">" || tok == ">>" || tok == "<" || tok == "<<" || tok == "<<<" ||
				tok == "<>" || tok == ">|" || tok == "&>" || tok == "&>>" ||
				tok == ">&" || tok == "<&" ||
				strings.HasSuffix(tok, ">") || strings.HasSuffix(tok, "<") ||
				strings.HasSuffix(tok, ">&") || strings.HasSuffix(tok, "<&") {
				i++
			}
			continue
		}
		out = append(out, tok)
	}
	return out
}

func (c *Client) confirmSensitiveWrite(msgID json.RawMessage, p FSWriteParams) (bool, error) {
	resolved, err := ResolveWithinRoot(c.ProjectRoot, p.Path)
	if err != nil {
		return false, err
	}
	rel := p.Path
	if r, rerr := filepath.Rel(realProjectRoot(c.ProjectRoot), resolved); rerr == nil {
		rel = r
	}
	sensitive, reason := isSensitiveWritePath(rel)
	if !sensitive {
		return true, nil
	}
	replyCh := make(chan RequestPermissionOutcome, 1)
	c.emit(Event{
		Kind:   EventPermission,
		PermID: "fswrite-" + normalizeID(msgID),
		PermOpts: []PermissionOption{
			{OptionID: "allow_once", Name: "Allow write once", Kind: "allow_once"},
			{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
		},
		ToolCall: ToolCall{
			ToolCallID: "fswrite-" + normalizeID(msgID),
			Title:      "Write sensitive file: " + rel,
			Kind:       "edit",
			RawInput: map[string]any{
				"path": rel,
				"risk": string(DangerHigh) + " (" + reason + ")",
			},
		},
		PermReply: replyCh,
	})
	select {
	case outcome := <-replyCh:
		return outcome.Outcome == "selected" && outcome.OptionID == "allow_once", nil
	case <-c.stopCh:
		return false, errors.New("agent stopped")
	case <-c.ctx.Done():
		return false, c.ctx.Err()
	}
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
	fullCmd := c.formatTerminalCommand(p)
	sortedEnv := formatSortedEnv(p.Env)
	scriptHash := c.scriptFingerprint(cwd, p.Command, p.Args)
	exactKey := fullCmd + "\x00" + cwd + "\x00" + strings.Join(sortedEnv, "\x00") + "\x00" + scriptHash
	dangerLevel, dangerReason := ClassifyCommand(p.Command, p.Args)

	c.termPolicyMu.Lock()
	allowed := c.terminalPolicy == "always" || c.termSessionAllowed[exactKey]
	c.termPolicyMu.Unlock()
	if allowed {
		return true, nil
	}

	rawInput := map[string]any{
		"command": fullCmd,
		"cwd":     cwd,
		"risk":    string(dangerLevel) + " (" + dangerReason + ")",
	}
	if len(sortedEnv) > 0 {
		rawInput["env"] = strings.Join(sortedEnv, ", ")
	}
	replyCh := make(chan RequestPermissionOutcome, 1)
	c.emit(Event{
		Kind:   EventPermission,
		PermID: "term-" + normalizeID(msgID),
		PermOpts: []PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "allow_session", Name: "Allow this command for session", Kind: "allow_session"},
			{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
		},
		ToolCall: ToolCall{
			ToolCallID: "term-" + normalizeID(msgID),
			Title:      "Run terminal command: " + fullCmd,
			Kind:       "execute",
			RawInput:   rawInput,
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
			if c.termSessionAllowed == nil {
				c.termSessionAllowed = make(map[string]bool)
			}
			c.termSessionAllowed[exactKey] = true
			c.termPolicyMu.Unlock()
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
		ok, err := c.confirmSensitiveWrite(msg.ID, params)
		if err != nil {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
			return
		}
		if !ok {
			c.reply(msg.ID, nil, &RPCError{Code: -32000, Message: "sensitive file write rejected by user"})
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
	if ev.Kind == EventModels || ev.Kind == EventModel || ev.Kind == EventModes || ev.Kind == EventMode || ev.Kind == EventThoughtLevels {
		c.stateMu.Lock()
		switch ev.Kind {
		case EventModels:
			c.Models = ev.Models
			if ev.ConfigID != "" {
				c.modelConfigID = ev.ConfigID
			}
		case EventModel:
			if c.Models != nil {
				c.Models.CurrentModelID = ev.ModelID
			}
		case EventModes:
			c.Modes = ev.Modes
			if ev.ConfigID != "" {
				c.modeConfigID = ev.ConfigID
			}
		case EventMode:
			if c.Modes != nil {
				c.Modes.CurrentModeID = ev.ModeID
			}
		case EventThoughtLevels:
			c.ThoughtLevels = ev.ThoughtLevels
			if ev.ConfigID != "" {
				c.thoughtConfigID = ev.ConfigID
			}
		}
		c.stateMu.Unlock()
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
