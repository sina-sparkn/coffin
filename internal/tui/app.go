// Package tui implements Coffin's Bubble Tea v2 shell combining Toad's ACP
// multi-session workflow with Crush's Charmtone Pantera look & feel.
package tui

import (
	"context"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

type viewMode int

const (
	modeLauncher viewMode = iota
	modeChat
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayPermission
	overlaySessions
	overlayHelp
)

type sessState int

const (
	stateConnecting sessState = iota
	stateIdle
	stateBusy
	stateAsking
	stateExited
)

type session struct {
	id           int
	agent        agents.Agent
	client       *acp.Client
	sessionPK    int64
	title        string
	cwd          string
	state        sessState
	blocks       []*block
	toolIndex    map[string]int
	plan         []acp.PlanEntry
	commands     []acp.AvailableCommand
	modes        *acp.SessionModeState
	currentMode  string
	usageUsed    int
	usageSize    int
	usageCost    *acp.Cost
	terminals    map[string]string
	streaming    bool
	thinking     bool
	followBottom bool
	vp           viewport.Model
	dirty        bool
}

// Messages emitted by background goroutines.
type acpEventMsg struct {
	sessionID int
	ev        acp.Event
}
type promptDoneMsg struct {
	sessionID int
	stop      string
	err       error
}
type shellDoneMsg struct {
	sessionID int
	blockIdx  int
	output    string
	exitCode  int
}
type filesIndexedMsg struct {
	files []string
}
type noticeMsg string

type slashItem struct {
	name string
	desc string
	hint string
}

var builtinCommands = []slashItem{
	{name: "help", desc: "Show keybindings and commands"},
	{name: "new", desc: "Open Agent Store to start another session"},
	{name: "sessions", desc: "Resume a saved SQLite session"},
	{name: "rename", desc: "Rename current session", hint: "<title>"},
	{name: "mode", desc: "Switch or list agent modes", hint: "[id]"},
	{name: "clear", desc: "Clear local conversation view"},
	{name: "thoughts", desc: "Toggle agent reasoning blocks"},
	{name: "close", desc: "Close current session tab"},
	{name: "quit", desc: "Exit coffin"},
}

// Model is the single Bubble Tea v2 model driving Coffin.
type Model struct {
	theme        styles.Theme
	cwd          string
	branch       string
	db           *store.DB
	promptHist   *store.History
	shellHist    *store.History
	histIdx      int
	width        int
	height       int
	mode         viewMode
	overlay      overlayKind
	sidebarOpen  bool
	showThoughts bool
	notice       string
	md           *glamour.TermRenderer

	// Launcher state
	catalog        []agents.Agent
	filteredAgents []agents.Agent
	launcherFilter textinput.Model
	launcherCursor int

	// Active sessions
	sessions  []*session
	activeIdx int
	nextSess  int

	// Prompt editor & completions
	input     textarea.Model
	files     []string
	atActive  bool
	atMatches []string
	atCursor  int
	slActive  bool
	slMatches []slashItem
	slCursor  int

	// Overlays
	permQueue     []*permRequest
	savedSessions []store.Session
	sessCursor    int

	initialAgent *agents.Agent
}

// Options configures the TUI at startup.
type Options struct {
	CWD          string
	DB           *store.DB
	InitialAgent *agents.Agent
}

// New constructs a Coffin TUI model.
func New(opts Options) Model {
	cwd := opts.CWD
	if cwd == "" {
		cwd = "."
	}
	t := styles.Default()

	lf := textinput.New()
	lf.Placeholder = "Search agents or type :command acp ..."
	lf.Focus()

	ta := textarea.New()
	ta.Placeholder = "Ask the agent… (@file, /cmd, !shell)"
	ta.ShowLineNumbers = false
	ta.SetHeight(3)
	ta.Focus()
	ta.CharLimit = 0

	cat := agents.Catalog()
	m := Model{
		theme:          t,
		cwd:            cwd,
		branch:         detectGitBranch(cwd),
		db:             opts.DB,
		promptHist:     store.LoadHistory(cwd, "prompt"),
		shellHist:      store.LoadHistory(cwd, "shell"),
		histIdx:        -1,
		width:          100,
		height:         30,
		mode:           modeLauncher,
		showThoughts:   true,
		catalog:        cat,
		filteredAgents: cat,
		launcherFilter: lf,
		input:          ta,
		initialAgent:   opts.InitialAgent,
	}
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{indexFilesCmd(m.cwd)}
	if m.initialAgent != nil {
		cmds = append(cmds, func() tea.Msg { return startAgentMsg{agent: *m.initialAgent} })
	}
	return tea.Batch(cmds...)
}

type startAgentMsg struct {
	agent     agents.Agent
	resumeID  string
	sessionPK int64
	title     string
	cwd       string
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.md = newMarkdownRenderer(m.chatWidth())
		m.resizeViewports()
		return m, nil

	case filesIndexedMsg:
		m.files = msg.files
		return m, nil

	case noticeMsg:
		m.notice = string(msg)
		return m, nil

	case startAgentMsg:
		return m.launchSession(msg.agent, msg.resumeID, msg.sessionPK, msg.title, msg.cwd)

	case acpEventMsg:
		return m.handleACPEvent(msg.sessionID, msg.ev)

	case promptDoneMsg:
		return m.handlePromptDone(msg)

	case shellDoneMsg:
		if s := m.findSession(msg.sessionID); s != nil && msg.blockIdx < len(s.blocks) {
			b := s.blocks[msg.blockIdx]
			b.text = msg.output
			code := msg.exitCode
			b.exitCode = &code
			s.dirty = true
			m.refreshViewport(s)
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	// Pass other messages to active input widget.
	var cmd tea.Cmd
	if m.mode == modeLauncher && m.overlay == overlayNone {
		m.launcherFilter, cmd = m.launcherFilter.Update(msg)
		m.filterCatalog()
	} else if m.overlay == overlayNone && m.mode == modeChat {
		m.input, cmd = m.input.Update(msg)
		m.updateCompletions()
	}
	return m, cmd
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		m.stopAll()
		return m, tea.Quit
	}

	// Modal overlays capture all keys first.
	switch m.overlay {
	case overlayPermission:
		return m.handlePermissionKey(key)
	case overlaySessions:
		return m.handleSessionsKey(key)
	case overlayHelp:
		if key == "esc" || key == "f1" || key == "enter" || key == "q" {
			m.overlay = overlayNone
		}
		return m, nil
	}

	// Global shortcuts.
	switch key {
	case "f1":
		m.overlay = overlayHelp
		return m, nil
	case "ctrl+r":
		m.openSessionsModal()
		return m, nil
	case "ctrl+n":
		m.mode = modeLauncher
		m.launcherFilter.Focus()
		return m, nil
	case "ctrl+d":
		if m.mode == modeChat {
			m.sidebarOpen = !m.sidebarOpen
			m.md = newMarkdownRenderer(m.chatWidth())
			m.resizeViewports()
		}
		return m, nil
	}

	if m.mode == modeLauncher {
		return m.handleLauncherKey(msg)
	}
	return m.handleChatKey(msg)
}

func (m Model) handleLauncherKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		if len(m.sessions) > 0 {
			m.mode = modeChat
			m.input.Focus()
			return m, nil
		}
		m.stopAll()
		return m, tea.Quit
	case "up", "ctrl+p":
		if m.launcherCursor > 0 {
			m.launcherCursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.launcherCursor < len(m.filteredAgents)-1 {
			m.launcherCursor++
		}
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.launcherFilter.Value())
		if strings.HasPrefix(val, ":") && len(val) > 1 {
			a := agents.Custom(strings.TrimSpace(val[1:]))
			m.launcherFilter.SetValue("")
			m.filterCatalog()
			return m.launchSession(a, "", 0, "", m.cwd)
		}
		if len(m.filteredAgents) > 0 && m.launcherCursor < len(m.filteredAgents) {
			a := m.filteredAgents[m.launcherCursor]
			return m.launchSession(a, "", 0, "", m.cwd)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.launcherFilter, cmd = m.launcherFilter.Update(msg)
	m.filterCatalog()
	return m, cmd
}

func (m *Model) filterCatalog() {
	q := strings.ToLower(strings.TrimSpace(m.launcherFilter.Value()))
	if q == "" || strings.HasPrefix(q, ":") {
		m.filteredAgents = m.catalog
		if m.launcherCursor >= len(m.filteredAgents) {
			m.launcherCursor = 0
		}
		return
	}
	var out []agents.Agent
	for _, a := range m.catalog {
		hay := strings.ToLower(a.Name + " " + a.ShortName + " " + a.Identity + " " + a.Description)
		if strings.Contains(hay, q) {
			out = append(out, a)
		}
	}
	m.filteredAgents = out
	m.launcherCursor = 0
}

func (m Model) handleChatKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	s := m.activeSession()

	// Tab switching.
	switch key {
	case "ctrl+[":
		m.switchTab(-1)
		return m, nil
	case "ctrl+]":
		m.switchTab(1)
		return m, nil
	case "ctrl+w":
		return m.closeActiveSession()
	case "pgup":
		if s != nil {
			s.followBottom = false
			s.vp.PageUp()
		}
		return m, nil
	case "pgdown":
		if s != nil {
			s.vp.PageDown()
			if s.vp.AtBottom() {
				s.followBottom = true
			}
		}
		return m, nil
	}
	if strings.HasPrefix(key, "alt+") && len(key) == 5 && key[4] >= '1' && key[4] <= '9' {
		idx := int(key[4] - '1')
		if idx < len(m.sessions) {
			m.activeIdx = idx
			m.notice = ""
		}
		return m, nil
	}

	// Completion popups capture navigation keys.
	if m.atActive && len(m.atMatches) > 0 {
		switch key {
		case "up":
			if m.atCursor > 0 {
				m.atCursor--
			}
			return m, nil
		case "down":
			if m.atCursor < len(m.atMatches)-1 {
				m.atCursor++
			}
			return m, nil
		case "tab", "enter":
			m.acceptAtCompletion(m.atMatches[m.atCursor])
			return m, nil
		case "esc":
			m.atActive = false
			return m, nil
		}
	}
	if m.slActive && len(m.slMatches) > 0 {
		switch key {
		case "up":
			if m.slCursor > 0 {
				m.slCursor--
			}
			return m, nil
		case "down":
			if m.slCursor < len(m.slMatches)-1 {
				m.slCursor++
			}
			return m, nil
		case "tab":
			m.input.SetValue("/" + m.slMatches[m.slCursor].name + " ")
			m.slActive = false
			return m, nil
		case "esc":
			m.slActive = false
			return m, nil
		}
	}

	switch key {
	case "esc":
		if s != nil && s.state == stateBusy && s.client != nil {
			_ = s.client.Cancel()
			m.notice = "cancelling turn…"
		}
		return m, nil

	case "alt+enter", "ctrl+j":
		m.input.InsertString("\n")
		m.updateCompletions()
		return m, nil

	case "enter":
		text := strings.TrimSpace(m.input.Value())
		if text == "" {
			return m, nil
		}
		m.input.Reset()
		m.atActive = false
		m.slActive = false
		m.histIdx = -1
		return m.submitInput(text)

	case "up":
		if m.input.Line() == 0 && strings.TrimSpace(m.input.Value()) == "" {
			m.recallHistory(-1)
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.updateCompletions()
	return m, cmd
}

func (m *Model) recallHistory(delta int) {
	items := m.promptHist.Items()
	if len(items) == 0 {
		return
	}
	if m.histIdx == -1 {
		m.histIdx = len(items) - 1
	} else {
		m.histIdx += delta
	}
	if m.histIdx < 0 {
		m.histIdx = 0
	}
	if m.histIdx >= len(items) {
		m.histIdx = -1
		m.input.Reset()
		return
	}
	m.input.SetValue(items[m.histIdx])
}

func (m Model) handlePermissionKey(key string) (tea.Model, tea.Cmd) {
	if len(m.permQueue) == 0 {
		m.overlay = overlayNone
		return m, nil
	}
	p := m.permQueue[0]
	var chosen *acp.PermissionOption
	switch key {
	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
		}
		return m, nil
	case "down", "j":
		if p.cursor < len(p.opts)-1 {
			p.cursor++
		}
		return m, nil
	case "enter":
		if len(p.opts) > 0 {
			opt := p.opts[p.cursor]
			chosen = &opt
		}
	case "a":
		chosen = findPermByKind(p.opts, "allow_once")
	case "A":
		chosen = findPermByKind(p.opts, "allow_always")
	case "r":
		chosen = findPermByKind(p.opts, "reject_once")
	case "R":
		chosen = findPermByKind(p.opts, "reject_always")
	case "esc":
		m.resolvePermission(acp.RequestPermissionOutcome{Outcome: "cancelled"})
		return m, nil
	}
	if chosen != nil {
		m.resolvePermission(acp.RequestPermissionOutcome{Outcome: "selected", OptionID: chosen.OptionID})
	}
	return m, nil
}

func findPermByKind(opts []acp.PermissionOption, kind string) *acp.PermissionOption {
	for i := range opts {
		if opts[i].Kind == kind {
			return &opts[i]
		}
	}
	return nil
}

func (m *Model) resolvePermission(outcome acp.RequestPermissionOutcome) {
	p := m.permQueue[0]
	m.permQueue = m.permQueue[1:]
	select {
	case p.reply <- outcome:
	default:
	}
	if s := m.findSession(p.sessionIdx); s != nil && s.state == stateAsking {
		s.state = stateBusy
	}
	if len(m.permQueue) == 0 {
		m.overlay = overlayNone
	}
}

func (m *Model) openSessionsModal() {
	if m.db == nil {
		m.notice = "session store unavailable"
		return
	}
	list, err := m.db.ListSessions(40)
	if err != nil {
		m.notice = "failed to load sessions: " + err.Error()
		return
	}
	m.savedSessions = list
	m.sessCursor = 0
	m.overlay = overlaySessions
}

func (m Model) handleSessionsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.overlay = overlayNone
		return m, nil
	case "up", "k":
		if m.sessCursor > 0 {
			m.sessCursor--
		}
		return m, nil
	case "down", "j":
		if m.sessCursor < len(m.savedSessions)-1 {
			m.sessCursor++
		}
		return m, nil
	case "enter":
		if len(m.savedSessions) == 0 {
			return m, nil
		}
		sel := m.savedSessions[m.sessCursor]
		a, ok := agents.Find(sel.AgentIdentity)
		if !ok {
			if sel.Command != "" {
				a = agents.Custom(sel.Command)
				a.Name = sel.Agent
				a.Identity = sel.AgentIdentity
			} else {
				m.notice = "unknown agent command for session"
				m.overlay = overlayNone
				return m, nil
			}
		}
		cwd := sel.CWD
		if cwd == "" {
			cwd = m.cwd
		}
		m.overlay = overlayNone
		return m.launchSession(a, sel.AgentSessionID, sel.ID, sel.Title, cwd)
	}
	return m, nil
}

func (m Model) launchSession(a agents.Agent, resumeID string, sessionPK int64, title, cwd string) (tea.Model, tea.Cmd) {
	if cwd == "" {
		cwd = m.cwd
	}
	if title == "" {
		title = a.ShortName
	}
	m.nextSess++
	sid := m.nextSess
	vp := viewport.New(viewport.WithWidth(m.chatWidth()), viewport.WithHeight(m.chatHeight()))

	c := acp.NewClient(cwd, a.Name, a.Command, resumeID)
	s := &session{
		id:           sid,
		agent:        a,
		client:       c,
		sessionPK:    sessionPK,
		title:        title,
		cwd:          cwd,
		state:        stateConnecting,
		toolIndex:    make(map[string]int),
		terminals:    make(map[string]string),
		followBottom: true,
		vp:           vp,
	}
	s.blocks = append(s.blocks, &block{
		kind: blockSystem,
		text: fmt.Sprintf("Connecting to %s (%s) in %s…", a.Name, a.Command, cwd),
	})
	m.sessions = append(m.sessions, s)
	m.activeIdx = len(m.sessions) - 1
	m.mode = modeChat
	m.notice = ""
	m.input.Focus()
	m.refreshViewport(s)

	if err := c.Start(); err != nil {
		s.state = stateExited
		s.blocks = append(s.blocks, &block{kind: blockError, text: err.Error()})
		m.refreshViewport(s)
		return m, nil
	}
	return m, waitACPEvent(sid, c.Events)
}

func waitACPEvent(sessionID int, ch <-chan acp.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return acpEventMsg{sessionID: sessionID, ev: acp.Event{Kind: acp.EventExit}}
		}
		return acpEventMsg{sessionID: sessionID, ev: ev}
	}
}

func (m Model) handleACPEvent(sessionID int, ev acp.Event) (tea.Model, tea.Cmd) {
	s := m.findSession(sessionID)
	if s == nil {
		return m, nil
	}

	switch ev.Kind {
	case acp.EventReady:
		s.state = stateIdle
		s.blocks = append(s.blocks, &block{kind: blockSystem, text: fmt.Sprintf("Ready • session %s", ev.SessionID)})
		if m.db != nil && s.client.Capabilities.LoadSession && s.sessionPK == 0 {
			if pk, err := m.db.CreateSession(s.title, s.agent.Name, s.agent.Identity, ev.SessionID, s.cwd, s.agent.Command); err == nil {
				s.sessionPK = pk
			}
		} else if m.db != nil && s.sessionPK != 0 {
			_ = m.db.TouchSession(s.sessionPK, false)
		}

	case acp.EventUserChunk:
		s.streaming = false
		s.thinking = false
		s.blocks = append(s.blocks, &block{kind: blockUser, text: ev.Text})

	case acp.EventThoughtChunk:
		s.streaming = false
		if s.thinking && len(s.blocks) > 0 && s.blocks[len(s.blocks)-1].kind == blockThought {
			s.blocks[len(s.blocks)-1].text += ev.Text
		} else {
			s.blocks = append(s.blocks, &block{kind: blockThought, text: ev.Text})
			s.thinking = true
		}

	case acp.EventAgentChunk:
		s.thinking = false
		if s.streaming && len(s.blocks) > 0 && s.blocks[len(s.blocks)-1].kind == blockAgent {
			s.blocks[len(s.blocks)-1].text += ev.Text
		} else {
			s.blocks = append(s.blocks, &block{kind: blockAgent, text: ev.Text})
			s.streaming = true
		}

	case acp.EventToolCall, acp.EventToolCallUpdate:
		s.streaming = false
		s.thinking = false
		if idx, ok := s.toolIndex[ev.ToolCall.ToolCallID]; ok {
			s.blocks[idx].toolCall = ev.ToolCall
		} else {
			s.toolIndex[ev.ToolCall.ToolCallID] = len(s.blocks)
			s.blocks = append(s.blocks, &block{kind: blockTool, toolCall: ev.ToolCall})
		}

	case acp.EventPlan:
		s.plan = ev.Plan

	case acp.EventCommands:
		s.commands = ev.Commands

	case acp.EventModes:
		s.modes = ev.Modes
		s.currentMode = ev.ModeID

	case acp.EventMode:
		s.currentMode = ev.ModeID

	case acp.EventUsage:
		s.usageUsed = ev.Used
		s.usageSize = ev.Size
		s.usageCost = ev.Cost

	case acp.EventPermission:
		s.state = stateAsking
		m.permQueue = append(m.permQueue, &permRequest{
			sessionIdx: sessionID,
			opts:       ev.PermOpts,
			toolCall:   ev.ToolCall,
			reply:      ev.PermReply,
		})
		m.overlay = overlayPermission

	case acp.EventTerminal:
		status := "running"
		if ev.TermExit != nil {
			status = fmt.Sprintf("exit %d", *ev.TermExit)
		}
		s.terminals[ev.TermID] = fmt.Sprintf("%s (%s)", ev.TermCmd, status)

	case acp.EventError:
		s.blocks = append(s.blocks, &block{kind: blockError, text: ev.Err.Error()})
		if s.state == stateConnecting {
			s.state = stateExited
		}

	case acp.EventExit:
		s.state = stateExited
		msg := "Agent exited."
		if ev.Err != nil {
			msg = "Agent exited: " + ev.Err.Error()
		}
		s.blocks = append(s.blocks, &block{kind: blockSystem, text: msg})
		m.refreshViewport(s)
		return m, nil
	}

	s.dirty = true
	m.refreshViewport(s)
	return m, waitACPEvent(sessionID, s.client.Events)
}

func (m Model) handlePromptDone(msg promptDoneMsg) (tea.Model, tea.Cmd) {
	s := m.findSession(msg.sessionID)
	if s == nil {
		return m, nil
	}
	s.streaming = false
	s.thinking = false
	if s.state != stateExited {
		s.state = stateIdle
	}
	if msg.err != nil {
		s.blocks = append(s.blocks, &block{kind: blockError, text: msg.err.Error()})
	} else if msg.stop != "" && msg.stop != "end_turn" {
		s.blocks = append(s.blocks, &block{kind: blockSystem, text: "turn ended: " + msg.stop})
	}
	m.refreshViewport(s)
	return m, nil
}

func (m Model) submitInput(text string) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}

	// Built-in slash commands.
	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd := strings.TrimPrefix(fields[0], "/")
		arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
		switch cmd {
		case "help":
			m.overlay = overlayHelp
			return m, nil
		case "new":
			m.mode = modeLauncher
			m.launcherFilter.Focus()
			return m, nil
		case "sessions":
			m.openSessionsModal()
			return m, nil
		case "clear":
			s.blocks = nil
			s.toolIndex = make(map[string]int)
			m.refreshViewport(s)
			return m, nil
		case "thoughts":
			m.showThoughts = !m.showThoughts
			m.refreshViewport(s)
			m.notice = fmt.Sprintf("thoughts: %v", m.showThoughts)
			return m, nil
		case "rename":
			if arg != "" {
				s.title = arg
				if m.db != nil && s.sessionPK != 0 {
					_ = m.db.RenameSession(s.sessionPK, arg)
				}
				m.notice = "renamed session to " + arg
			}
			return m, nil
		case "mode":
			if arg == "" {
				if s.modes == nil || len(s.modes.AvailableModes) == 0 {
					m.notice = "agent exposes no modes"
					return m, nil
				}
				var names []string
				for _, md := range s.modes.AvailableModes {
					names = append(names, md.ID)
				}
				s.blocks = append(s.blocks, &block{kind: blockSystem, text: "Modes: " + strings.Join(names, ", ") + " (current: " + s.currentMode + ")"})
				m.refreshViewport(s)
				return m, nil
			}
			go func(c *acp.Client, id string) { _ = c.SetMode(context.Background(), id) }(s.client, arg)
			s.currentMode = arg
			return m, nil
		case "close":
			return m.closeActiveSession()
		case "quit", "exit":
			m.stopAll()
			return m, tea.Quit
		}
		// Unknown slash command falls through to the agent itself.
	}

	// Shell mode (!cmd or $cmd).
	if strings.HasPrefix(text, "!") || strings.HasPrefix(text, "$") {
		shellCmd := strings.TrimSpace(text[1:])
		if shellCmd == "" {
			return m, nil
		}
		m.shellHist.Append(shellCmd)
		idx := len(s.blocks)
		s.blocks = append(s.blocks, &block{kind: blockShell, cmd: shellCmd})
		s.followBottom = true
		m.refreshViewport(s)
		return m, runShellCmd(s.id, idx, s.cwd, shellCmd)
	}

	if s.state != stateIdle {
		m.notice = "agent is not ready yet"
		return m, nil
	}

	m.promptHist.Append(text)
	if m.db != nil && s.sessionPK != 0 {
		_ = m.db.TouchSession(s.sessionPK, true)
	}
	s.streaming = false
	s.thinking = false
	s.state = stateBusy
	s.blocks = append(s.blocks, &block{kind: blockUser, text: text})
	s.followBottom = true
	m.notice = ""
	m.refreshViewport(s)

	sid := s.id
	client := s.client
	return m, func() tea.Msg {
		resp, err := client.SendPrompt(context.Background(), text)
		return promptDoneMsg{sessionID: sid, stop: resp.StopReason, err: err}
	}
}

func runShellCmd(sessionID, blockIdx int, cwd, command string) tea.Cmd {
	return func() tea.Msg {
		sh, flag := "sh", "-c"
		if runtime.GOOS == "windows" {
			sh, flag = "cmd", "/C"
		}
		cmd := exec.Command(sh, flag, command)
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
			}
		}
		return shellDoneMsg{sessionID: sessionID, blockIdx: blockIdx, output: string(out), exitCode: code}
	}
}

func (m *Model) updateCompletions() {
	val := m.input.Value()
	m.atActive = false
	m.slActive = false

	// Slash command menu only at start of prompt without spaces.
	if strings.HasPrefix(val, "/") && !strings.ContainsAny(val, " \t\n") {
		q := strings.ToLower(strings.TrimPrefix(val, "/"))
		var matches []slashItem
		for _, bc := range builtinCommands {
			if q == "" || strings.Contains(strings.ToLower(bc.name), q) {
				matches = append(matches, bc)
			}
		}
		if s := m.activeSession(); s != nil {
			for _, ac := range s.commands {
				if q == "" || strings.Contains(strings.ToLower(ac.Name), q) {
					hint := ""
					if ac.Input != nil {
						hint = ac.Input.Hint
					}
					matches = append(matches, slashItem{name: ac.Name, desc: ac.Description, hint: hint})
				}
			}
		}
		if len(matches) > 0 {
			m.slActive = true
			m.slMatches = matches
			if m.slCursor >= len(matches) {
				m.slCursor = 0
			}
		}
		return
	}

	// @file picker matches the last token if it begins with '@'.
	if idx := strings.LastIndexAny(val, " \t\n"); idx+1 < len(val) && val[idx+1] == '@' {
		q := strings.ToLower(val[idx+2:])
		var matches []string
		for _, f := range m.files {
			if q == "" || strings.Contains(strings.ToLower(f), q) {
				matches = append(matches, f)
				if len(matches) >= 8 {
					break
				}
			}
		}
		if len(matches) > 0 {
			m.atActive = true
			m.atMatches = matches
			if m.atCursor >= len(matches) {
				m.atCursor = 0
			}
		}
	}
}

func (m *Model) acceptAtCompletion(path string) {
	val := m.input.Value()
	idx := strings.LastIndexAny(val, " \t\n")
	replacement := "@" + path + " "
	if strings.Contains(path, " ") {
		replacement = `@"` + path + `" `
	}
	m.input.SetValue(val[:idx+1] + replacement)
	m.atActive = false
}

func indexFilesCmd(root string) tea.Cmd {
	return func() tea.Msg {
		var files []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				switch name {
				case ".git", "node_modules", "dist", "build", ".venv", "__pycache__", "target":
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			files = append(files, rel)
			if len(files) >= 5000 {
				return fs.SkipAll
			}
			return nil
		})
		return filesIndexedMsg{files: files}
	}
}

func (m *Model) activeSession() *session {
	if len(m.sessions) == 0 || m.activeIdx < 0 || m.activeIdx >= len(m.sessions) {
		return nil
	}
	return m.sessions[m.activeIdx]
}

func (m *Model) findSession(id int) *session {
	for _, s := range m.sessions {
		if s.id == id {
			return s
		}
	}
	return nil
}

func (m *Model) switchTab(delta int) {
	if len(m.sessions) <= 1 {
		return
	}
	m.activeIdx = (m.activeIdx + delta + len(m.sessions)) % len(m.sessions)
	m.notice = ""
}

func (m Model) closeActiveSession() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}
	if s.client != nil {
		s.client.Stop()
	}
	m.sessions = append(m.sessions[:m.activeIdx], m.sessions[m.activeIdx+1:]...)
	if len(m.sessions) == 0 {
		m.activeIdx = 0
		m.mode = modeLauncher
		m.launcherFilter.Focus()
	} else if m.activeIdx >= len(m.sessions) {
		m.activeIdx = len(m.sessions) - 1
	}
	return m, nil
}

func (m *Model) stopAll() {
	for _, s := range m.sessions {
		if s.client != nil {
			s.client.Stop()
		}
	}
}

func (m *Model) sidebarWidth() int {
	if !m.sidebarOpen || m.width < 88 {
		return 0
	}
	return min(32, max(24, m.width/4))
}

func (m *Model) chatWidth() int {
	sw := m.sidebarWidth()
	if sw > 0 {
		return max(32, m.width-sw-3)
	}
	return max(32, m.width-2)
}

func (m *Model) chatHeight() int {
	// header(1) + tabs(1) + separator(1) + input(3) + footer(1) + padding(1)
	return max(6, m.height-8)
}

func (m *Model) resizeViewports() {
	cw := m.chatWidth()
	ch := m.chatHeight()
	m.input.SetWidth(max(20, cw-6))
	for _, s := range m.sessions {
		s.vp.SetWidth(cw)
		s.vp.SetHeight(ch)
		m.refreshViewport(s)
	}
}

func (m *Model) refreshViewport(s *session) {
	w := m.chatWidth()
	var parts []string
	for _, b := range s.blocks {
		rendered := b.render(m.theme, w, m.md, m.showThoughts)
		if rendered != "" {
			parts = append(parts, rendered)
		}
	}
	s.vp.SetContent(strings.Join(parts, "\n\n"))
	if s.followBottom {
		s.vp.GotoBottom()
	}
	s.dirty = false
}

// View renders the entire Bubble Tea v2 screen.
func (m Model) View() tea.View {
	var body string
	switch m.overlay {
	case overlayPermission:
		if len(m.permQueue) > 0 {
			body = renderPermissionModal(m.theme, m.permQueue[0], m.width, m.height)
		}
	case overlaySessions:
		body = renderSessionsModal(m.theme, m.savedSessions, m.sessCursor, m.width, m.height)
	case overlayHelp:
		body = renderHelpModal(m.theme, m.width, m.height)
	default:
		if m.mode == modeLauncher {
			body = m.viewLauncher()
		} else {
			body = m.viewChat()
		}
	}

	v := tea.NewView(body)
	v.AltScreen = true
	v.WindowTitle = m.windowTitle()
	return v
}

func (m Model) windowTitle() string {
	s := m.activeSession()
	if s == nil {
		return "coffin"
	}
	switch s.state {
	case stateAsking:
		return "(!) " + s.title + " — coffin"
	case stateBusy:
		return "● " + s.title + " — coffin"
	default:
		return s.title + " — coffin"
	}
}

func (m Model) viewLauncher() string {
	t := m.theme
	var lines []string
	lines = append(lines, t.RenderHeader(m.width, prettyDir(m.cwd)+" • f1 help"))
	lines = append(lines, "")
	lines = append(lines, "  "+t.Gradient("COFFIN")+" "+t.Muted.Render("— Universal ACP Agent Shell"))
	lines = append(lines, "  "+m.launcherFilter.View())
	lines = append(lines, t.SectionLine.Render("  "+strings.Repeat(styles.SectionRule, max(10, m.width-4))))
	lines = append(lines, "")

	maxRows := max(6, m.height-11)
	start := 0
	if m.launcherCursor >= maxRows {
		start = m.launcherCursor - maxRows + 1
	}
	end := min(len(m.filteredAgents), start+maxRows)
	for i := start; i < end; i++ {
		a := m.filteredAgents[i]
		prefix := "  "
		nameStyle := t.Subtle
		if i == m.launcherCursor {
			prefix = t.Key.Render("▸ ")
			nameStyle = lipgloss.NewStyle().Foreground(t.FgBase).Bold(true)
		}
		avail := t.Muted.Render("not on PATH")
		if a.Available() {
			avail = t.IconSuccess.Render("✓ ready")
		}
		rec := ""
		if a.Recommended {
			rec = " " + t.BadgePrimary.Render("TOP")
		}
		row := fmt.Sprintf("  %s%-24s %s  %s%s", prefix, nameStyle.Render(a.Name), avail, t.Muted.Render(a.Command), rec)
		lines = append(lines, row)
	}
	if len(m.filteredAgents) == 0 {
		lines = append(lines, t.Muted.Render("  No matching agents. Tip: type :<command> to run any custom ACP agent."))
	}
	lines = append(lines, "")
	footer := "enter launch • :cmd custom acp • ctrl+r resume • f1 help • ctrl+c quit"
	if len(m.sessions) > 0 {
		footer = "esc back to chat • " + footer
	}
	lines = append(lines, "  "+t.Muted.Render(footer))
	return strings.Join(lines, "\n")
}

func (m Model) viewChat() string {
	t := m.theme
	s := m.activeSession()
	if s == nil {
		return m.viewLauncher()
	}

	// Header metadata (Crush style).
	var meta []string
	meta = append(meta, prettyDir(s.cwd))
	if m.branch != "" {
		meta = append(meta, m.branch)
	}
	if s.currentMode != "" {
		meta = append(meta, s.currentMode)
	}
	if s.usageSize > 0 {
		pct := float64(s.usageUsed) / float64(s.usageSize) * 100
		meta = append(meta, fmt.Sprintf("%.0f%%", pct))
	}
	toggle := "ctrl+d open"
	if m.sidebarOpen {
		toggle = "ctrl+d close"
	}
	meta = append(meta, toggle)
	header := t.RenderHeader(m.width, strings.Join(meta, " • "))

	// Multi-session tabs bar.
	var tabs []string
	for i, ss := range m.sessions {
		icon := ""
		switch ss.state {
		case stateBusy:
			icon = " ●"
		case stateAsking:
			icon = " ?"
		case stateConnecting:
			icon = " …"
		case stateExited:
			icon = " ×"
		}
		label := fmt.Sprintf("%d:%s%s", i+1, ss.title, icon)
		if i == m.activeIdx {
			tabs = append(tabs, t.TabActive.Render(label))
		} else {
			tabs = append(tabs, t.TabInactive.Render(label))
		}
	}
	tabBar := strings.Join(tabs, " ")

	// Main pane + optional Crush sidebar.
	cw := m.chatWidth()
	mainPane := lipgloss.NewStyle().Width(cw).Render(s.vp.View())
	if sw := m.sidebarWidth(); sw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, mainPane, " ", m.viewSidebar(s, sw))
	}

	// Optional completion popup right above prompt.
	popup := m.viewCompletionPopup(cw)

	// Crush prompt gutter (green '>' normal, purple '!' shell).
	val := m.input.Value()
	isShell := strings.HasPrefix(val, "!") || strings.HasPrefix(val, "$")
	gutter := t.PromptNormalIcon.Render() + "\n" + t.PromptNormalDots.Render() + "\n" + t.PromptNormalDots.Render()
	if isShell {
		gutter = t.PromptShellIcon.Render() + "\n" + t.PromptShellDots.Render() + "\n" + t.PromptShellDots.Render()
	}
	promptRow := lipgloss.JoinHorizontal(lipgloss.Top, gutter, m.input.View())

	// Footer status bar.
	status := "idle"
	switch s.state {
	case stateConnecting:
		status = "connecting…"
	case stateBusy:
		status = "thinking… (esc cancel)"
	case stateAsking:
		status = "awaiting approval"
	case stateExited:
		status = "exited"
	}
	footerLeft := t.Muted.Render(fmt.Sprintf("%s • %s", s.agent.Name, status))
	footerRight := t.Muted.Render("ctrl+n new • ctrl+r sessions • f1 help")
	if m.notice != "" {
		footerRight = t.BadgeWarn.Render(m.notice)
	}
	gap := max(1, m.width-lipgloss.Width(footerLeft)-lipgloss.Width(footerRight))
	footer := footerLeft + strings.Repeat(" ", gap) + footerRight

	sep := t.SectionLine.Render(strings.Repeat(styles.SectionRule, m.width))
	parts := []string{header, tabBar, mainPane}
	if popup != "" {
		parts = append(parts, popup)
	}
	parts = append(parts, sep, promptRow, footer)
	return strings.Join(parts, "\n")
}

func (m Model) viewSidebar(s *session, width int) string {
	t := m.theme
	inner := width - 4
	var lines []string
	lines = append(lines, t.SectionTitle.Render("SESSION"))
	lines = append(lines, t.Subtle.Render(s.agent.Name))
	if s.currentMode != "" {
		lines = append(lines, t.Muted.Render("mode: "+s.currentMode))
	}
	if s.usageSize > 0 {
		pct := float64(s.usageUsed) / float64(s.usageSize) * 100
		lines = append(lines, t.Muted.Render(fmt.Sprintf("ctx: %.1fk / %.1fk (%.0f%%)", float64(s.usageUsed)/1000, float64(s.usageSize)/1000, pct)))
	}
	if s.usageCost != nil {
		lines = append(lines, t.Muted.Render(fmt.Sprintf("cost: %.4f %s", s.usageCost.Amount, s.usageCost.Currency)))
	}

	if len(s.plan) > 0 {
		lines = append(lines, "")
		lines = append(lines, t.SectionTitle.Render("PLAN"))
		for _, p := range s.plan {
			var ic string
			st := t.PlanPending
			switch p.Status {
			case "completed":
				ic = t.IconSuccess.Render(styles.TodoDone)
				st = t.PlanDone
			case "in_progress":
				ic = t.IconPending.Render(styles.TodoProgress)
				st = t.PlanActive
			default:
				ic = t.Muted.Render(styles.TodoPending)
			}
			txt := p.Content
			if len(txt) > inner-2 {
				txt = txt[:max(1, inner-3)] + "…"
			}
			lines = append(lines, ic+" "+st.Render(txt))
		}
	}

	if len(s.terminals) > 0 {
		lines = append(lines, "")
		lines = append(lines, t.SectionTitle.Render("TERMINALS"))
		for id, desc := range s.terminals {
			lines = append(lines, t.Muted.Render(id+": "+desc))
		}
	}

	return t.SidebarBox.Width(width).Height(m.chatHeight()).Render(strings.Join(lines, "\n"))
}

func (m Model) viewCompletionPopup(width int) string {
	t := m.theme
	if m.atActive && len(m.atMatches) > 0 {
		var rows []string
		for i, f := range m.atMatches {
			if i == m.atCursor {
				rows = append(rows, t.Key.Render("▸ ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(f))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(f))
			}
		}
		return t.SidebarBox.Width(min(width, 64)).Render(strings.Join(rows, "\n"))
	}
	if m.slActive && len(m.slMatches) > 0 {
		var rows []string
		limit := min(8, len(m.slMatches))
		for i := 0; i < limit; i++ {
			c := m.slMatches[i]
			line := "/" + c.name
			if c.hint != "" {
				line += " " + c.hint
			}
			if i == m.slCursor {
				rows = append(rows, t.Key.Render("▸ ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(line)+"  "+t.Muted.Render(c.desc))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(line)+"  "+t.Muted.Render(c.desc))
			}
		}
		return t.SidebarBox.Width(min(width, 78)).Render(strings.Join(rows, "\n"))
	}
	return ""
}

