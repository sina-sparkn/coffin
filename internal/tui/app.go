package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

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

	sf := textinput.New()
	sf.Placeholder = "Filter sessions by title, agent, or directory…"
	sf.Prompt = "/ "
	sf.SetStyles(t.TextInputStyles())

	sr := textinput.New()
	sr.Placeholder = "New session title…"
	sr.Prompt = ""
	sr.SetStyles(t.TextInputStyles())

	pf := textinput.New()
	pf.Placeholder = "Type a command…"
	pf.Prompt = "> "
	pf.SetStyles(t.TextInputStyles())

	ta := textarea.New()
	ta.Placeholder = "Ask the agent… (@file, /cmd, !shell)"
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.SetHeight(3)
	ta.SetStyles(t.TextareaStyles())
	ta.Focus()
	ta.CharLimit = 0

	cat := agents.Catalog()
	avail := refreshAvailability(cat)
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
		noticeKind:     styles.BadgeKindWarn,
		spin:           sp,
		catalog:        cat,
		filteredAgents: agents.Filter(cat, avail, "", false),
		agentAvail:     avail,
		dirs:           newDirFinder(t, cwd),
		launcherFilter: lf,
		sessFilter:     sf,
		sessRename:     sr,
		paletteFilter:  pf,
		input:          ta,
		initialAgent:   opts.InitialAgent,
	}
	m.refreshLastSession()
	m.ensureMarkdownRenderer()
	return m
}

func refreshAvailability(cat []agents.Agent) map[string]bool {
	avail := make(map[string]bool, len(cat))
	for _, a := range cat {
		avail[a.Identity] = a.Available()
	}
	return avail
}

func (m *Model) refreshLastSession() {
	if m.db == nil {
		m.lastSession = nil
		return
	}
	if s, err := m.db.LatestSession(m.cwd); err == nil {
		m.lastSession = s
	} else {
		m.lastSession = nil
	}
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
		// Give 80x24 terminals maximum breathing room unless the user toggled files manually.
		if !m.userToggledDirs {
			m.dirs.open = msg.Width >= 100
		}
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil

	case filesIndexedMsg:
		if msg.cwd == "" || msg.cwd == m.activeProjectRoot() {
			m.files = msg.files
		}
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
			s.blocks = append(s.blocks, &block{kind: blockError, text: "set mode failed: " + msg.err.Error()})
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
			return m, m.setNotice("mode failed: " + msg.err.Error())
		}
		s.currentMode = msg.modeID
		return m, m.setNoticeKind(styles.BadgeKindSuccess, "mode: "+msg.modeID)

	case shellDoneMsg:
		s := m.findSession(msg.sessionID)
		if s == nil {
			return m, nil
		}
		if s.shellRunID == msg.runID {
			s.shellCancel = nil
		}
		b := s.findBlockByID(msg.blockID)
		if b == nil || b.kind != blockShell || b.shellRunID != msg.runID {
			return m, nil
		}
		b.text = msg.output
		code := msg.exitCode
		b.exitCode = &code
		b.shellRunning = false
		b.shellCancelled = msg.cancelled
		b.shellTimedOut = msg.timedOut
		b.shellTruncated = msg.truncated
		if s == m.activeSession() {
			m.refreshViewport(s)
		} else {
			s.dirty = true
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

	case tea.MouseWheelMsg:
		if m.mode == modeChat && m.overlay == overlayNone {
			if s := m.activeSession(); s != nil {
				switch msg.Button {
				case tea.MouseWheelUp:
					s.followBottom = false
					s.vp.ScrollUp(3)
				case tea.MouseWheelDown:
					s.vp.ScrollDown(3)
					if s.vp.AtBottom() {
						s.followBottom = true
					}
				}
			}
		}
		return m, nil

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
	return m.setNoticeKind(styles.BadgeKindWarn, msg)
}

func (m *Model) setNoticeKind(kind styles.BadgeKind, msg string) tea.Cmd {
	m.notice = msg
	m.noticeKind = kind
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

func (m *Model) ensureMarkdownRenderer() {
	cw := m.chatWidth()
	if m.md != nil && m.mdWidth == cw {
		return
	}
	m.md = newMarkdownRenderer(cw)
	m.mdWidth = cw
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

func (m *Model) composerInputHeight() int {
	lines := strings.Count(m.input.Value(), "\n") + 1
	return max(3, min(6, lines))
}

func (m *Model) syncComposerHeight() {
	h := m.composerInputHeight()
	if m.input.Height() != h {
		m.input.SetHeight(h)
		m.resizeViewports()
	}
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
	// header(1) + tabs(1) + rounded composer(border 2 + inputHeight) + footer(1) + popup
	compH := m.composerInputHeight() + 2
	return max(4, m.height-3-compH-m.popupLines())
}

func (m *Model) resizeViewports() {
	cw := m.chatWidth()
	ch := m.chatHeight()
	m.input.SetWidth(max(12, m.width-9))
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
	hasConversation := false
	for _, b := range s.blocks {
		if b.kind != blockSystem {
			hasConversation = true
		}
		rendered := b.render(m.theme, w, m.md, m.showThoughts, m.expandTools)
		if rendered != "" {
			parts = append(parts, rendered)
		}
	}
	if !hasConversation && s.state == stateIdle {
		parts = append(parts, m.viewEmptyConversation(s, w))
	}
	s.renderedBody = strings.Join(parts, "\n\n")
	m.applyViewportContent(s)
	s.dirty = false
}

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
		body = renderSessionsModal(
			m.theme,
			m.savedSessions,
			m.sessCursor,
			m.sessFilter,
			m.sessRename,
			m.sessRenaming,
			m.sessConfirmID,
			m.sessShowArch,
			m.width,
			m.height,
		)
	case overlayPalette:
		body = renderPaletteModal(m.theme, m.paletteFilter, m.paletteMatches, m.paletteCursor, m.width, m.height)
	case overlayDoctor:
		body = renderDoctorModal(m.theme, m.diagnosticsRows(), m.width, m.height)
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
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = m.windowTitle()
	return v
}

func (m Model) diagnosticsRows() []string {
	t := m.theme
	ready := 0
	for _, a := range m.catalog {
		if m.agentAvail[a.Identity] {
			ready++
		}
	}
	dbStatus := t.IconError.Render("disabled")
	if m.db != nil {
		if err := m.db.CheckHealth(); err == nil {
			dbStatus = t.IconSuccess.Render("ok (schema ready)")
		} else {
			dbStatus = t.IconError.Render(err.Error())
		}
	}
	logStatus, logTarget, logErr := acp.CheckLogWritable()
	logLine := t.IconSuccess.Render("writable") + " (" + logTarget + ")"
	if logStatus == "disabled" {
		logLine = t.Muted.Render("disabled") + " (" + logTarget + ")"
	} else if logErr != nil {
		logLine = t.IconError.Render("unwritable") + " (" + logErr.Error() + ")"
	}
	termEnv := os.Getenv("TERM")
	if termEnv == "" {
		termEnv = "(unset)"
	}
	colorTerm := os.Getenv("COLORTERM")
	if colorTerm == "" {
		colorTerm = "(unset)"
	}
	rows := []string{
		fmt.Sprintf("Version:     coffin %s (ACP protocol v%d)", acp.Version, acp.ProtocolVersion),
		fmt.Sprintf("Terminal:    %dx%d (TERM=%s COLORTERM=%s NO_COLOR=%v)", m.width, m.height, termEnv, colorTerm, os.Getenv("NO_COLOR") != ""),
		fmt.Sprintf("Agents:      %d/%d detected on PATH", ready, len(m.catalog)),
		fmt.Sprintf("Database:    %s (%s)", dbStatus, store.StateDir()),
		fmt.Sprintf("Logs:        %s", logLine),
		fmt.Sprintf("Sessions:    %s", t.Muted.Render("metadata only; transcript restore requires agent loadSession")),
		fmt.Sprintf("Active CWD:  %s", m.activeProjectRoot()),
	}
	if m.promptHist.Err() != nil {
		rows = append(rows, "Prompt Hist: "+t.IconError.Render(m.promptHist.Err().Error()))
	}
	if m.shellHist.Err() != nil {
		rows = append(rows, "Shell Hist:  "+t.IconError.Render(m.shellHist.Err().Error()))
	}
	if s := m.activeSession(); s != nil && s.client != nil {
		rows = append(rows,
			"",
			t.SectionTitle.Render("ACTIVE SESSION"),
			fmt.Sprintf("Agent:       %s (%s)", s.agent.Name, s.agent.Command),
			fmt.Sprintf("Session ID:  %s", s.client.SessionID),
			fmt.Sprintf("LoadSession: %v", s.client.Capabilities.LoadSession),
			fmt.Sprintf("Mode:        %s", s.currentMode),
		)
	}
	return rows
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

func (m Model) shortcutBar() string {
	t := m.theme
	if m.notice != "" {
		kind := m.noticeKind
		if kind == "" {
			kind = styles.BadgeKindWarn
		}
		return " " + t.Toast(kind, m.notice, max(8, m.width-2))
	}
	items := []string{}
	if len(m.sessions) > 0 {
		items = append(items, t.KeyHint("esc", "chat"))
	}
	items = append(items,
		t.KeyHint("enter", "open"),
		t.KeyHint(":cmd", "custom"),
		t.KeyHint("^f", "installed"),
		t.KeyHint("tab", "files"),
		t.KeyHint("^r", "sessions"),
	)
	if m.lastSession != nil && len(m.sessions) == 0 {
		items = append(items, t.KeyHint("alt+r", "resume"))
	}
	items = append(items, t.KeyHint("^k", "cmds"), t.KeyHint("^g", "help"))
	bar := " " + strings.Join(items, t.Muted.Render(" · "))
	if lipgloss.Width(bar) > m.width {
		return " " + t.KeyHint("enter", "open") + t.Muted.Render(" · ") + t.KeyHint("^r", "sessions") + t.Muted.Render(" · ") + t.KeyHint("^g", "help")
	}
	return bar
}
