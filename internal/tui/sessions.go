package tui

import (
	"context"
	"fmt"
	"sync"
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
	c.SetTerminalPolicy(m.cfg.TerminalPolicy)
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
		toolIndex:    make(map[string]uint64),
		terminals:    make(map[string]string),
		changes:      make(map[string]*fileChange),
		followBottom: true,
		vp:           vp,
	}
	// Restore locally persisted transcript immediately when resuming a session.
	if m.db != nil && resumeID != "" && sessionPK == 0 {
		if found, err := m.db.FindSessionByAgentID(a.Identity, resumeID); err == nil && found != nil {
			sessionPK = found.ID
			s.sessionPK = found.ID
			if !autoTitled && found.Title != "" {
				s.title = found.Title
				s.autoTitled = true
			}
		}
	}
	if m.db != nil && sessionPK > 0 {
		if msgs, err := m.db.LoadMessages(sessionPK, 2000); err == nil && len(msgs) > 0 {
			s.hasLocalTranscript = true
			for _, msg := range msgs {
				b := blockFromStoredMessage(msg)
				if msg.BlockID > 0 {
					b.id = msg.BlockID
					if msg.BlockID > s.nextBlockID {
						s.nextBlockID = msg.BlockID
					}
					s.blocks = append(s.blocks, b)
				} else {
					s.appendBlock(b)
				}
				if b.kind == blockTool && b.toolCall.ToolCallID != "" {
					s.toolIndex[b.toolCall.ToolCallID] = b.id
				}
			}
		}
	}
	s.appendBlock(&block{
		kind: blockSystem,
		text: fmt.Sprintf("Connecting to %s (%s) in %s…", a.Name, a.Command, cwd),
	})
	m.sessions = append(m.sessions, s)
	m.activeIdx = len(m.sessions) - 1
	m.mode = modeChat
	if !m.userToggledDirs {
		m.dirs.open = m.width >= 100
	}
	m.clearNotice()
	m.input.Focus()
	m.refreshViewport(s)

	if err := c.Start(); err != nil {
		s.state = stateExited
		s.busySince = time.Time{}
		s.appendBlock(&block{kind: blockError, text: err.Error()})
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

	var extraCmds []tea.Cmd
	switch ev.Kind {
	case acp.EventReady:
		wasConnecting := s.state == stateConnecting
		s.state = stateIdle
		s.busySince = time.Time{}
		m.resizeViewports()
		readyMsg := fmt.Sprintf("Ready • session %s", ev.SessionID)
		resumedHistory := s.client != nil && (s.client.ResumedVia() == "load" && s.replayCleared || s.client.ResumedVia() == "resume")
		if s.client != nil && s.client.ResumedVia() == "load" && s.replayCleared {
			readyMsg = "resumed (full history loaded)"
		} else if s.client != nil && s.client.ResumedVia() == "resume" {
			hasLocal := false
			for _, blk := range s.blocks {
				if blk.kind != blockSystem {
					hasLocal = true
					break
				}
			}
			if hasLocal {
				readyMsg = "resumed (local transcript)"
			} else {
				readyMsg = "resumed (no local transcript)"
			}
		}
		if resumedHistory {
			extraCmds = append(extraCmds, m.setNoticeKind(styles.BadgeKindInfo, readyMsg))
		} else {
			s.appendBlock(&block{kind: blockSystem, text: readyMsg})
		}
		if m.db != nil && s.sessionPK == 0 {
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
		if wasConnecting && len(s.queue) > 0 && s == m.activeSession() {
			nextPrompt := s.queue[0]
			s.queue = s.queue[1:]
			m.refreshViewport(s)
			nextM, nextCmd := m.dispatchPrompt(s, nextPrompt)
			if nextCmd != nil {
				extraCmds = append(extraCmds, nextCmd)
			}
			if s.client != nil {
				extraCmds = append(extraCmds, waitACPEvent(sessionID, s.client.Events))
			}
			return nextM, tea.Batch(extraCmds...)
		}

	case acp.EventUserChunk:
		replaying := s.state == stateConnecting
		if replaying && s.hasLocalTranscript && !s.replayCleared {
			s.clearBlocks()
			s.replayCleared = true
		} else {
			m.flushActiveStreamingBlock(s)
		}
		s.streaming = false
		s.thinking = false
		blk := s.appendBlock(&block{kind: blockUser, text: ev.Text})
		if !replaying {
			m.persistBlock(s, blk)
		}

	case acp.EventThoughtChunk:
		replaying := s.state == stateConnecting
		if replaying && s.hasLocalTranscript && !s.replayCleared {
			s.clearBlocks()
			s.replayCleared = true
			s.streaming = false
			s.thinking = false
		}
		if s.streaming {
			if !replaying {
				m.flushActiveStreamingBlock(s)
			}
			s.streaming = false
		}
		if s.thinking && len(s.blocks) > 0 && s.blocks[len(s.blocks)-1].kind == blockThought {
			s.blocks[len(s.blocks)-1].text += ev.Text
		} else {
			s.appendBlock(&block{kind: blockThought, text: ev.Text})
			s.thinking = true
		}

	case acp.EventAgentChunk:
		replaying := s.state == stateConnecting
		if replaying && s.hasLocalTranscript && !s.replayCleared {
			s.clearBlocks()
			s.replayCleared = true
			s.streaming = false
			s.thinking = false
		}
		if s.thinking {
			if !replaying {
				m.flushActiveStreamingBlock(s)
			}
			s.thinking = false
		}
		if s != m.activeSession() {
			s.unread = true
		}
		if s.streaming && len(s.blocks) > 0 && s.blocks[len(s.blocks)-1].kind == blockAgent {
			s.blocks[len(s.blocks)-1].text += ev.Text
		} else {
			s.appendBlock(&block{kind: blockAgent, text: ev.Text})
			s.streaming = true
		}

	case acp.EventToolCall, acp.EventToolCallUpdate:
		replaying := s.state == stateConnecting
		if replaying && s.hasLocalTranscript && !s.replayCleared {
			s.clearBlocks()
			s.replayCleared = true
		} else if !replaying {
			m.flushActiveStreamingBlock(s)
		}
		s.streaming = false
		s.thinking = false
		if bid, ok := s.toolIndex[ev.ToolCall.ToolCallID]; ok {
			if existing := s.findBlockByID(bid); existing != nil {
				existing.toolCall = ev.ToolCall
				if !replaying {
					m.persistBlock(s, existing)
				}
				break
			}
		}
		blk := s.appendBlock(&block{kind: blockTool, toolCall: ev.ToolCall})
		s.toolIndex[ev.ToolCall.ToolCallID] = blk.id
		if !replaying {
			m.persistBlock(s, blk)
		}

	case acp.EventPlan:
		s.plan = ev.Plan

	case acp.EventCommands:
		s.commands = normalizeAgentCommands(ev.Commands)
		if s == m.activeSession() && m.mode == modeChat {
			wasPop := m.popupLines()
			m.updateCompletions()
			if m.popupLines() != wasPop {
				m.resizeViewports()
			}
		}

	case acp.EventModes:
		s.modes = ev.Modes
		s.currentMode = ev.ModeID

	case acp.EventMode:
		s.currentMode = ev.ModeID

	case acp.EventModels:
		s.models = ev.Models
		s.currentModel = ev.ModelID

	case acp.EventModel:
		s.currentModel = ev.ModelID
		if s.models != nil {
			s.models.CurrentModelID = ev.ModelID
		}

	case acp.EventThoughtLevels:
		s.thoughtLevels = ev.ThoughtLevels
		s.currentThoughtLevel = ev.ThoughtLevel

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
		if ac := m.attentionCmd("Coffin — Permission Required", s.agent.Name+": "+ev.ToolCall.Title, true); ac != nil {
			extraCmds = append(extraCmds, ac)
		}

	case acp.EventFileWrite:
		s.recordFileChange(ev.FileWrite)

	case acp.EventTerminal:
		status := "running"
		if ev.TermExit != nil {
			status = fmt.Sprintf("exit %d", *ev.TermExit)
		}
		s.terminals[ev.TermID] = fmt.Sprintf("%s (%s)", ev.TermCmd, status)

	case acp.EventError:
		s.appendBlock(&block{kind: blockError, text: ev.Err.Error()})
		if s.state == stateConnecting {
			s.state = stateExited
			s.busySince = time.Time{}
		}

	case acp.EventExit:
		m.flushActiveStreamingBlock(s)
		s.streaming = false
		s.thinking = false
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
		s.appendBlock(&block{kind: blockSystem, text: msg})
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
	if s.client != nil {
		extraCmds = append(extraCmds, waitACPEvent(sessionID, s.client.Events))
	}
	return m, tea.Batch(extraCmds...)
}

// flushActiveStreamingBlock persists the in-progress assistant or thought block
// before transitioning away from streaming/thinking or exiting.
func (m *Model) flushActiveStreamingBlock(s *session) {
	if s == nil || (!s.streaming && !s.thinking) || len(s.blocks) == 0 {
		return
	}
	last := s.blocks[len(s.blocks)-1]
	if last.kind == blockAgent || last.kind == blockThought {
		m.persistBlock(s, last)
	}
}

func (m Model) handlePromptDone(msg promptDoneMsg) (tea.Model, tea.Cmd) {
	s := m.findSession(msg.sessionID)
	if s == nil {
		return m, nil
	}
	// Persist every assistant and thought block from this turn (even when many
	// tool calls occurred between them).
	for i := len(s.blocks) - 1; i >= 0; i-- {
		if s.blocks[i].kind == blockUser {
			break
		}
		if s.blocks[i].kind == blockAgent || s.blocks[i].kind == blockThought {
			m.persistBlock(s, s.blocks[i])
		}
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
		blk := s.appendBlock(&block{kind: blockError, text: msg.err.Error()})
		m.persistBlock(s, blk)
	} else if msg.stop != "" && msg.stop != "end_turn" {
		s.appendBlock(&block{kind: blockSystem, text: "turn ended: " + msg.stop})
	}
	var cmds []tea.Cmd
	if s == m.activeSession() && m.mode == modeChat {
		m.refreshViewport(s)
	} else {
		s.unread = true
		s.dirty = true
		if ac := m.attentionCmd("Coffin — Turn Finished", s.title+" ("+s.agent.ShortName+")", false); ac != nil {
			cmds = append(cmds, ac)
		}
	}
	// Auto-dequeue next queued prompt on clean completion.
	if s.state == stateIdle && msg.err == nil && msg.stop != "cancelled" && len(s.queue) > 0 && s == m.activeSession() {
		nextPrompt := s.queue[0]
		s.queue = s.queue[1:]
		nextM, nextCmd := m.dispatchPrompt(s, nextPrompt)
		if nextCmd != nil {
			cmds = append(cmds, nextCmd)
		}
		return nextM, tea.Batch(cmds...)
	}
	return m, tea.Batch(cmds...)
}

func (s *session) modelDisplayName() string {
	if s == nil {
		return ""
	}
	if s.models != nil {
		return s.models.ModelDisplayName(s.currentModel)
	}
	return s.currentModel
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
		s.unread = false
		if s.dirty {
			m.refreshViewport(s)
		}
		m.updateCompletions()
		m.resizeViewports()
		return indexFilesCmd(s.cwd)
	}
	return nil
}

func (m Model) closeActiveSession() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}
	m.flushActiveStreamingBlock(s)
	if s.turnCancel != nil {
		s.turnCancel()
	}
	if s.shellCancel != nil {
		s.shellCancel()
	}
	m.dropPermissionsForSession(s.id)
	if s.client != nil {
		client := s.client
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = client.CloseSession(ctx)
			cancel()
			client.Stop()
		}()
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
	var clients []*acp.Client
	for _, s := range m.sessions {
		m.flushActiveStreamingBlock(s)
		if s.turnCancel != nil {
			s.turnCancel()
		}
		if s.shellCancel != nil {
			s.shellCancel()
		}
		if s.client != nil {
			clients = append(clients, s.client)
		}
	}
	// Stop all active agent clients concurrently so quitting does not block sequentially.
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func(cl *acp.Client) {
			defer wg.Done()
			cl.Stop()
		}(c)
	}
	wg.Wait()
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
