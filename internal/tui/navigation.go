package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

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
		return m.handleSessionsKey(msg)
	case overlayChanges:
		return m.handleChangesKey(key)
	case overlayTranscriptSearch:
		return m.handleTranscriptSearchKey(msg)
	case overlayPalette:
		return m.handlePaletteKey(msg)
	case overlayPicker:
		return m.handlePickerKey(msg)
	case overlayDoctor:
		if key == "esc" || key == "enter" || key == "q" || key == "f1" || key == m.cfg.Keybindings.Help {
			m.overlay = overlayNone
		}
		return m, nil
	case overlayHelp:
		if key == "esc" || key == "f1" || key == m.cfg.Keybindings.Help || key == "enter" || key == "q" {
			m.overlay = overlayNone
		}
		return m, nil
	}

	if key == "f1" || key == m.cfg.Keybindings.Help {
		m.overlay = overlayHelp
		return m, nil
	}
	if key == m.cfg.Keybindings.Palette {
		m.openPalette()
		return m, nil
	}
	if key == m.cfg.Keybindings.Files {
		m.userToggledDirs = true
		m.dirs.open = !m.dirs.open
		if !m.dirs.open {
			m.dirs.focused = false
			m.dirs.filter.Blur()
			m.focusMainInput()
		} else if m.dirWidth() > 0 {
			m.dirs.reload()
		} else {
			return m, m.setNotice(fmt.Sprintf("terminal too narrow for DIRS (%d cols, need 64+)", m.width))
		}
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil
	}
	if key == "shift+tab" {
		return m.openAndFocusDirs()
	}
	if key == m.cfg.Keybindings.Sessions {
		return m, m.openSessionsModal()
	}

	if m.dirs.focused && m.dirWidth() > 0 {
		return m.handleDirKey(msg)
	}

	if m.mode == modeLauncher {
		return m.handleLauncherKey(msg)
	}

	if m.convSearchActive {
		return m.handleConvSearchKey(msg)
	}

	switch key {
	case "ctrl+n":
		m.agentAvail = refreshAvailability(m.catalog)
		m.refreshLastSession()
		m.filterCatalog()
		m.mode = modeLauncher
		m.launcherFilter.Focus()
		return m, nil
	case m.cfg.Keybindings.Sidebar:
		m.sidebarOpen = !m.sidebarOpen
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil
	case m.cfg.Keybindings.Tools:
		m.expandTools = !m.expandTools
		if s := m.activeSession(); s != nil {
			m.refreshViewport(s)
		}
		label := "tool cards: compact"
		if m.expandTools {
			label = "tool cards: expanded"
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, label)
	case m.cfg.Keybindings.Changes:
		m.openChangesModal()
		return m, nil
	case m.cfg.Keybindings.Search:
		m.openConvSearch()
		return m, nil
	case "alt+e":
		if s := m.activeSession(); s != nil && len(s.queue) > 0 {
			last := len(s.queue) - 1
			m.input.SetValue(s.queue[last])
			m.input.CursorEnd()
			s.queue = s.queue[:last]
			m.syncComposerHeight()
			m.resizeViewports()
			return m, m.setNoticeKind(styles.BadgeKindInfo, "editing queued prompt")
		}
		return m, nil
	case "alt+d":
		if s := m.activeSession(); s != nil && len(s.queue) > 0 {
			s.queue = s.queue[:len(s.queue)-1]
			m.resizeViewports()
			return m, m.setNoticeKind(styles.BadgeKindInfo, "removed queued prompt")
		}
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

func (m Model) openAndFocusDirs() (tea.Model, tea.Cmd) {
	if m.width < 64 {
		return m, m.setNotice(fmt.Sprintf("terminal too narrow for DIRS (%d cols, need 64+)", m.width))
	}
	if !m.dirs.open {
		m.userToggledDirs = true
		m.dirs.open = true
		m.dirs.reload()
		m.ensureMarkdownRenderer()
		m.resizeViewports()
	}
	m.toggleDirFocus()
	return m, nil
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
		// Confine @-attach strictly to the active session's project root when in chat.
		root := m.activeProjectRoot()
		resolved, err := acp.ResolveWithinRoot(root, target)
		if err != nil {
			return m, m.setNotice("file outside active session root")
		}
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return m, m.setNotice("open file's folder first to @-attach")
		}
		if m.mode == modeChat {
			token := "@" + rel + " "
			if strings.Contains(rel, " ") {
				token = `@"` + rel + `" `
			}
			m.input.InsertString(token)
			m.toggleDirFocus()
			return m, m.setNoticeKind(styles.BadgeKindInfo, "attached "+rel)
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, "file: "+rel)
	}
	var cmd tea.Cmd
	m.dirs.filter, cmd = m.dirs.filter.Update(msg)
	m.dirs.applyFilter()
	return m, cmd
}

func (m *Model) activeProjectRoot() string {
	if m.mode == modeChat {
		if s := m.activeSession(); s != nil && s.cwd != "" {
			return s.cwd
		}
	}
	return m.cwd
}

func (m *Model) switchCWD(newDir string) tea.Cmd {
	m.cwd = newDir
	m.branch = detectGitBranch(newDir)
	m.promptHist = store.LoadHistory(newDir, "prompt")
	m.shellHist = store.LoadHistory(newDir, "shell")
	m.histIdx = -1
	m.histDraft = ""
	m.refreshLastSession()
	if m.mode == modeChat {
		return m.setNotice("cwd: " + prettyDir(newDir) + " (^n new session here)")
	}
	return tea.Batch(indexFilesCmd(newDir), m.setNoticeKind(styles.BadgeKindInfo, "cwd: "+prettyDir(newDir)))
}

func (m Model) handleLauncherKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "tab":
		return m.openAndFocusDirs()
	case "ctrl+f":
		m.showMissingAgents = !m.showMissingAgents
		m.filterCatalog()
		if m.showMissingAgents {
			return m, m.setNoticeKind(styles.BadgeKindInfo, "showing all agents")
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, "collapsed uninstalled agents")
	case "alt+r":
		if m.lastSession != nil {
			return m.resumeStoredSession(*m.lastSession)
		}
		return m, nil
	case "esc":
		if len(m.sessions) > 0 {
			m.mode = modeChat
			m.input.Focus()
			if s := m.activeSession(); s != nil {
				if s.dirty {
					m.refreshViewport(s)
				}
				return m, indexFilesCmd(s.cwd)
			}
			return m, nil
		}
		m.stopAll()
		return m, tea.Quit
	case "up":
		m.moveLauncherCursor(-1, false)
		return m, nil
	case "down":
		m.moveLauncherCursor(1, false)
		return m, nil
	case "left":
		m.moveLauncherCursor(-1, true)
		return m, nil
	case "right":
		m.moveLauncherCursor(1, true)
		return m, nil
	case "ctrl+p":
		m.moveLauncherCursor(-1, true)
		return m, nil
	case "ctrl+n":
		m.moveLauncherCursor(1, true)
		return m, nil
	case "pgup":
		m.moveLauncherCursor(-2, false)
		return m, nil
	case "pgdown":
		m.moveLauncherCursor(2, false)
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
		_, _, ordered, _ := m.launcherGridSections()
		if len(ordered) > 0 && m.launcherCursor < len(ordered) {
			a := ordered[m.launcherCursor]
			return m.launchSession(a, "", 0, "", m.cwd)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.launcherFilter, cmd = m.launcherFilter.Update(msg)
	m.filterCatalog()
	return m, cmd
}

func (m Model) handleChatKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	s := m.activeSession()

	switch key {
	case "ctrl+[":
		return m, m.switchTab(-1)
	case "ctrl+]":
		return m, m.switchTab(1)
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
	case "home":
		if s != nil && strings.TrimSpace(m.input.Value()) == "" {
			s.followBottom = false
			s.vp.GotoTop()
			return m, nil
		}
	case "end":
		if s != nil && strings.TrimSpace(m.input.Value()) == "" {
			s.followBottom = true
			s.vp.GotoBottom()
			return m, nil
		}
	}
	if strings.HasPrefix(key, "alt+") && len(key) == 5 && key[4] >= '1' && key[4] <= '9' {
		idx := int(key[4] - '1')
		if idx < len(m.sessions) {
			m.activeIdx = idx
			m.clearNotice()
			if ss := m.activeSession(); ss != nil {
				ss.unread = false
				if ss.dirty {
					m.refreshViewport(ss)
				}
				m.updateCompletions()
				m.resizeViewports()
				return m, indexFilesCmd(ss.cwd)
			}
		}
		return m, nil
	}

	// Completion popups capture navigation keys.
	if m.atActive && len(m.atMatches) > 0 {
		switch key {
		case "up", "ctrl+p":
			m.moveAtCursor(-1)
			return m, nil
		case "down":
			m.moveAtCursor(1)
			return m, nil
		case "pgup":
			m.moveAtCursor(-completionPopupMaxRows)
			return m, nil
		case "pgdown":
			m.moveAtCursor(completionPopupMaxRows)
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
		case "up", "ctrl+p":
			m.moveSlashCursor(-1)
			return m, nil
		case "down":
			m.moveSlashCursor(1)
			return m, nil
		case "pgup":
			m.moveSlashCursor(-completionPopupMaxRows)
			return m, nil
		case "pgdown":
			m.moveSlashCursor(completionPopupMaxRows)
			return m, nil
		case "tab":
			sel := m.slMatches[m.slCursor]
			m.input.SetValue("/" + sel.name + " ")
			m.input.CursorEnd()
			m.slActive = false
			m.resizeViewports()
			return m, nil
		case "enter":
			return m.acceptSlashSelection(m.slMatches[m.slCursor])
		case "esc":
			m.slActive = false
			m.resizeViewports()
			return m, nil
		}
	}

	switch key {
	case "esc":
		if s != nil && s.shellCancel != nil {
			s.shellCancel()
			s.shellCancel = nil
			return m, m.setNotice("cancelling shell command…")
		}
		if s != nil && s.state == stateConnecting && s.client != nil {
			s.client.Stop()
			s.state = stateExited
			s.busySince = time.Time{}
			m.refreshViewport(s)
			return m, m.setNotice("cancelled connection")
		}
		if s != nil && s.state == stateBusy && s.client != nil {
			if s.turnCancel != nil {
				s.turnCancel()
			}
			_ = s.client.Cancel()
			return m, m.setNotice("cancelling turn…")
		}
		return m, nil

	case "tab":
		if strings.TrimSpace(m.input.Value()) == "" {
			return m.openAndFocusDirs()
		}

	case "shift+enter", "alt+enter", "ctrl+j":
		m.input.InsertString("\n")
		m.updateCompletions()
		m.syncComposerHeight()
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
		m.syncComposerHeight()
		return m.submitInput(text)

	case "up":
		if m.input.Line() == 0 && (m.histIdx != -1 || strings.TrimSpace(m.input.Value()) == "") {
			m.recallHistory(-1)
			m.syncComposerHeight()
			return m, nil
		}
	case "down":
		if m.histIdx != -1 && m.input.Line() >= m.input.LineCount()-1 {
			m.recallHistory(1)
			m.syncComposerHeight()
			return m, nil
		}
	}

	wasPopup := m.atActive || m.slActive
	wasH := m.composerInputHeight()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if msg.String() != "up" && msg.String() != "down" {
		m.histIdx = -1
	}
	m.updateCompletions()
	if (m.atActive || m.slActive) != wasPopup || m.composerInputHeight() != wasH {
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
	case "pgup", "ctrl+u":
		p.scroll = max(0, p.scroll-max(3, m.height/3))
		return m, nil
	case "pgdown", "ctrl+d":
		p.scroll += max(3, m.height/3)
		return m, nil
	case "f":
		p.fullscreen = !p.fullscreen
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

func (m *Model) openSessionsModal() tea.Cmd {
	if m.db == nil {
		return m.setNotice("session store unavailable")
	}
	m.sessFilter.SetValue("")
	m.sessFilter.Focus()
	m.sessRenaming = false
	m.sessConfirmID = 0
	if err := m.reloadSessionsList(); err != nil {
		return m.setNoticeKind(styles.BadgeKindError, "load sessions failed: "+err.Error())
	}
	m.overlay = overlaySessions
	return nil
}

func (m *Model) reloadSessionsList() error {
	if m.db == nil {
		return nil
	}
	list, err := m.db.SearchSessions(m.sessFilter.Value(), m.sessShowArch, 50)
	if err != nil {
		return err
	}
	m.savedSessions = list
	if m.sessCursor >= len(m.savedSessions) {
		m.sessCursor = max(0, len(m.savedSessions)-1)
	}
	return nil
}

func (m Model) handleSessionsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.sessRenaming {
		switch key {
		case "esc":
			m.sessRenaming = false
			m.sessRename.Blur()
			m.sessFilter.Focus()
			return m, nil
		case "enter":
			newTitle := strings.TrimSpace(m.sessRename.Value())
			var noticeCmd tea.Cmd
			if newTitle != "" && len(m.savedSessions) > 0 && m.sessCursor < len(m.savedSessions) {
				sel := m.savedSessions[m.sessCursor]
				if m.db != nil {
					if err := m.db.RenameSession(sel.ID, newTitle); err != nil {
						m.sessRenaming = false
						m.sessRename.Blur()
						m.sessFilter.Focus()
						return m, m.setNoticeKind(styles.BadgeKindError, "rename failed: "+err.Error())
					}
				}
				for _, s := range m.sessions {
					if s.sessionPK == sel.ID {
						s.title = newTitle
					}
				}
				noticeCmd = m.setNoticeKind(styles.BadgeKindSuccess, "session renamed")
			}
			m.sessRenaming = false
			m.sessRename.Blur()
			m.sessFilter.Focus()
			if err := m.reloadSessionsList(); err != nil {
				return m, m.setNoticeKind(styles.BadgeKindError, "reload sessions failed: "+err.Error())
			}
			m.refreshLastSession()
			return m, noticeCmd
		}
		var cmd tea.Cmd
		m.sessRename, cmd = m.sessRename.Update(msg)
		return m, cmd
	}

	switch key {
	case "esc":
		m.sessConfirmID = 0
		m.overlay = overlayNone
		return m, nil
	case "up", "ctrl+p":
		m.sessConfirmID = 0
		if m.sessCursor > 0 {
			m.sessCursor--
		}
		return m, nil
	case "down", "ctrl+n":
		m.sessConfirmID = 0
		if m.sessCursor < len(m.savedSessions)-1 {
			m.sessCursor++
		}
		return m, nil
	case "ctrl+a":
		m.sessConfirmID = 0
		m.sessShowArch = !m.sessShowArch
		if err := m.reloadSessionsList(); err != nil {
			m.sessShowArch = !m.sessShowArch
			return m, m.setNoticeKind(styles.BadgeKindError, "load sessions failed: "+err.Error())
		}
		return m, nil
	case "f2":
		if len(m.savedSessions) > 0 && m.sessCursor < len(m.savedSessions) {
			m.sessRenaming = true
			m.sessFilter.Blur()
			m.sessRename.SetValue(m.savedSessions[m.sessCursor].Title)
			m.sessRename.CursorEnd()
			m.sessRename.Focus()
		}
		return m, nil
	case "delete", "ctrl+x":
		if len(m.savedSessions) == 0 || m.sessCursor >= len(m.savedSessions) {
			return m, nil
		}
		sel := m.savedSessions[m.sessCursor]
		if m.sessConfirmID != sel.ID {
			m.sessConfirmID = sel.ID
			return m, nil
		}
		if m.db != nil {
			if err := m.db.DeleteSession(sel.ID); err != nil {
				m.sessConfirmID = 0
				return m, m.setNoticeKind(styles.BadgeKindError, "delete failed: "+err.Error())
			}
		}
		m.sessConfirmID = 0
		if err := m.reloadSessionsList(); err != nil {
			return m, m.setNoticeKind(styles.BadgeKindError, "reload sessions failed: "+err.Error())
		}
		m.refreshLastSession()
		return m, m.setNoticeKind(styles.BadgeKindInfo, "deleted session: "+sel.Title)
	case "enter":
		m.sessConfirmID = 0
		if len(m.savedSessions) == 0 || m.sessCursor >= len(m.savedSessions) {
			return m, nil
		}
		sel := m.savedSessions[m.sessCursor]
		return m.resumeStoredSession(sel)
	}
	m.sessConfirmID = 0
	var cmd tea.Cmd
	m.sessFilter, cmd = m.sessFilter.Update(msg)
	if err := m.reloadSessionsList(); err != nil {
		return m, tea.Batch(cmd, m.setNoticeKind(styles.BadgeKindError, "search failed: "+err.Error()))
	}
	return m, cmd
}

func (m Model) resumeStoredSession(sel store.Session) (tea.Model, tea.Cmd) {
	a, ok := agents.Find(sel.AgentIdentity)
	if !ok {
		if sel.Command != "" {
			a = agents.Custom(sel.Command)
			a.Name = sel.Agent
			a.Identity = sel.AgentIdentity
		} else {
			m.overlay = overlayNone
			return m, m.setNotice("unknown agent command for session")
		}
	}
	cwd := sel.CWD
	if cwd == "" {
		cwd = m.cwd
	}
	m.overlay = overlayNone
	return m.launchSession(a, sel.AgentSessionID, sel.ID, sel.Title, cwd)
}

func (m *Model) openPalette() {
	m.paletteAll = []paletteAction{
		{id: "model", title: "Switch Model", desc: "Choose active model for current agent", key: "/model"},
		{id: "mode", title: "Switch Mode", desc: "Choose active session mode", key: "/mode"},
		{id: "new", title: "New Agent Session", desc: "Open Agent Store", key: "ctrl+n"},
		{id: "sessions", title: "Browse Sessions", desc: "Search, rename, archive, resume", key: m.cfg.Keybindings.Sessions},
		{id: "changes", title: "Changes Panel", desc: "Inspect, copy, or revert ACP file writes", key: m.cfg.Keybindings.Changes},
		{id: "find", title: "Find in Conversation", desc: "Jump between matches, prompts, errors, tools", key: m.cfg.Keybindings.Search},
		{id: "search", title: "Search Saved Transcripts", desc: "Full-text search across local SQLite history", key: "/search"},
		{id: "files", title: "Toggle Files Panel", desc: "Show or hide left file finder", key: m.cfg.Keybindings.Files},
		{id: "sidebar", title: "Toggle Info Sidebar", desc: "Plan, mode, usage, terminals", key: m.cfg.Keybindings.Sidebar},
		{id: "tools", title: "Toggle Tool Details", desc: "Expand or collapse tool cards", key: m.cfg.Keybindings.Tools},
		{id: "thoughts", title: "Toggle Thinking Blocks", desc: "Show or hide agent reasoning", key: "/thoughts"},
		{id: "copy", title: "Copy Last Reply", desc: "Copy latest assistant text to clipboard", key: "/copy"},
		{id: "export", title: "Export Conversation", desc: "Save current chat as Markdown", key: "/export"},
		{id: "doctor", title: "Diagnostics", desc: "Inspect agents, DB, logs, capabilities", key: "/doctor"},
		{id: "help", title: "Keyboard Shortcuts", desc: "Open help overlay", key: m.cfg.Keybindings.Help},
		{id: "quit", title: "Quit Coffin", desc: "Stop agents and exit", key: "ctrl+c"},
	}
	m.paletteFilter.SetValue("")
	m.paletteFilter.Focus()
	m.filterPalette()
	m.overlay = overlayPalette
}

func (m *Model) filterPalette() {
	q := strings.ToLower(strings.TrimSpace(m.paletteFilter.Value()))
	var out []paletteAction
	for _, a := range m.paletteAll {
		if q == "" || strings.Contains(strings.ToLower(a.title+" "+a.desc+" "+a.id), q) {
			out = append(out, a)
		}
	}
	m.paletteMatches = out
	m.paletteCursor = 0
}

func (m Model) handlePaletteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		m.overlay = overlayNone
		return m, nil
	case "up", "ctrl+p":
		if m.paletteCursor > 0 {
			m.paletteCursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.paletteCursor < len(m.paletteMatches)-1 {
			m.paletteCursor++
		}
		return m, nil
	case "enter":
		if len(m.paletteMatches) == 0 || m.paletteCursor >= len(m.paletteMatches) {
			return m, nil
		}
		act := m.paletteMatches[m.paletteCursor]
		m.overlay = overlayNone
		return m.runPaletteAction(act.id)
	}
	var cmd tea.Cmd
	m.paletteFilter, cmd = m.paletteFilter.Update(msg)
	m.filterPalette()
	return m, cmd
}

func (m Model) runPaletteAction(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "model":
		return m.submitInput("/model")
	case "mode":
		return m.submitInput("/mode")
	case "new":
		m.agentAvail = refreshAvailability(m.catalog)
		m.refreshLastSession()
		m.filterCatalog()
		m.mode = modeLauncher
		m.launcherFilter.Focus()
		return m, nil
	case "sessions":
		return m, m.openSessionsModal()
	case "changes":
		m.openChangesModal()
		return m, nil
	case "find":
		m.openConvSearch()
		return m, nil
	case "search":
		return m, m.openTranscriptSearch("")
	case "files":
		m.userToggledDirs = true
		m.dirs.open = !m.dirs.open
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil
	case "sidebar":
		m.sidebarOpen = !m.sidebarOpen
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil
	case "tools":
		m.expandTools = !m.expandTools
		if s := m.activeSession(); s != nil {
			m.refreshViewport(s)
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("tool details expanded: %v", m.expandTools))
	case "thoughts":
		m.showThoughts = !m.showThoughts
		if s := m.activeSession(); s != nil {
			m.refreshViewport(s)
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("thoughts: %v", m.showThoughts))
	case "copy":
		return m.copyLastReply()
	case "export":
		return m.exportConversation("")
	case "doctor":
		m.overlay = overlayDoctor
		return m, nil
	case "help":
		m.overlay = overlayHelp
		return m, nil
	case "quit":
		m.stopAll()
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) openChangesModal() {
	m.changesCursor = 0
	m.changesScroll = 0
	m.changesConfirm = ""
	m.overlay = overlayChanges
}

func (m Model) handleChangesKey(key string) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	switch key {
	case "esc", "q":
		m.changesConfirm = ""
		m.overlay = overlayNone
		return m, nil
	case "up", "k":
		m.changesConfirm = ""
		if m.changesCursor > 0 {
			m.changesCursor--
			m.changesScroll = 0
		}
		return m, nil
	case "down", "j":
		m.changesConfirm = ""
		if s != nil && m.changesCursor < len(s.changeOrder)-1 {
			m.changesCursor++
			m.changesScroll = 0
		}
		return m, nil
	case "pgup", "ctrl+u":
		m.changesScroll = max(0, m.changesScroll-max(3, m.height/3))
		return m, nil
	case "pgdown", "ctrl+d":
		m.changesScroll += max(3, m.height/3)
		return m, nil
	case "c":
		if s == nil || len(s.changeOrder) == 0 || m.changesCursor >= len(s.changeOrder) {
			return m, nil
		}
		fc := s.changes[s.changeOrder[m.changesCursor]]
		diff := m.theme.RenderDiff(fc.path, fc.oldContent, fc.newContent, 120)
		return m, tea.Batch(tea.SetClipboard(diff), m.setNoticeKind(styles.BadgeKindSuccess, "copied diff for "+fc.path))
	case "r":
		if s == nil || len(s.changeOrder) == 0 || m.changesCursor >= len(s.changeOrder) {
			return m, nil
		}
		fc := s.changes[s.changeOrder[m.changesCursor]]
		if m.changesConfirm != fc.path {
			m.changesConfirm = fc.path
			return m, nil
		}
		m.changesConfirm = ""
		if err := m.revertFileChange(s, fc); err != nil {
			return m, m.setNoticeKind(styles.BadgeKindError, "revert failed: "+err.Error())
		}
		return m, m.setNoticeKind(styles.BadgeKindSuccess, "reverted "+fc.path)
	}
	return m, nil
}

func (m *Model) openConvSearch() {
	m.convSearchActive = true
	m.convSearchInput.Focus()
	m.input.Blur()
	m.updateConvSearch()
	m.resizeViewports()
}

func (m Model) handleConvSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		m.convSearchActive = false
		m.convSearchInput.Blur()
		m.input.Focus()
		m.resizeViewports()
		return m, nil
	case "tab":
		m.cycleConvSearchFilter()
		return m, nil
	case "enter":
		m.jumpToConvMatch(1)
		return m, nil
	case "shift+enter", "ctrl+p":
		m.jumpToConvMatch(-1)
		return m, nil
	}
	var cmd tea.Cmd
	m.convSearchInput, cmd = m.convSearchInput.Update(msg)
	m.updateConvSearch()
	if len(m.convSearchMatches) > 0 {
		m.jumpToConvMatch(0)
	}
	return m, cmd
}

func (m *Model) openTranscriptSearch(initial string) tea.Cmd {
	if m.db == nil {
		return m.setNotice("session store unavailable")
	}
	m.transcriptInput.SetValue(initial)
	m.transcriptInput.CursorEnd()
	m.transcriptInput.Focus()
	m.transcriptCursor = 0
	m.overlay = overlayTranscriptSearch
	if strings.TrimSpace(initial) != "" {
		res, err := m.db.SearchMessages(initial, 40)
		if err != nil {
			return m.setNoticeKind(styles.BadgeKindError, "search failed: "+err.Error())
		}
		m.transcriptResults = res
	} else {
		m.transcriptResults = nil
	}
	return nil
}

func (m Model) handleTranscriptSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc":
		m.overlay = overlayNone
		return m, nil
	case "up", "ctrl+p":
		if m.transcriptCursor > 0 {
			m.transcriptCursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.transcriptCursor < len(m.transcriptResults)-1 {
			m.transcriptCursor++
		}
		return m, nil
	case "enter":
		if len(m.transcriptResults) == 0 || m.transcriptCursor >= len(m.transcriptResults) || m.db == nil {
			return m, nil
		}
		sel := m.transcriptResults[m.transcriptCursor]
		list, err := m.db.SearchSessions("", true, 100)
		if err != nil {
			return m, m.setNoticeKind(styles.BadgeKindError, "load sessions failed: "+err.Error())
		}
		for _, ss := range list {
			if ss.ID == sel.SessionID {
				return m.resumeStoredSession(ss)
			}
		}
		return m, m.setNotice("session not found")
	}
	var cmd tea.Cmd
	m.transcriptInput, cmd = m.transcriptInput.Update(msg)
	if m.db != nil {
		res, err := m.db.SearchMessages(m.transcriptInput.Value(), 40)
		if err != nil {
			return m, tea.Batch(cmd, m.setNoticeKind(styles.BadgeKindError, "search failed: "+err.Error()))
		}
		m.transcriptResults = res
		m.transcriptCursor = 0
	}
	return m, cmd
}
