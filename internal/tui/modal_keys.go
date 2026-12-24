package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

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
	case "pgup":
		m.sessConfirmID = 0
		m.sessCursor = max(0, m.sessCursor-8)
		return m, nil
	case "pgdown":
		m.sessConfirmID = 0
		m.sessCursor = clampIndex(m.sessCursor+8, len(m.savedSessions))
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
	m.paletteAll = buildPaletteActions(m)
	m.paletteFilter.SetValue("")
	m.paletteFilter.Focus()
	m.filterPalette()
	m.overlay = overlayPalette
}

func (m *Model) filterPalette() {
	q := strings.TrimSpace(m.paletteFilter.Value())
	m.paletteMatches = rankFuzzy(m.paletteAll, q, func(a paletteAction) string {
		return a.title + " " + a.id + " " + a.desc
	})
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
	case "pgup":
		m.paletteCursor = max(0, m.paletteCursor-8)
		return m, nil
	case "pgdown":
		m.paletteCursor = clampIndex(m.paletteCursor+8, len(m.paletteMatches))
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
	default:
		if spec, ok := lookupCommand(id); ok {
			next, cmd, _ := spec.run(m, m.activeSession(), "")
			return next, cmd
		}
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
	case "d":
		m.changesSideBySide = !m.changesSideBySide
		m.changesScroll = 0
		if m.changesSideBySide && m.width < 100 {
			return m, m.setNotice("side-by-side needs 100+ cols — showing unified diff")
		}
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
			return m, m.setNoticeKind(styles.BadgeKindError, fmt.Sprintf("revert failed: %v", err))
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
	case "pgup":
		m.transcriptCursor = max(0, m.transcriptCursor-8)
		return m, nil
	case "pgdown":
		m.transcriptCursor = clampIndex(m.transcriptCursor+8, len(m.transcriptResults))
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
