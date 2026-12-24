package tui

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/styles"
)

func (m Model) launchSession(a agents.Agent, resumeID string, sessionPK int64, title, cwd string) (tea.Model, tea.Cmd) {
	if cwd == "" {
		cwd = m.cwd
	}
	autoTitled := true
	if title == "" {
		title = a.ShortName
		autoTitled = false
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
		autoTitled:   autoTitled,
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
	m.clearNotice()
	m.input.Focus()
	m.refreshViewport(s)

	if err := c.Start(); err != nil {
		s.state = stateExited
		s.busySince = time.Time{}
		s.blocks = append(s.blocks, &block{kind: blockError, text: err.Error()})
		m.refreshViewport(s)
		return m, nil
	}
	m.spinFrame = 0
	return m, tea.Batch(waitACPEvent(sid, c.Events), indexFilesCmd(cwd), m.ensureSpinner())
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
		s.appendBlock(&block{kind: blockSystem, text: fmt.Sprintf("Ready • session %s", ev.SessionID)})
		if m.db != nil && s.client.Capabilities.LoadSession && s.sessionPK == 0 {
			pk, err := m.db.CreateSession(s.title, s.agent.Name, s.agent.Identity, ev.SessionID, s.cwd, s.agent.Command)
			if err != nil {
				m.notice = "session save failed: " + err.Error()
				m.noticeKind = styles.BadgeKindWarn
			} else {
				s.sessionPK = pk
				m.refreshLastSession()
			}
		} else if m.db != nil && s.sessionPK != 0 {
			if err := m.db.TouchSession(s.sessionPK, false); err != nil {
				m.notice = "session update failed: " + err.Error()
				m.noticeKind = styles.BadgeKindWarn
			}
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
			cwd:        s.cwd,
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
			s.busySince = time.Time{}
		}

	case acp.EventExit:
		s.state = stateExited
		s.busySince = time.Time{}
		if s.turnCancel != nil {
			s.turnCancel()
			s.turnCancel = nil
		}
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
	if s.turnCancel != nil {
		s.turnCancel()
		s.turnCancel = nil
	}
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
		case "palette":
			m.openPalette()
			return m, nil
		case "new":
			m.agentAvail = refreshAvailability(m.catalog)
			m.refreshLastSession()
			m.filterCatalog()
			m.mode = modeLauncher
			m.launcherFilter.Focus()
			return m, nil
		case "sessions":
			return m, m.openSessionsModal()
		case "doctor":
			m.overlay = overlayDoctor
			return m, nil
		case "copy":
			return m.copyLastReply()
		case "export":
			return m.exportConversation(arg)
		case "tools":
			m.expandTools = !m.expandTools
			m.refreshViewport(s)
			return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("tool details expanded: %v", m.expandTools))
		case "clear":
			s.blocks = nil
			s.toolIndex = make(map[string]int)
			m.refreshViewport(s)
			return m, nil
		case "thoughts":
			m.showThoughts = !m.showThoughts
			m.refreshViewport(s)
			return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("thoughts: %v", m.showThoughts))
		case "rename":
			if arg != "" {
				if m.db != nil && s.sessionPK != 0 {
					if err := m.db.RenameSession(s.sessionPK, arg); err != nil {
						return m, m.setNoticeKind(styles.BadgeKindError, "rename failed: "+err.Error())
					}
				}
				s.title = arg
				s.autoTitled = true
				m.refreshLastSession()
				return m, m.setNoticeKind(styles.BadgeKindSuccess, "renamed: "+arg)
			}
			return m, m.setNotice("usage: /rename <title>")
		case "mode":
			if arg == "" {
				if s.modes == nil || len(s.modes.AvailableModes) == 0 {
					return m, m.setNotice("agent exposes no modes")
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
		var histNotice tea.Cmd
		if err := m.shellHist.Append(shellCmd); err != nil {
			histNotice = m.setNotice("shell history save failed: " + err.Error())
		}
		if s.shellCancel != nil {
			s.shellCancel()
		}
		s.shellRunID++
		runID := s.shellRunID
		shellCtx, shellCancel := context.WithCancel(context.Background())
		s.shellCancel = shellCancel
		blk := s.appendBlock(&block{
			kind:         blockShell,
			cmd:          shellCmd,
			shellRunID:   runID,
			shellRunning: true,
		})
		s.followBottom = true
		m.refreshViewport(s)
		shellCmdExec := runShellCmd(shellCtx, s.id, blk.id, runID, s.cwd, shellCmd, defaultShellTimeout, maxShellOutputBytes)
		if histNotice != nil {
			return m, tea.Batch(shellCmdExec, histNotice)
		}
		return m, shellCmdExec
	}

	if s.state != stateIdle {
		return m, m.setNotice("agent is not ready")
	}

	var dbNotice tea.Cmd
	// Auto-title session from the first meaningful user prompt so saved sessions
	// are immediately distinguishable in the Session Browser.
	if !s.autoTitled {
		title := deriveSessionTitle(text)
		if title != "" {
			if m.db != nil && s.sessionPK != 0 {
				if err := m.db.RenameSession(s.sessionPK, title); err != nil {
					dbNotice = m.setNoticeKind(styles.BadgeKindError, "auto-title save failed: "+err.Error())
				} else {
					s.title = title
					s.autoTitled = true
				}
			} else {
				s.title = title
				s.autoTitled = true
			}
		}
	}

	var histNotice tea.Cmd
	if err := m.promptHist.Append(text); err != nil {
		histNotice = m.setNotice("prompt history save failed: " + err.Error())
	} else if dbNotice == nil {
		m.clearNotice()
	}
	if m.db != nil && s.sessionPK != 0 {
		if err := m.db.TouchSession(s.sessionPK, true); err != nil && dbNotice == nil {
			dbNotice = m.setNoticeKind(styles.BadgeKindError, "session update failed: "+err.Error())
		}
	}
	s.streaming = false
	s.thinking = false
	s.state = stateBusy
	s.busySince = time.Now()
	m.spinFrame = 0
	m.resizeViewports()
	s.appendBlock(&block{kind: blockUser, text: text})
	s.followBottom = true
	m.refreshViewport(s)

	turnCtx, turnCancel := context.WithCancel(context.Background())
	s.turnCancel = turnCancel
	sid := s.id
	client := s.client
	cmds := []tea.Cmd{
		func() tea.Msg {
			resp, err := client.SendPrompt(turnCtx, text)
			return promptDoneMsg{sessionID: sid, stop: resp.StopReason, err: err}
		},
		m.ensureSpinner(),
	}
	if dbNotice != nil {
		cmds = append(cmds, dbNotice)
	} else if histNotice != nil {
		cmds = append(cmds, histNotice)
	}
	return m, tea.Batch(cmds...)
}

func deriveSessionTitle(prompt string) string {
	line := strings.TrimSpace(prompt)
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return ""
	}
	return styles.Truncate(line, 36)
}

func (m Model) copyLastReply() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, m.setNotice("no active session")
	}
	for i := len(s.blocks) - 1; i >= 0; i-- {
		if s.blocks[i].kind == blockAgent && strings.TrimSpace(s.blocks[i].text) != "" {
			return m, tea.Batch(
				tea.SetClipboard(s.blocks[i].text),
				m.setNoticeKind(styles.BadgeKindSuccess, "copied last reply to clipboard"),
			)
		}
	}
	return m, m.setNotice("no assistant reply to copy yet")
}

func (m Model) exportConversation(rawPath string) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, m.setNotice("no active session")
	}
	name := strings.TrimSpace(rawPath)
	if name == "" {
		safe := strings.NewReplacer(" ", "-", "/", "-", ":", "-").Replace(strings.ToLower(s.title))
		if safe == "" {
			safe = "session"
		}
		name = fmt.Sprintf("coffin-%s-%s.md", safe, time.Now().Format("20060102-150405"))
	}
	resolved, err := acp.ResolveWithinRoot(s.cwd, name)
	if err != nil {
		return m, m.setNotice("export path must stay inside project root")
	}
	md := formatConversationMarkdown(s)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return m, m.setNotice("export failed: " + err.Error())
	}
	if err := os.WriteFile(resolved, []byte(md), 0o644); err != nil {
		return m, m.setNotice("export failed: " + err.Error())
	}
	rel, _ := filepath.Rel(s.cwd, resolved)
	if rel == "" {
		rel = resolved
	}
	return m, m.setNoticeKind(styles.BadgeKindSuccess, "exported "+rel)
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
		return filesIndexedMsg{cwd: root, files: files}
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

func (m *Model) switchTab(delta int) tea.Cmd {
	if len(m.sessions) <= 1 {
		return nil
	}
	m.activeIdx = (m.activeIdx + delta + len(m.sessions)) % len(m.sessions)
	m.clearNotice()
	if s := m.activeSession(); s != nil {
		if s.dirty {
			m.refreshViewport(s)
		}
		return indexFilesCmd(s.cwd)
	}
	return nil
}

func (m Model) closeActiveSession() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}
	if s.turnCancel != nil {
		s.turnCancel()
	}
	if s.shellCancel != nil {
		s.shellCancel()
	}
	m.dropPermissionsForSession(s.id)
	if s.client != nil {
		s.client.Stop()
	}
	m.sessions = append(m.sessions[:m.activeIdx], m.sessions[m.activeIdx+1:]...)
	if len(m.sessions) == 0 {
		m.activeIdx = 0
		m.agentAvail = refreshAvailability(m.catalog)
		m.refreshLastSession()
		m.filterCatalog()
		m.mode = modeLauncher
		m.launcherFilter.Focus()
	} else if m.activeIdx >= len(m.sessions) {
		m.activeIdx = len(m.sessions) - 1
	}
	if ss := m.activeSession(); ss != nil {
		if ss.dirty {
			m.refreshViewport(ss)
		}
		return m, indexFilesCmd(ss.cwd)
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
		if s.turnCancel != nil {
			s.turnCancel()
		}
		if s.shellCancel != nil {
			s.shellCancel()
		}
		if s.client != nil {
			s.client.Stop()
		}
	}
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
