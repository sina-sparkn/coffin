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
	"time"

	"charm.land/bubbles/v2/spinner"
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

// permGrace is how long a new permission dialog ignores approval keys.
const permGrace = 500 * time.Millisecond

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
	busySince    time.Time
	followBottom bool
	vp           viewport.Model
	renderedBody string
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
type modeSetMsg struct {
	sessionID int
	modeID    string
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
type clearNoticeMsg struct {
	seq int
}
type startAgentMsg struct {
	agent     agents.Agent
	resumeID  string
	sessionPK int64
	title     string
	cwd       string
}

type slashItem struct {
	name    string
	desc    string
	hint    string
	builtin bool
}

var builtinCommands = []slashItem{
	{name: "help", desc: "Show keybindings and commands", builtin: true},
	{name: "new", desc: "Open Agent Store to start another session", builtin: true},
	{name: "sessions", desc: "Resume a saved SQLite session", builtin: true},
	{name: "rename", desc: "Rename current session", hint: "<title>", builtin: true},
	{name: "mode", desc: "Switch or list agent modes", hint: "[id]", builtin: true},
	{name: "clear", desc: "Clear local conversation view", builtin: true},
	{name: "thoughts", desc: "Toggle agent reasoning blocks", builtin: true},
	{name: "close", desc: "Close current session tab", builtin: true},
	{name: "quit", desc: "Exit coffin", builtin: true},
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
	histDraft    string
	width        int
	height       int
	mode         viewMode
	overlay      overlayKind
	sidebarOpen  bool
	showThoughts bool
	notice       string
	noticeSeq    int
	md           *glamour.TermRenderer
	spin         spinner.Model
	spinning     bool
	spinFrame    int

	// Left directory finder
	dirs dirFinder

	// Launcher state
	catalog        []agents.Agent
	filteredAgents []agents.Agent
	agentAvail     map[string]bool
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
	Notice       string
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
	lf.Prompt = "> "
	lf.SetStyles(t.TextInputStyles())
	lf.Focus()

	ta := textarea.New()
	ta.Placeholder = "Ask the agent… (@file, /cmd, !shell)"
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.SetHeight(3)
	ta.SetStyles(t.TextareaStyles())
	ta.Focus()
	ta.CharLimit = 0

	cat := agents.Catalog()
	sp := spinner.New(
		spinner.WithSpinner(spinner.Spinner{Frames: []string{"."}, FPS: time.Second / 20}),
		spinner.WithStyle(t.Spinner),
	)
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
		notice:         opts.Notice,
		spin:           sp,
		catalog:        cat,
		filteredAgents: cat,
		agentAvail:     refreshAvailability(cat),
		dirs:           newDirFinder(t, cwd),
		launcherFilter: lf,
		input:          ta,
		initialAgent:   opts.InitialAgent,
	}
	m.md = newMarkdownRenderer(m.chatWidth())
	return m
}

func refreshAvailability(cat []agents.Agent) map[string]bool {
	avail := make(map[string]bool, len(cat))
	for _, a := range cat {
		avail[a.Identity] = a.Available()
	}
	return avail
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{indexFilesCmd(m.cwd)}
	if m.initialAgent != nil {
		cmds = append(cmds, func() tea.Msg { return startAgentMsg{agent: *m.initialAgent} })
	}
	return tea.Batch(cmds...)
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

	case clearNoticeMsg:
		if msg.seq == m.noticeSeq {
			m.notice = ""
		}
		return m, nil

	case startAgentMsg:
		return m.launchSession(msg.agent, msg.resumeID, msg.sessionPK, msg.title, msg.cwd)

	case acpEventMsg:
		return m.handleACPEvent(msg.sessionID, msg.ev)

	case promptDoneMsg:
		return m.handlePromptDone(msg)

	case modeSetMsg:
		s := m.findSession(msg.sessionID)
		if s == nil {
			return m, nil
		}
		if msg.err != nil {
			m.notice = "mode failed: " + msg.err.Error()
			s.blocks = append(s.blocks, &block{kind: blockError, text: "set mode failed: " + msg.err.Error()})
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
			return m, nil
		}
		s.currentMode = msg.modeID
		m.notice = "mode: " + msg.modeID
		return m, nil

	case shellDoneMsg:
		if s := m.findSession(msg.sessionID); s != nil && msg.blockIdx < len(s.blocks) {
			b := s.blocks[msg.blockIdx]
			b.text = msg.output
			code := msg.exitCode
			b.exitCode = &code
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
		}
		return m, nil

	case spinner.TickMsg:
		if !m.hasActiveSpinner() {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		m.spinFrame++
		if s := m.activeSession(); s != nil && (s.state == stateConnecting || s.state == stateBusy) {
			m.applyViewportContent(s)
		}
		return m, cmd

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	var cmd tea.Cmd
	if m.dirs.focused && m.overlay == overlayNone {
		m.dirs.filter, cmd = m.dirs.filter.Update(msg)
		m.dirs.applyFilter()
	} else if m.mode == modeLauncher && m.overlay == overlayNone {
		m.launcherFilter, cmd = m.launcherFilter.Update(msg)
		m.filterCatalog()
	} else if m.overlay == overlayNone && m.mode == modeChat {
		m.input, cmd = m.input.Update(msg)
		m.updateCompletions()
	}
	return m, cmd
}

func (m *Model) setNotice(msg string) tea.Cmd {
	m.notice = msg
	m.noticeSeq++
	seq := m.noticeSeq
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return clearNoticeMsg{seq: seq}
	})
}

func (m *Model) clearNotice() {
	m.notice = ""
	m.noticeSeq++
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		m.stopAll()
		return m, tea.Quit
	}

	switch m.overlay {
	case overlayPermission:
		return m.handlePermissionKey(key)
	case overlaySessions:
		return m.handleSessionsKey(key)
	case overlayHelp:
		if key == "esc" || key == "f1" || key == "ctrl+g" || key == "enter" || key == "q" {
			m.overlay = overlayNone
		}
		return m, nil
	}

	if key == "f1" || key == "ctrl+g" {
		m.overlay = overlayHelp
		return m, nil
	}
	if key == "ctrl+b" {
		m.dirs.open = !m.dirs.open
		if !m.dirs.open {
			m.dirs.focused = false
			m.dirs.filter.Blur()
			m.focusMainInput()
		} else if m.dirWidth() > 0 {
			m.dirs.reload()
		} else {
			m.notice = fmt.Sprintf("terminal too narrow for DIRS (%d cols, need 64+)", m.width)
		}
		m.md = newMarkdownRenderer(m.chatWidth())
		m.resizeViewports()
		return m, nil
	}
	if key == "shift+tab" {
		m.openAndFocusDirs()
		return m, nil
	}
	if key == "ctrl+r" {
		m.openSessionsModal()
		return m, nil
	}

	if m.dirs.focused && m.dirWidth() > 0 {
		return m.handleDirKey(msg)
	}

	if m.mode == modeLauncher {
		return m.handleLauncherKey(msg)
	}

	switch key {
	case "ctrl+n":
		m.agentAvail = refreshAvailability(m.catalog)
		m.mode = modeLauncher
		m.launcherFilter.Focus()
		return m, nil
	case "ctrl+d":
		m.sidebarOpen = !m.sidebarOpen
		m.md = newMarkdownRenderer(m.chatWidth())
		m.resizeViewports()
		return m, nil
	}
	return m.handleChatKey(msg)
}

func (m *Model) focusMainInput() {
	if m.mode == modeLauncher {
		m.launcherFilter.Focus()
		m.input.Blur()
	} else {
		m.input.Focus()
		m.launcherFilter.Blur()
	}
}

func (m *Model) openAndFocusDirs() {
	if m.width < 64 {
		m.notice = fmt.Sprintf("terminal too narrow for DIRS (%d cols, need 64+)", m.width)
		return
	}
	if !m.dirs.open {
		m.dirs.open = true
		m.dirs.reload()
		m.md = newMarkdownRenderer(m.chatWidth())
		m.resizeViewports()
	}
	m.toggleDirFocus()
}

func (m *Model) toggleDirFocus() {
	if m.dirs.focused {
		m.dirs.focused = false
		m.dirs.filter.Blur()
		m.focusMainInput()
	} else {
		m.dirs.focused = true
		m.dirs.reload()
		m.dirs.filter.Focus()
		m.launcherFilter.Blur()
		m.input.Blur()
	}
}

func (m Model) handleDirKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc", "tab":
		m.toggleDirFocus()
		return m, nil
	case "up", "ctrl+p":
		if m.dirs.cursor > 0 {
			m.dirs.cursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.dirs.cursor < len(m.dirs.filtered)-1 {
			m.dirs.cursor++
		}
		return m, nil
	case "backspace", "left":
		if m.dirs.filter.Value() == "" {
			if m.dirs.goUp() {
				return m, m.switchCWD(m.dirs.browse)
			}
			return m, nil
		}
	case "enter":
		target, isDir, ok := m.dirs.selected()
		if !ok {
			return m, nil
		}
		if isDir {
			m.dirs.setBrowse(target)
			return m, m.switchCWD(m.dirs.browse)
		}
		// File selected: attach as @path inside the active project root.
		rel, err := filepath.Rel(m.cwd, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			m.notice = "open file's folder first to @-attach"
			return m, nil
		}
		if m.mode == modeChat {
			token := "@" + rel + " "
			if strings.Contains(rel, " ") {
				token = `@"` + rel + `" `
			}
			m.input.InsertString(token)
			m.toggleDirFocus()
			return m, m.setNotice("attached " + rel)
		}
		return m, m.setNotice("file: " + rel)
	}
	var cmd tea.Cmd
	m.dirs.filter, cmd = m.dirs.filter.Update(msg)
	m.dirs.applyFilter()
	return m, cmd
}

func (m *Model) switchCWD(newDir string) tea.Cmd {
	m.cwd = newDir
	m.branch = detectGitBranch(newDir)
	m.promptHist = store.LoadHistory(newDir, "prompt")
	m.shellHist = store.LoadHistory(newDir, "shell")
	m.histIdx = -1
	m.histDraft = ""
	if m.mode == modeChat {
		return tea.Batch(indexFilesCmd(newDir), m.setNotice("cwd: "+prettyDir(newDir)+" (^n new)"))
	}
	return tea.Batch(indexFilesCmd(newDir), m.setNotice("cwd: "+prettyDir(newDir)))
}

func (m Model) handleLauncherKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "tab":
		m.openAndFocusDirs()
		return m, nil
	case "esc":
		if len(m.sessions) > 0 {
			m.mode = modeChat
			m.input.Focus()
			if s := m.activeSession(); s != nil && s.dirty {
				m.refreshViewport(s)
			}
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
		if strings.HasPrefix(val, ":") {
			cmd := strings.TrimSpace(val[1:])
			if cmd == "" {
				return m, nil
			}
			a := agents.Custom(cmd)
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

	switch key {
	case "ctrl+[":
		m.switchTab(-1)
		return m, nil
	case "ctrl+]":
		m.switchTab(1)
		return m, nil
	case "ctrl+w":
		if strings.TrimSpace(m.input.Value()) == "" {
			return m.closeActiveSession()
		}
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
			if ss := m.activeSession(); ss != nil && ss.dirty {
				m.refreshViewport(ss)
			}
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
			m.resizeViewports()
			return m, nil
		case "esc":
			m.atActive = false
			m.resizeViewports()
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
			sel := m.slMatches[m.slCursor]
			m.input.SetValue("/" + sel.name + " ")
			m.input.CursorEnd()
			m.slActive = false
			m.resizeViewports()
			return m, nil
		case "enter":
			sel := m.slMatches[m.slCursor]
			typed := strings.TrimPrefix(strings.TrimSpace(m.input.Value()), "/")
			if typed != sel.name || sel.hint != "" {
				suffix := ""
				if sel.hint != "" {
					suffix = " "
				}
				m.input.SetValue("/" + sel.name + suffix)
				m.input.CursorEnd()
				m.slActive = false
				m.resizeViewports()
				if sel.hint != "" || !sel.builtin {
					return m, nil
				}
			}
			m.input.Reset()
			m.slActive = false
			m.histIdx = -1
			m.resizeViewports()
			return m.submitInput("/" + sel.name)
		case "esc":
			m.slActive = false
			m.resizeViewports()
			return m, nil
		}
	}

	switch key {
	case "esc":
		if s != nil && s.state == stateBusy && s.client != nil {
			_ = s.client.Cancel()
			return m, m.setNotice("cancelling turn…")
		}
		return m, nil

	case "tab":
		if strings.TrimSpace(m.input.Value()) == "" {
			m.openAndFocusDirs()
			return m, nil
		}

	case "shift+enter", "alt+enter", "ctrl+j":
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
		m.histDraft = ""
		m.resizeViewports()
		return m.submitInput(text)

	case "up":
		if m.input.Line() == 0 && (m.histIdx != -1 || strings.TrimSpace(m.input.Value()) == "") {
			m.recallHistory(-1)
			return m, nil
		}
	case "down":
		if m.histIdx != -1 && m.input.Line() >= m.input.LineCount()-1 {
			m.recallHistory(1)
			return m, nil
		}
	}

	wasPopup := m.atActive || m.slActive
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if msg.String() != "up" && msg.String() != "down" {
		m.histIdx = -1
	}
	m.updateCompletions()
	if (m.atActive || m.slActive) != wasPopup {
		m.resizeViewports()
	}
	return m, cmd
}

func (m *Model) recallHistory(delta int) {
	items := m.promptHist.Items()
	if len(items) == 0 {
		return
	}
	if m.histIdx == -1 {
		if delta >= 0 {
			return
		}
		m.histDraft = m.input.Value()
		m.histIdx = len(items) - 1
	} else {
		next := m.histIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= len(items) {
			m.histIdx = -1
			m.input.SetValue(m.histDraft)
			m.input.CursorEnd()
			m.histDraft = ""
			return
		}
		m.histIdx = next
	}
	m.input.SetValue(items[m.histIdx])
	m.input.CursorEnd()
}

func (m Model) handlePermissionKey(key string) (tea.Model, tea.Cmd) {
	if len(m.permQueue) == 0 {
		m.overlay = overlayNone
		return m, nil
	}
	p := m.permQueue[0]
	// Keys already in flight when the dialog appears must not approve it.
	if (key == "enter" || key == "a" || key == "A") && time.Since(p.shownAt) < permGrace {
		return m, nil
	}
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
	if len(m.permQueue) > 0 {
		m.permQueue[0].shownAt = time.Now()
	}
	select {
	case p.reply <- outcome:
	default:
	}
	if s := m.findSession(p.sessionIdx); s != nil && s.state == stateAsking {
		hasMore := false
		for _, q := range m.permQueue {
			if q.sessionIdx == p.sessionIdx {
				hasMore = true
				break
			}
		}
		if !hasMore {
			s.state = stateBusy
		}
	}
	if len(m.permQueue) == 0 {
		m.overlay = overlayNone
	}
}

func (m *Model) dropPermissionsForSession(sessionID int) {
	var kept []*permRequest
	for _, p := range m.permQueue {
		if p.sessionIdx == sessionID {
			select {
			case p.reply <- acp.RequestPermissionOutcome{Outcome: "cancelled"}:
			default:
			}
			continue
		}
		kept = append(kept, p)
	}
	m.permQueue = kept
	if len(m.permQueue) == 0 && m.overlay == overlayPermission {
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
		busySince:    time.Now(),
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
	m.spinFrame = 0
	return m, tea.Batch(waitACPEvent(sid, c.Events), m.ensureSpinner())
}

func (m *Model) hasActiveSpinner() bool {
	for _, s := range m.sessions {
		if s.state == stateConnecting || s.state == stateBusy {
			return true
		}
	}
	return false
}

func (m *Model) ensureSpinner() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return m.spin.Tick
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
		s.busySince = time.Time{}
		m.resizeViewports()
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
			shownAt:    time.Now(),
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
		s.busySince = time.Time{}
		m.clearNotice()
		m.resizeViewports()
		m.dropPermissionsForSession(sessionID)
		msg := "Agent exited."
		if ev.Err != nil {
			msg = "Agent exited: " + ev.Err.Error()
		}
		s.blocks = append(s.blocks, &block{kind: blockSystem, text: msg})
		if s == m.activeSession() {
			m.refreshViewport(s)
		} else {
			s.dirty = true
		}
		return m, nil
	}

	if s == m.activeSession() && m.mode == modeChat {
		m.refreshViewport(s)
	} else {
		s.dirty = true
	}
	return m, waitACPEvent(sessionID, s.client.Events)
}

func (m Model) handlePromptDone(msg promptDoneMsg) (tea.Model, tea.Cmd) {
	s := m.findSession(msg.sessionID)
	if s == nil {
		return m, nil
	}
	s.streaming = false
	s.thinking = false
	s.busySince = time.Time{}
	if m.notice == "cancelling turn…" {
		m.clearNotice()
	}
	if s.state != stateExited {
		s.state = stateIdle
	}
	m.resizeViewports()
	if msg.err != nil {
		s.blocks = append(s.blocks, &block{kind: blockError, text: msg.err.Error()})
	} else if msg.stop != "" && msg.stop != "end_turn" {
		s.blocks = append(s.blocks, &block{kind: blockSystem, text: "turn ended: " + msg.stop})
	}
	if s == m.activeSession() && m.mode == modeChat {
		m.refreshViewport(s)
	} else {
		s.dirty = true
	}
	return m, nil
}

func (m Model) submitInput(text string) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}

	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd := strings.TrimPrefix(fields[0], "/")
		arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
		switch cmd {
		case "help":
			m.overlay = overlayHelp
			return m, nil
		case "new":
			m.agentAvail = refreshAvailability(m.catalog)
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
				m.notice = "renamed: " + arg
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
			sid := s.id
			client := s.client
			return m, func() tea.Msg {
				return modeSetMsg{sessionID: sid, modeID: arg, err: client.SetMode(context.Background(), arg)}
			}
		case "close":
			return m.closeActiveSession()
		case "quit", "exit":
			m.stopAll()
			return m, tea.Quit
		}
	}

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
		m.notice = "agent is not ready"
		return m, nil
	}

	m.promptHist.Append(text)
	if m.db != nil && s.sessionPK != 0 {
		_ = m.db.TouchSession(s.sessionPK, true)
	}
	s.streaming = false
	s.thinking = false
	s.state = stateBusy
	s.busySince = time.Now()
	m.spinFrame = 0
	m.resizeViewports()
	s.blocks = append(s.blocks, &block{kind: blockUser, text: text})
	s.followBottom = true
	m.clearNotice()
	m.refreshViewport(s)

	sid := s.id
	client := s.client
	return m, tea.Batch(func() tea.Msg {
		resp, err := client.SendPrompt(context.Background(), text)
		return promptDoneMsg{sessionID: sid, stop: resp.StopReason, err: err}
	}, m.ensureSpinner())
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

	if idx := strings.LastIndexAny(val, " \t\n"); idx+1 < len(val) && val[idx+1] == '@' {
		q := strings.ToLower(strings.TrimPrefix(val[idx+2:], `"`))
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
	m.input.CursorEnd()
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
	if s := m.activeSession(); s != nil && s.dirty {
		m.refreshViewport(s)
	}
}

func (m Model) closeActiveSession() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}
	m.dropPermissionsForSession(s.id)
	if s.client != nil {
		s.client.Stop()
	}
	m.sessions = append(m.sessions[:m.activeIdx], m.sessions[m.activeIdx+1:]...)
	if len(m.sessions) == 0 {
		m.activeIdx = 0
		m.agentAvail = refreshAvailability(m.catalog)
		m.mode = modeLauncher
		m.launcherFilter.Focus()
	} else if m.activeIdx >= len(m.sessions) {
		m.activeIdx = len(m.sessions) - 1
	}
	if ss := m.activeSession(); ss != nil && ss.dirty {
		m.refreshViewport(ss)
	}
	return m, nil
}

func (m *Model) stopAll() {
	for _, p := range m.permQueue {
		select {
		case p.reply <- acp.RequestPermissionOutcome{Outcome: "cancelled"}:
		default:
		}
	}
	m.permQueue = nil
	for _, s := range m.sessions {
		if s.client != nil {
			s.client.Stop()
		}
	}
}

func (m *Model) popupLines() int {
	if m.atActive && len(m.atMatches) > 0 {
		return len(m.atMatches) + 2
	}
	if m.slActive && len(m.slMatches) > 0 {
		return min(8, len(m.slMatches)) + 2
	}
	return 0
}

func (m *Model) dirWidth() int {
	if !m.dirs.open || m.width < 64 {
		return 0
	}
	return min(28, max(20, m.width/5))
}

func (m *Model) sidebarWidth() int {
	if !m.sidebarOpen || m.width < 88 {
		return 0
	}
	if m.dirWidth() > 0 && m.width < 116 {
		return 0
	}
	return min(32, max(24, m.width/4))
}

func (m *Model) chatWidth() int {
	w := m.width - 2
	if dw := m.dirWidth(); dw > 0 {
		w -= dw + 1
	}
	if sw := m.sidebarWidth(); sw > 0 {
		w -= sw + 1
	}
	return max(32, w)
}

func (m *Model) chatHeight() int {
	// header(1) + tabs(1) + rounded composer(5) + footer(1) + popup
	return max(4, m.height-8-m.popupLines())
}

func (m *Model) resizeViewports() {
	cw := m.chatWidth()
	ch := m.chatHeight()
	m.input.SetWidth(max(16, m.width-10))
	for _, s := range m.sessions {
		s.vp.SetWidth(cw)
		s.vp.SetHeight(ch)
		if s == m.activeSession() {
			m.refreshViewport(s)
		} else {
			s.dirty = true
		}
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
	s.renderedBody = strings.Join(parts, "\n\n")
	m.applyViewportContent(s)
	s.dirty = false
}

// applyViewportContent appends the inline Crush loading line right where the
// agent will answer, without re-rendering cached Markdown blocks on each tick.
func (m *Model) applyViewportContent(s *session) {
	content := s.renderedBody
	if anim := m.viewLoadingBar(s, 0); anim != "" {
		if content != "" {
			content += "\n\n" + anim
		} else {
			content = anim
		}
	}
	s.vp.SetContent(content)
	if s.followBottom {
		s.vp.GotoBottom()
	}
}

// View renders the entire Bubble Tea v2 screen.
func (m Model) View() tea.View {
	var body string
	switch m.overlay {
	case overlayPermission:
		if len(m.permQueue) > 0 {
			body = renderPermissionModal(m.theme, m.permQueue[0], len(m.permQueue), m.width, m.height)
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
	header := t.RenderHeader(m.width, prettyDir(m.cwd))

	dw := m.dirWidth()
	mainW := m.width - 2
	if dw > 0 {
		mainW = max(32, m.width-dw-3)
	}
	bodyH := max(8, m.height-3)

	readyCount := 0
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			readyCount++
		}
	}
	heroLine := t.Gradient("COFFIN") + "  " + t.Muted.Render(fmt.Sprintf("%d/%d", readyCount, len(m.catalog)))
	hero := t.HeroCard.Width(mainW).Render(heroLine)

	m.launcherFilter.SetWidth(max(12, mainW-6))
	filterBox := t.FilterBox.Width(mainW).Render(m.launcherFilter.View())

	var lines []string
	lines = append(lines, hero, filterBox)

	maxRows := max(3, bodyH-6)
	start := 0
	if m.launcherCursor >= maxRows {
		start = m.launcherCursor - maxRows + 1
	}
	end := min(len(m.filteredAgents), start+maxRows)
	for i := start; i < end; i++ {
		a := m.filteredAgents[i]
		selected := !m.dirs.focused && i == m.launcherCursor
		dot := t.Muted.Render("·")
		if m.agentAvail[a.Identity] {
			dot = t.IconSuccess.Render("●")
		}
		nameText := fmt.Sprintf("%-24s", styles.Truncate(a.Name, 24))
		if selected {
			cmd := t.Muted.Render(styles.Truncate(a.Command, max(8, mainW-34)))
			row := t.Key.Render("▸ ") + dot + " " + nameText + " " + cmd
			lines = append(lines, t.RowSelected.Width(mainW).Render(row))
		} else {
			lines = append(lines, "  "+dot+" "+t.Subtle.Render(nameText))
		}
	}
	if len(m.filteredAgents) == 0 {
		lines = append(lines, t.Muted.Render("  none · type :command"))
	}

	mainPane := lipgloss.NewStyle().Width(mainW).Height(bodyH).Render(strings.Join(lines, "\n"))
	if dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, m.cwd, dw, bodyH), " ", mainPane)
	}

	footer := m.shortcutBar()
	return strings.Join([]string{header, mainPane, footer}, "\n")
}

func (m Model) shortcutBar() string {
	t := m.theme
	if m.notice != "" {
		return " " + t.BadgeWarn.Render(styles.Truncate(m.notice, max(8, m.width-4)))
	}
	hint := func(k, label string) string {
		return t.Key.Render(k) + " " + t.Muted.Render(label)
	}
	items := []string{}
	if len(m.sessions) > 0 {
		items = append(items, hint("esc", "chat"))
	}
	items = append(items,
		hint("enter", "open"),
		hint(":cmd", "custom"),
		hint("tab", "files"),
		hint("^r", "resume"),
		hint("^g", "help"),
		hint("^c", "quit"),
	)
	bar := " " + strings.Join(items, t.Muted.Render(" · "))
	if lipgloss.Width(bar) > m.width {
		return " " + hint("enter", "open") + t.Muted.Render(" · ") + hint("tab", "files") + t.Muted.Render(" · ") + hint("^g", "help")
	}
	return bar
}

func (m Model) viewChat() string {
	t := m.theme
	s := m.activeSession()
	if s == nil {
		return m.viewLauncher()
	}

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
	header := t.RenderHeader(m.width, strings.Join(meta, " · "))

	var tabs []string
	for i, ss := range m.sessions {
		icon := ""
		switch ss.state {
		case stateBusy, stateConnecting:
			icon = " ·"
		case stateAsking:
			icon = " ?"
		case stateExited:
			icon = " ×"
		}
		label := fmt.Sprintf("%d:%s%s", i+1, styles.Truncate(ss.title, 18), icon)
		if i == m.activeIdx {
			tabs = append(tabs, t.TabActive.Render(label))
		} else {
			tabs = append(tabs, t.TabInactive.Render(label))
		}
	}
	tabBar := strings.Join(tabs, " ")

	cw := m.chatWidth()
	ch := m.chatHeight()
	centerPane := lipgloss.NewStyle().Width(cw).Height(ch).Render(s.vp.View())
	mainPane := centerPane
	if dw := m.dirWidth(); dw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, m.dirs.view(t, m.cwd, dw, ch), " ", mainPane)
	}
	if sw := m.sidebarWidth(); sw > 0 {
		mainPane = lipgloss.JoinHorizontal(lipgloss.Top, mainPane, " ", m.viewSidebar(s, sw, ch))
	}

	popup := m.viewCompletionPopup(cw)

	val := m.input.Value()
	isShell := strings.HasPrefix(val, "!") || strings.HasPrefix(val, "$")
	gutter := t.PromptNormalIcon.Render() + "\n" + t.PromptNormalDots.Render() + "\n" + t.PromptNormalDots.Render()
	composer := t.ComposerBox
	if m.dirs.focused {
		composer = t.ComposerBlur
	} else if isShell {
		gutter = t.PromptShellIcon.Render() + "\n" + t.PromptShellDots.Render() + "\n" + t.PromptShellDots.Render()
		composer = t.ComposerShl
	}
	m.input.SetWidth(max(16, m.width-10))
	promptRow := composer.Width(max(24, m.width)).Render(lipgloss.JoinHorizontal(lipgloss.Top, gutter, m.input.View()))

	dot := t.IconSuccess.Render("●")
	switch s.state {
	case stateConnecting, stateBusy:
		dot = lipgloss.NewStyle().Foreground(t.Secondary).Render("●")
	case stateAsking:
		dot = lipgloss.NewStyle().Foreground(t.Warning).Render("?")
	case stateExited:
		dot = t.IconError.Render("×")
	}
	hint := func(k, label string) string {
		return t.Key.Render(k) + " " + t.Muted.Render(label)
	}
	footerLeft := " " + dot + " " + t.Muted.Render(styles.Truncate(s.agent.ShortName, max(8, m.width/4)))
	rightMax := max(8, m.width-lipgloss.Width(footerLeft)-2)
	var footerRight string
	switch {
	case m.notice != "":
		footerRight = t.BadgeWarn.Render(styles.Truncate(m.notice, max(4, rightMax-2)))
	case s.state == stateBusy:
		footerRight = hint("esc", "stop") + t.Muted.Render(" · ") + hint("tab", "files") + t.Muted.Render(" · ") + hint("^g", "help")
	default:
		full := strings.Join([]string{
			hint("tab", "files"),
			hint("^b", "toggle"),
			hint("^d", "info"),
			hint("^n", "new"),
			hint("^r", "resume"),
			hint("^g", "help"),
		}, t.Muted.Render(" · "))
		if lipgloss.Width(full) <= rightMax {
			footerRight = full
		} else {
			footerRight = hint("tab", "files") + t.Muted.Render(" · ") + hint("^g", "help")
		}
	}
	gap := max(1, m.width-lipgloss.Width(footerLeft)-lipgloss.Width(footerRight)-1)
	footer := footerLeft + strings.Repeat(" ", gap) + footerRight

	parts := []string{header, tabBar, mainPane}
	if popup != "" {
		parts = append(parts, popup)
	}
	parts = append(parts, promptRow, footer)
	return strings.Join(parts, "\n")
}

// viewLoadingBar renders Crush's exact 15-cell cycling rune gradient + elapsed timer.
func (m Model) viewLoadingBar(s *session, _ int) string {
	if s == nil || (s.state != stateConnecting && s.state != stateBusy) {
		return ""
	}
	elapsed := ""
	if !s.busySince.IsZero() {
		d := time.Since(s.busySince)
		if d >= time.Minute {
			elapsed = fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
		} else {
			elapsed = fmt.Sprintf("%ds", int(d.Seconds()))
		}
	}
	return m.theme.CrushAnimFrame(m.spinFrame, elapsed)
}

func (m Model) viewSidebar(s *session, width, height int) string {
	t := m.theme
	inner := max(8, width-4)
	maxLines := max(2, height-2)
	var lines []string
	lines = append(lines, t.SectionTitle.Render("SESSION"))
	lines = append(lines, t.Subtle.Render(styles.Truncate(s.agent.Name, inner)))
	if s.currentMode != "" {
		lines = append(lines, t.Muted.Render(styles.Truncate("mode: "+s.currentMode, inner)))
	}
	if s.usageSize > 0 {
		pct := float64(s.usageUsed) / float64(s.usageSize) * 100
		lines = append(lines, t.Muted.Render(styles.Truncate(fmt.Sprintf("ctx: %.1fk/%.1fk (%.0f%%)", float64(s.usageUsed)/1000, float64(s.usageSize)/1000, pct), inner)))
	}
	if s.usageCost != nil {
		lines = append(lines, t.Muted.Render(styles.Truncate(fmt.Sprintf("cost: %.4f %s", s.usageCost.Amount, s.usageCost.Currency), inner)))
	}

	if len(s.plan) > 0 && len(lines) < maxLines-2 {
		lines = append(lines, "")
		lines = append(lines, t.SectionTitle.Render("PLAN"))
		for _, p := range s.plan {
			if len(lines) >= maxLines {
				break
			}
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
			lines = append(lines, ic+" "+st.Render(styles.Truncate(p.Content, max(4, inner-2))))
		}
	}

	if len(s.terminals) > 0 && len(lines) < maxLines-2 {
		lines = append(lines, "")
		lines = append(lines, t.SectionTitle.Render("TERMINALS"))
		for id, desc := range s.terminals {
			if len(lines) >= maxLines {
				break
			}
			lines = append(lines, t.Muted.Render(styles.Truncate(id+": "+desc, inner)))
		}
	}

	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return t.SidebarBox.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

func (m Model) viewCompletionPopup(width int) string {
	t := m.theme
	if m.atActive && len(m.atMatches) > 0 {
		boxW := min(width, 64)
		var rows []string
		for i, f := range m.atMatches {
			label := styles.Truncate(f, max(8, boxW-6))
			if i == m.atCursor {
				rows = append(rows, t.Key.Render("▸ ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(label))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(label))
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	if m.slActive && len(m.slMatches) > 0 {
		boxW := min(width, 78)
		var rows []string
		limit := min(8, len(m.slMatches))
		for i := 0; i < limit; i++ {
			c := m.slMatches[i]
			line := "/" + c.name
			if c.hint != "" {
				line += " " + c.hint
			}
			desc := styles.Truncate(c.desc, max(6, boxW-lipgloss.Width(line)-8))
			if i == m.slCursor {
				rows = append(rows, t.Key.Render("▸ ")+lipgloss.NewStyle().Foreground(t.FgBase).Bold(true).Render(line)+"  "+t.Muted.Render(desc))
			} else {
				rows = append(rows, "  "+t.Subtle.Render(line)+"  "+t.Muted.Render(desc))
			}
		}
		return t.SidebarBox.Width(boxW).Render(strings.Join(rows, "\n"))
	}
	return ""
}
