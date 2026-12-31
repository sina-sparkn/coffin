package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/agents"
	"coffin/internal/styles"
)

func (m *Model) acceptSlashSelection(sel slashItem) (tea.Model, tea.Cmd) {
	collides := !sel.builtin && isBuiltinName(sel.name)
	// Commands with a required argument ("<...>") or agent commands that declare
	// a non-optional input hint pre-fill the input and prompt the user clearly.
	needsArg := strings.HasPrefix(sel.hint, "<") || (!sel.builtin && sel.hint != "" && !strings.HasPrefix(sel.hint, "["))
	if needsArg {
		prefix := "/" + sel.name + " "
		if collides {
			prefix = "/agent:" + sel.name + " "
		}
		m.input.SetValue(prefix)
		m.input.CursorEnd()
		m.slActive = false
		m.resizeViewports()
		return m, m.setNoticeKind(styles.BadgeKindInfo, "type "+sel.hint+" and press enter")
	}
	m.input.Reset()
	m.slActive = false
	m.histIdx = -1
	m.syncComposerHeight()
	m.resizeViewports()
	return m.submitInputWithOpts("/"+sel.name, collides)
}

// handleCompletionClick handles left-clicking a row in the / or @ popup menu.
func (m *Model) handleCompletionClick(x, y int) (tea.Cmd, bool) {
	popH := m.popupLines()
	if popH == 0 {
		return nil, false
	}
	// Compute popup vertical bounds from the bottom of the screen:
	// footer(1) + composer(compH+2) + optional search(3) + optional queue(1).
	bottomH := 1 + (m.composerInputHeight() + 2)
	if m.convSearchActive {
		bottomH += 3
	}
	if s := m.activeSession(); s != nil && len(s.queue) > 0 {
		bottomH++
	}
	popBottom := m.height - bottomH - 1
	popTop := popBottom - popH + 1
	if y < popTop || y > popBottom {
		return nil, false
	}

	// Ignore border top, header row, and blank spacer row inside popup.
	rowIdx := y - (popTop + 3)
	if m.slActive && len(m.slMatches) > 0 {
		boxW := min(m.chatWidth(), 92)
		if x >= m.dirWidth()+boxW+2 {
			return nil, false
		}
		if rowIdx < 0 {
			return nil, true
		}
		limit := min(completionPopupMaxRows, len(m.slMatches))
		start := adjustScrollOffset(m.slCursor, m.slOffset, limit, len(m.slMatches))
		idx := start + rowIdx
		if idx < 0 || idx >= min(len(m.slMatches), start+limit) {
			return nil, true
		}
		m.slCursor = idx
		next, cmd := m.acceptSlashSelection(m.slMatches[idx])
		*m = next.(Model)
		return cmd, true
	}
	if m.atActive && len(m.atMatches) > 0 {
		boxW := min(m.chatWidth(), 68)
		if x >= m.dirWidth()+boxW+2 {
			return nil, false
		}
		if rowIdx < 0 {
			return nil, true
		}
		limit := min(completionPopupMaxRows, len(m.atMatches))
		start := adjustScrollOffset(m.atCursor, m.atOffset, limit, len(m.atMatches))
		idx := start + rowIdx
		if idx < 0 || idx >= min(len(m.atMatches), start+limit) {
			return nil, true
		}
		m.atCursor = idx
		m.acceptAtCompletion(m.atMatches[idx])
		m.resizeViewports()
		return nil, true
	}
	return nil, false
}

func (m *Model) openModelPicker(s *session) tea.Cmd {
	if s == nil || s.models == nil || len(s.models.AvailableModels) == 0 {
		return m.setNotice("agent exposes no model list via ACP")
	}
	opts := make([]pickerOption, 0, len(s.models.AvailableModels))
	cursor := 0
	for i, md := range s.models.AvailableModels {
		cur := md.ModelID == s.currentModel
		if cur {
			cursor = i
		}
		opts = append(opts, pickerOption{
			id:      md.ModelID,
			name:    md.Name,
			desc:    md.Description,
			current: cur,
		})
	}
	m.pickerKind = pickerModel
	m.pickerSubtitle = "Switch active agent model"
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = opts
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.filterPicker()
	if cursor < len(m.pickerMatches) {
		m.pickerCursor = cursor
	}
	m.overlay = overlayPicker
	return nil
}

func (m *Model) openModePicker(s *session) tea.Cmd {
	if s == nil || s.modes == nil || len(s.modes.AvailableModes) == 0 {
		return m.setNotice("agent exposes no modes via ACP")
	}
	opts := make([]pickerOption, 0, len(s.modes.AvailableModes))
	cursor := 0
	for i, md := range s.modes.AvailableModes {
		cur := md.ID == s.currentMode
		if cur {
			cursor = i
		}
		opts = append(opts, pickerOption{
			id:      md.ID,
			name:    md.Name,
			desc:    md.Description,
			current: cur,
		})
	}
	m.pickerKind = pickerMode
	m.pickerSubtitle = "Switch active session mode"
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = opts
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.filterPicker()
	if cursor < len(m.pickerMatches) {
		m.pickerCursor = cursor
	}
	m.overlay = overlayPicker
	return nil
}

func (m *Model) openThinkingPicker(s *session) tea.Cmd {
	if s == nil || s.thoughtLevels == nil || len(s.thoughtLevels.AvailableLevels) == 0 {
		return m.setNotice("agent exposes no thinking levels via ACP")
	}
	opts := make([]pickerOption, 0, len(s.thoughtLevels.AvailableLevels))
	cursor := 0
	for i, lv := range s.thoughtLevels.AvailableLevels {
		cur := lv.Value == s.currentThoughtLevel
		if cur {
			cursor = i
		}
		name := lv.Name
		if name == "" {
			name = lv.Value
		}
		opts = append(opts, pickerOption{
			id:      lv.Value,
			name:    name,
			desc:    lv.Description,
			current: cur,
		})
	}
	m.pickerKind = pickerThinking
	m.pickerSubtitle = "Switch thinking/effort level"
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = opts
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.filterPicker()
	if cursor < len(m.pickerMatches) {
		m.pickerCursor = cursor
	}
	m.overlay = overlayPicker
	return nil
}

func (m *Model) openThemePicker() tea.Cmd {
	cat := styles.ThemeCatalog()
	opts := make([]pickerOption, 0, len(cat))
	cursor := 0
	for i, info := range cat {
		cur := strings.EqualFold(info.Name, m.cfg.Theme)
		if cur {
			cursor = i
		}
		opts = append(opts, pickerOption{
			id:      info.Name,
			name:    info.Label,
			desc:    info.Description,
			current: cur,
		})
	}
	m.pickerKind = pickerTheme
	m.pickerPrevTheme = m.cfg.Theme
	m.pickerSubtitle = "Live preview — enter saves default theme, esc reverts"
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = opts
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.filterPicker()
	if cursor < len(m.pickerMatches) {
		m.pickerCursor = cursor
	}
	m.overlay = overlayPicker
	return nil
}

func (m *Model) previewSelectedTheme() {
	if m.pickerKind != pickerTheme || len(m.pickerMatches) == 0 || m.pickerCursor >= len(m.pickerMatches) {
		return
	}
	m.cfg.Theme = m.pickerMatches[m.pickerCursor].id
	m.rebuildTheme()
}

func (m *Model) openRenamePicker(s *session) tea.Cmd {
	if s == nil {
		return m.setNotice("no active session")
	}
	m.pickerKind = pickerRename
	m.pickerSubtitle = "Rename current session"
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = nil
	m.pickerMatches = nil
	m.pickerCursor = 0
	m.pickerFilter.SetValue(s.title)
	m.pickerFilter.CursorEnd()
	m.pickerFilter.Focus()
	m.overlay = overlayPicker
	return nil
}

func (m *Model) openUnknownCmdPicker(s *session, fullText, cmdName string) tea.Cmd {
	agentLabel := "The agent"
	if s != nil && s.agent.Name != "" {
		agentLabel = s.agent.Name
	}
	m.unknownCmdText = fullText
	m.pickerKind = pickerUnknownCmd
	m.pickerSubtitle = fmt.Sprintf("%s does not advertise /%s", agentLabel, cmdName)
	m.pickerLoading = false
	m.pickerErr = ""
	m.pickerAll = []pickerOption{
		{id: "send", name: "Send as text", desc: fullText},
		{id: "cancel", name: "Cancel", desc: "Keep editing in composer"},
	}
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.filterPicker()
	m.overlay = overlayPicker
	return nil
}

func (m *Model) openResumePicker(s *session) tea.Cmd {
	m.pickerKind = pickerResume
	m.pickerAll = nil
	m.pickerMatches = nil
	m.pickerCursor = 0
	m.pickerErr = ""
	m.pickerFilter.SetValue("")
	m.pickerFilter.Focus()
	m.overlay = overlayPicker

	if s != nil && s.client != nil && s.client.Capabilities.CanListSessions() {
		m.pickerLoading = true
		m.pickerSubtitle = fmt.Sprintf("Loading sessions from %s (%s)…", s.agent.Name, prettyDir(s.cwd))
		sid := s.id
		client := s.client
		cwd := s.cwd
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			list, err := client.ListAllSessions(ctx, cwd, 10)
			return resumeListMsg{sessionID: sid, sessions: list, err: err}
		}
	}

	m.pickerLoading = false
	canResume := s != nil && s.client != nil && s.client.Capabilities.CanResumeSession()
	canLoad := s != nil && s.client != nil && s.client.Capabilities.CanLoadSession()
	if canResume {
		m.pickerSubtitle = "No session/list advertised — local Coffin sessions (restores via session/resume)"
	} else if canLoad {
		m.pickerSubtitle = "No session/list advertised — local Coffin sessions (restores via session/load)"
	} else {
		m.pickerSubtitle = "Agent cannot list, resume, or load sessions — local transcripts only"
	}
	if m.db == nil {
		m.pickerErr = "local session store is unavailable"
		return nil
	}
	list, err := m.db.SearchSessions("", true, 100)
	if err != nil {
		m.pickerErr = err.Error()
		return nil
	}
	var opts []pickerOption
	for _, ss := range list {
		if s != nil && ss.AgentIdentity != s.agent.Identity {
			continue
		}
		desc := formatTimestamp(ss.LastUsed)
		if ss.CWD != "" {
			if desc != "" {
				desc += " · "
			}
			desc += prettyDir(ss.CWD)
		}
		if !canResume && !canLoad {
			desc += " (local transcript only)"
		}
		opts = append(opts, pickerOption{
			id:            ss.AgentSessionID,
			name:          ss.Title,
			desc:          desc,
			sessionID:     ss.AgentSessionID,
			sessionPK:     ss.ID,
			cwd:           ss.CWD,
			agentName:     ss.Agent,
			agentIdentity: ss.AgentIdentity,
			agentCmd:      ss.Command,
			localOnly:     !canResume && !canLoad,
			canRestore:    canResume || canLoad,
		})
	}
	m.pickerAll = opts
	m.filterPicker()
	return nil
}

func (m *Model) filterPicker() {
	q := strings.ToLower(strings.TrimSpace(m.pickerFilter.Value()))
	var out []pickerOption
	for _, opt := range m.pickerAll {
		if q == "" || strings.Contains(strings.ToLower(opt.name+" "+opt.id+" "+opt.desc), q) {
			out = append(out, opt)
		}
	}
	m.pickerMatches = out
	m.pickerCursor = 0
}

func (m Model) handlePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.pickerKind == pickerRename {
		switch key {
		case "esc":
			m.overlay = overlayNone
			m.pickerKind = pickerNone
			return m, nil
		case "enter":
			title := strings.TrimSpace(m.pickerFilter.Value())
			m.overlay = overlayNone
			m.pickerKind = pickerNone
			if title == "" {
				return m, m.setNotice("title cannot be empty")
			}
			return m.submitInput("/rename " + title)
		}
		var cmd tea.Cmd
		m.pickerFilter, cmd = m.pickerFilter.Update(msg)
		return m, cmd
	}
	switch key {
	case "esc":
		kind := m.pickerKind
		rawText := m.unknownCmdText
		prevTheme := m.pickerPrevTheme
		m.overlay = overlayNone
		m.pickerKind = pickerNone
		m.pickerPrevTheme = ""
		m.unknownCmdText = ""
		if kind == pickerTheme && prevTheme != "" && m.cfg.Theme != prevTheme {
			m.cfg.Theme = prevTheme
			m.rebuildTheme()
		}
		if kind == pickerUnknownCmd && rawText != "" {
			m.input.SetValue(rawText)
			m.input.CursorEnd()
		}
		return m, nil
	case "up", "ctrl+p":
		if m.pickerCursor > 0 {
			m.pickerCursor--
			m.previewSelectedTheme()
		}
		return m, nil
	case "down", "ctrl+n":
		if m.pickerCursor < len(m.pickerMatches)-1 {
			m.pickerCursor++
			m.previewSelectedTheme()
		}
		return m, nil
	case "pgup":
		m.pickerCursor = max(0, m.pickerCursor-8)
		m.previewSelectedTheme()
		return m, nil
	case "pgdown":
		m.pickerCursor = clampIndex(m.pickerCursor+8, len(m.pickerMatches))
		m.previewSelectedTheme()
		return m, nil
	case "enter":
		if len(m.pickerMatches) == 0 || m.pickerCursor >= len(m.pickerMatches) {
			return m, nil
		}
		sel := m.pickerMatches[m.pickerCursor]
		kind := m.pickerKind
		rawText := m.unknownCmdText
		m.overlay = overlayNone
		m.pickerKind = pickerNone
		m.pickerPrevTheme = ""
		m.unknownCmdText = ""
		if kind == pickerTheme {
			return m.submitInput("/theme " + sel.id)
		}
		if kind == pickerUnknownCmd {
			if sel.id == "send" && rawText != "" {
				return m.submitInputWithOpts(rawText, true)
			}
			m.input.SetValue(rawText)
			m.input.CursorEnd()
			return m, nil
		}
		if kind == pickerResume {
			if sel.localOnly {
				return m, m.setNotice("agent does not support session/resume or session/load; open /sessions for local transcript search")
			}
			a, ok := agents.Find(sel.agentIdentity)
			if !ok {
				if sel.agentCmd != "" {
					a = agents.Custom(sel.agentCmd)
					a.Name = sel.agentName
					a.Identity = sel.agentIdentity
				} else if s := m.activeSession(); s != nil {
					a = s.agent
				} else {
					return m, m.setNotice("unknown agent for session")
				}
			}
			cwd := sel.cwd
			if cwd == "" {
				cwd = m.activeProjectRoot()
			}
			return m.launchSession(a, sel.sessionID, sel.sessionPK, sel.name, cwd)
		}
		s := m.activeSession()
		if s == nil || s.client == nil {
			return m, m.setNotice("no active session")
		}
		if kind == pickerModel {
			return m.submitInput("/model " + sel.id)
		}
		if kind == pickerThinking {
			return m.submitInput("/thinking " + sel.id)
		}
		return m.submitInput("/mode " + sel.id)
	}
	var cmd tea.Cmd
	m.pickerFilter, cmd = m.pickerFilter.Update(msg)
	m.filterPicker()
	m.previewSelectedTheme()
	return m, cmd
}
