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
	"coffin/internal/config"
	"coffin/internal/store"
	"coffin/internal/styles"
)

// New constructs a Coffin TUI model.
func New(opts Options) Model {
	cwd := opts.CWD
	if cwd == "" {
		cwd = "."
	}
	cfg := config.Default()
	if opts.Config != nil {
		cfg = *opts.Config
	}
	t := styles.Resolve(cfg.Theme)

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

	pkf := textinput.New()
	pkf.Placeholder = "Filter…"
	pkf.Prompt = "/ "
	pkf.SetStyles(t.TextInputStyles())

	cs := textinput.New()
	cs.Placeholder = "Find in conversation…"
	cs.Prompt = "/ "
	cs.SetStyles(t.TextInputStyles())

	ts := textinput.New()
	ts.Placeholder = "Search saved transcripts…"
	ts.Prompt = "? "
	ts.SetStyles(t.TextInputStyles())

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
		cfg:              cfg,
		theme:            t,
		cwd:              cwd,
		branch:           detectGitBranch(cwd),
		db:               opts.DB,
		promptHist:       store.LoadHistory(cwd, "prompt"),
		shellHist:        store.LoadHistory(cwd, "shell"),
		histIdx:          -1,
		width:            100,
		height:           30,
		mode:             modeLauncher,
		sidebarOpen:      cfg.SidebarOpen,
		showThoughts:     true,
		notice:           opts.Notice,
		noticeKind:       styles.BadgeKindWarn,
		spin:             sp,
		catalog:          cat,
		filteredAgents:   agents.Filter(cat, avail, "", false),
		agentAvail:       avail,
		dirs:             newDirFinder(t, cwd),
		launcherFilter:   lf,
		sessFilter:       sf,
		sessRename:       sr,
		paletteFilter:    pf,
		pickerFilter:     pkf,
		convSearchInput:  cs,
		convSearchFilter: "all",
		transcriptInput:  ts,
		input:            ta,
		initialAgent:     opts.InitialAgent,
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
		// Keep launcher clean without folder viewfinder; auto-open FILES in chat on wide terminals.
		if !m.userToggledDirs {
			m.dirs.open = m.mode == modeChat && msg.Width >= 100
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

	case resumeListMsg:
		if m.overlay != overlayPicker || m.pickerKind != pickerResume {
			return m, nil
		}
		if s := m.activeSession(); s != nil && s.id != msg.sessionID {
			return m, nil
		}
		m.pickerLoading = false
		if msg.err != nil {
			m.pickerErr = msg.err.Error()
			return m, nil
		}
		m.pickerErr = ""
		opts := make([]pickerOption, 0, len(msg.sessions))
		s := m.activeSession()
		canResume := s != nil && s.client != nil && s.client.Capabilities.CanResumeSession()
		canLoad := s != nil && s.client != nil && s.client.Capabilities.CanLoadSession()
		restoreLabel := "local only"
		if canResume {
			restoreLabel = "session/resume"
		} else if canLoad {
			restoreLabel = "session/load"
		}
		for _, si := range msg.sessions {
			title := strings.TrimSpace(si.Title)
			if title == "" {
				title = si.SessionID
			}
			desc := formatTimestamp(si.UpdatedAt)
			if si.CWD != "" {
				if desc != "" {
					desc += " · "
				}
				desc += prettyDir(si.CWD)
			}
			opts = append(opts, pickerOption{
				id:            si.SessionID,
				name:          title,
				desc:          desc,
				sessionID:     si.SessionID,
				cwd:           si.CWD,
				current:       s != nil && s.client != nil && s.client.SessionID == si.SessionID,
				agentName:     s.agent.Name,
				agentIdentity: s.agent.Identity,
				agentCmd:      s.agent.Command,
				canRestore:    canResume || canLoad,
			})
		}
		m.pickerSubtitle = fmt.Sprintf("Agent sessions in %s (restores via %s)", prettyDir(m.activeProjectRoot()), restoreLabel)
		m.pickerAll = opts
		m.filterPicker()
		return m, nil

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
			s.appendBlock(&block{kind: blockError, text: "set mode failed: " + msg.err.Error()})
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
			return m, m.setNotice("mode failed: " + msg.err.Error())
		}
		s.currentMode = msg.modeID
		return m, m.setNoticeKind(styles.BadgeKindSuccess, "mode: "+msg.modeID)

	case modelSetMsg:
		s := m.findSession(msg.sessionID)
		if s == nil {
			return m, nil
		}
		if msg.err != nil {
			s.appendBlock(&block{kind: blockError, text: "set model failed: " + msg.err.Error()})
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
			return m, m.setNotice("model failed: " + msg.err.Error())
		}
		s.currentModel = msg.modelID
		if s.models != nil {
			s.models.CurrentModelID = msg.modelID
		}
		return m, m.setNoticeKind(styles.BadgeKindSuccess, "model: "+s.modelDisplayName())

	case thoughtSetMsg:
		s := m.findSession(msg.sessionID)
		if s == nil {
			return m, nil
		}
		if msg.err != nil {
			s.appendBlock(&block{kind: blockError, text: "set thinking level failed: " + msg.err.Error()})
			if s == m.activeSession() {
				m.refreshViewport(s)
			} else {
				s.dirty = true
			}
			return m, m.setNotice("thinking level failed: " + msg.err.Error())
		}
		s.currentThoughtLevel = msg.levelID
		if s.thoughtLevels != nil {
			s.thoughtLevels.CurrentLevelID = msg.levelID
		}
		return m, m.setNoticeKind(styles.BadgeKindSuccess, "thinking: "+msg.levelID)

	case forkDoneMsg:
		s := m.findSession(msg.sessionID)
		if s == nil {
			return m, nil
		}
		if msg.err != nil {
			return m, m.setNoticeKind(styles.BadgeKindError, "fork failed: "+msg.err.Error())
		}
		if msg.forkedID == "" {
			return m, m.setNoticeKind(styles.BadgeKindError, "fork returned empty session ID")
		}
		return m.launchSession(s.agent, msg.forkedID, 0, s.title+" (fork)", s.cwd)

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
		m.persistBlock(s, b)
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
		delta := 1
		if msg.Button == tea.MouseWheelUp {
			delta = -1
		}
		if m.mode == modeChat && m.overlay == overlayNone && msg.Y == 2 && len(m.sessions) > 1 {
			return m, m.switchTab(delta)
		}
		switch m.overlay {
		case overlayPermission:
			if len(m.permQueue) > 0 {
				p := m.permQueue[0]
				p.scroll = max(0, p.scroll+delta*3)
			}
			return m, nil
		case overlayChanges:
			m.changesScroll = max(0, m.changesScroll+delta*3)
			return m, nil
		case overlaySessions:
			m.sessCursor = clampIndex(m.sessCursor+delta, len(m.savedSessions))
			return m, nil
		case overlayPalette:
			m.paletteCursor = clampIndex(m.paletteCursor+delta, len(m.paletteMatches))
			return m, nil
		case overlayPicker:
			m.pickerCursor = clampIndex(m.pickerCursor+delta, len(m.pickerMatches))
			return m, nil
		case overlayTranscriptSearch:
			m.transcriptCursor = clampIndex(m.transcriptCursor+delta, len(m.transcriptResults))
			return m, nil
		case overlayHelp:
			m.helpScroll = max(0, m.helpScroll+delta*3)
			return m, nil
		}
		if m.dirs.focused && m.overlay == overlayNone {
			m.dirs.cursor = clampIndex(m.dirs.cursor+delta, len(m.dirs.filtered))
			return m, nil
		}
		if m.mode == modeLauncher && m.overlay == overlayNone {
			m.moveLauncherCursor(delta, false)
			return m, nil
		}
		if m.mode == modeChat && m.overlay == overlayNone {
			if m.slActive && len(m.slMatches) > 0 {
				m.moveSlashCursor(delta)
				return m, nil
			}
			if m.atActive && len(m.atMatches) > 0 {
				m.moveAtCursor(delta)
				return m, nil
			}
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

	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && m.mode == modeChat && m.overlay == overlayNone {
			if cmd, handled := m.handleTabClick(msg.X, msg.Y); handled {
				return m, cmd
			}
			if cmd, handled := m.handleCompletionClick(msg.X, msg.Y); handled {
				return m, cmd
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
	m.md = newMarkdownRenderer(cw, m.theme.Name)
	m.mdWidth = cw
}

const completionPopupMaxRows = 8

func (m *Model) popupLines() int {
	if m.atActive && len(m.atMatches) > 0 {
		return min(completionPopupMaxRows, len(m.atMatches)) + 4
	}
	if m.slActive && len(m.slMatches) > 0 {
		return min(completionPopupMaxRows, len(m.slMatches)) + 4
	}
	return 0
}

func clampIndex(idx, length int) int {
	if length <= 0 {
		return 0
	}
	if idx < 0 {
		return 0
	}
	if idx >= length {
		return length - 1
	}
	return idx
}

func (m *Model) moveSlashCursor(delta int) {
	n := len(m.slMatches)
	if n == 0 {
		m.slCursor, m.slOffset = 0, 0
		return
	}
	m.slCursor = clampIndex(m.slCursor+delta, n)
	m.slOffset = adjustScrollOffset(m.slCursor, m.slOffset, completionPopupMaxRows, n)
}

func (m *Model) moveAtCursor(delta int) {
	n := len(m.atMatches)
	if n == 0 {
		m.atCursor, m.atOffset = 0, 0
		return
	}
	m.atCursor = clampIndex(m.atCursor+delta, n)
	m.atOffset = adjustScrollOffset(m.atCursor, m.atOffset, completionPopupMaxRows, n)
}

func adjustScrollOffset(cursor, offset, maxRows, total int) int {
	if total <= maxRows {
		return 0
	}
	if cursor < offset {
		offset = cursor
	} else if cursor >= offset+maxRows {
		offset = cursor - maxRows + 1
	}
	maxOff := total - maxRows
	if offset > maxOff {
		offset = maxOff
	}
	if offset < 0 {
		offset = 0
	}
	return offset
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
	// header(1) + spacer(1) + tabs(1) + rounded composer(border 2 + inputHeight) + footer(1) + queue + search.
	// Completion popup overlays the bottom of centerPane so opening it never jumps the layout.
	extra := 0
	if s := m.activeSession(); s != nil && len(s.queue) > 0 {
		extra++
	}
	if m.convSearchActive {
		extra += 3
	}
	compH := m.composerInputHeight() + 2
	return max(4, m.height-4-compH-extra)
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

// compositeOverlay floats a rendered modal box centered over the live base screen.
func compositeOverlay(base, modal string, width, height int) string {
	if modal == "" || width <= 0 || height <= 0 {
		return base
	}
	mw := lipgloss.Width(modal)
	mh := lipgloss.Height(modal)
	x := max(0, (width-mw)/2)
	y := max(0, (height-mh)/2)
	baseLayer := lipgloss.NewLayer(base).X(0).Y(0).Z(0)
	modalLayer := lipgloss.NewLayer(modal).X(x).Y(y).Z(1)
	comp := lipgloss.NewCompositor(baseLayer, modalLayer)
	return comp.Render()
}

// View renders the entire Bubble Tea v2 screen.
func (m Model) View() tea.View {
	var base string
	if m.mode == modeLauncher {
		base = m.viewLauncher()
	} else {
		base = m.viewChat()
	}

	var modal string
	switch m.overlay {
	case overlayPermission:
		if len(m.permQueue) > 0 {
			modal = renderPermissionModal(m.theme, m.permQueue[0], len(m.permQueue), m.width, m.height)
		}
	case overlaySessions:
		modal = renderSessionsModal(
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
	case overlayChanges:
		modal = renderChangesModal(m.theme, m.activeSession(), m.changesCursor, m.changesScroll, m.changesConfirm, m.changesSideBySide, m.width, m.height)
	case overlaySettings:
		modal = renderSettingsModal(m.theme, m.cfg, m.settingsCursor, m.width, m.height)
	case overlayTranscriptSearch:
		modal = renderTranscriptSearchModal(m.theme, m.transcriptInput, m.transcriptResults, m.transcriptCursor, m.width, m.height)
	case overlayPalette:
		modal = renderPaletteModal(m.theme, m.paletteFilter, m.paletteMatches, m.paletteCursor, m.width, m.height)
	case overlayPicker:
		modal = renderPickerModal(m.theme, m.pickerKind, m.pickerSubtitle, m.pickerLoading, m.pickerErr, m.pickerFilter, m.pickerMatches, m.pickerCursor, m.width, m.height)
	case overlayDoctor:
		modal = renderDoctorModal(m.theme, m.diagnosticsRows(), m.width, m.height)
	case overlayHelp:
		modal = m.viewHelpModal()
	case overlayQuit:
		modal = renderQuitModal(m.theme, len(m.sessions), m.quitCursor, m.width, m.height)
	}

	body := base
	if modal != "" {
		// Trim outer lipgloss.Place padding if a renderer returned a full-screen placement.
		body = compositeOverlay(base, modal, m.width, m.height)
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
		fmt.Sprintf("Theme:       %s (config: %s)", m.theme.Name, config.Path()),
		fmt.Sprintf("Terminal:    %dx%d (TERM=%s COLORTERM=%s NO_COLOR=%v)", m.width, m.height, termEnv, colorTerm, os.Getenv("NO_COLOR") != ""),
		fmt.Sprintf("Term Policy: %s", m.cfg.TerminalPolicy),
		fmt.Sprintf("Agents:      %d/%d detected on PATH", ready, len(m.catalog)),
		fmt.Sprintf("Database:    %s (%s)", dbStatus, store.StateDir()),
		fmt.Sprintf("Logs:        %s", logLine),
		fmt.Sprintf("Transcripts: %v (delete via /transcripts delete [all])", m.cfg.TranscriptsEnabled()),
		fmt.Sprintf("Sessions:    %s", t.Muted.Render("resume uses session/resume or session/load when advertised")),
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
		if model := s.modelDisplayName(); model != "" {
			rows = append(rows, fmt.Sprintf("Model:       %s", model))
		}
		if s.currentThoughtLevel != "" {
			rows = append(rows, fmt.Sprintf("Thinking:    %s", s.currentThoughtLevel))
		}
		if s.client.AgentInfo != nil && s.client.AgentInfo.Name != "" {
			rows = append(rows, fmt.Sprintf("Server:      %s %s", s.client.AgentInfo.Name, s.client.AgentInfo.Version))
		}
		if s.client.TierName != "" {
			rows = append(rows, fmt.Sprintf("Tier:        %s", s.client.TierName))
		}
		var sc []string
		if s.client.Capabilities.CanListSessions() {
			sc = append(sc, "list")
		}
		if s.client.Capabilities.CanResumeSession() {
			sc = append(sc, "resume")
		}
		if s.client.Capabilities.CanLoadSession() {
			sc = append(sc, "load")
		}
		if s.client.Capabilities.CanForkSession() {
			sc = append(sc, "fork")
		}
		if s.client.Capabilities.CanCloseSession() {
			sc = append(sc, "close")
		}
		if len(sc) > 0 {
			rows = append(rows, fmt.Sprintf("SessionCaps: %s", strings.Join(sc, ", ")))
		}
		if len(s.client.AuthMethods) > 0 {
			ids := make([]string, 0, len(s.client.AuthMethods))
			for _, am := range s.client.AuthMethods {
				ids = append(ids, am.ID)
			}
			rows = append(rows, fmt.Sprintf("AuthMethods: %s", strings.Join(ids, ", ")))
		}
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

func fitHints(hints []string, sep string, maxW int) string {
	var out []string
	used := 0
	sepW := lipgloss.Width(sep)
	for _, h := range hints {
		hw := lipgloss.Width(h)
		add := hw
		if len(out) > 0 {
			add += sepW
		}
		if used+add > maxW {
			break
		}
		out = append(out, h)
		used += add
	}
	return strings.Join(out, sep)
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
	hints := []string{t.KeyHint("enter", "open")}
	if len(m.sessions) > 0 {
		hints = append(hints, t.KeyHint("esc", "chat"))
	} else if m.lastSession != nil {
		hints = append(hints, t.KeyHint("alt+r", "resume"))
	}
	hints = append(hints,
		t.KeyHint("^f", "all"),
		t.KeyHint("tab", "files"),
		t.KeyHint("^r", "sessions"),
		t.KeyHint("^k", "cmds"),
		t.KeyHint("^g", "help"),
		t.KeyHint("^c", "quit"),
	)
	sep := t.Muted.Render(" · ")
	return " " + fitHints(hints, sep, max(8, m.width-2))
}
