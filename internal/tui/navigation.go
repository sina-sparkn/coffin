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

	if key == "ctrl+z" {
		return m, tea.Suspend
	}

	if m.width > 0 && m.height > 0 && (m.width < minTermWidth || m.height < minTermHeight) {
		if key == "q" || key == "ctrl+c" {
			return m.confirmQuit()
		}
		return m, nil
	}

	if key == "ctrl+c" {
		if m.overlay == overlayQuit {
			return m.confirmQuit()
		}
		// Per /tui-design: an idle quit with nothing to lose exits immediately.
		hasDraft := strings.TrimSpace(m.input.Value()) != ""
		if len(m.sessions) == 0 && !hasDraft {
			return m.confirmQuit()
		}
		m.quitCursor = 0
		m.overlay = overlayQuit
		return m, nil
	}

	if m.mode == modeOnboarding && m.overlay == overlayNone {
		return m.handleOnboardingKey(msg)
	}

	switch m.overlay {
	case overlayPermission:
		return m.handlePermissionKey(key)
	case overlaySessions:
		return m.handleSessionsKey(msg)
	case overlayChanges:
		return m.handleChangesKey(key)
	case overlaySettings:
		return m.handleSettingsKey(key)
	case overlayNotices:
		return m.handleNoticesKey(key)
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
		return m.handleHelpKey(key)
	case overlayQuit:
		return m.handleQuitKey(key)
	}

	if key == "f1" || key == m.cfg.Keybindings.Help {
		m.openHelpModal()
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
	if m.mode == modeChat && key == m.cfg.Keybindings.Tools {
		return m, m.toggleExpandTools()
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
		if !m.userToggledDirs {
			m.dirs.open = false
		}
		m.mode = modeLauncher
		m.launcherFilter.Focus()
		return m, nil
	case m.cfg.Keybindings.Sidebar:
		m.sidebarOpen = !m.sidebarOpen
		m.ensureMarkdownRenderer()
		m.resizeViewports()
		return m, nil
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
	case "ctrl+[", "alt+left":
		return m, m.switchTab(-1)
	case "ctrl+]", "alt+right":
		return m, m.switchTab(1)
	case "ctrl+w":
		if strings.TrimSpace(m.input.Value()) == "" {
			return m.closeActiveSession()
		}
	case "ctrl+v":
		return m, readClipboardCmd()
	case "backspace":
		if s != nil && m.input.Value() == "" && len(s.attachments) > 0 {
			last := s.attachments[len(s.attachments)-1]
			s.attachments = s.attachments[:len(s.attachments)-1]
			m.resizeViewports()
			return m, m.setNoticeKind(styles.BadgeKindInfo, "removed "+filepath.Base(last.relPath))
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
			prefix := "/" + sel.name + " "
			if !sel.builtin && isBuiltinName(sel.name) {
				prefix = "/agent:" + sel.name + " "
			}
			m.input.SetValue(prefix)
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
		return m.openAndFocusDirs()

	case "shift+enter", "alt+enter", "ctrl+j":
		m.input.InsertString("\n")
		m.updateCompletions()
		m.syncComposerHeight()
		return m, nil

	case "enter":
		text := strings.TrimSpace(m.input.Value())
		hasAttach := s != nil && len(s.attachments) > 0
		if text == "" && !hasAttach {
			return m, nil
		}
		// Keep prompt text in the composer when the active agent has already exited.
		if s != nil && s.state == stateExited && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "!") && !strings.HasPrefix(text, "$") {
			return m, m.setNotice("agent exited — prompt kept")
		}
		if hasAttach {
			var tokens []string
			for _, a := range s.attachments {
				tok := "@" + a.relPath
				if strings.Contains(a.relPath, " ") {
					tok = `@"` + a.relPath + `"`
				}
				tokens = append(tokens, tok)
			}
			if text == "" {
				text = strings.Join(tokens, " ")
			} else {
				text += "\n" + strings.Join(tokens, " ")
			}
			s.attachments = nil
		}
		m.input.Reset()
		m.atActive = false
		m.slActive = false
		m.histIdx = -1
		m.histDraft = ""
		m.syncComposerHeight()
		if hasAttach {
			m.resizeViewports()
		}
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
	if (key == "enter" || key == "a" || key == "s" || key == "A") && time.Since(p.shownAt) < permGrace {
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
	case "s":
		chosen = findPermByKind(p.opts, "allow_session")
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
