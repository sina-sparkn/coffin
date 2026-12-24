package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/styles"
)

func (m *Model) acceptSlashSelection(sel slashItem) (tea.Model, tea.Cmd) {
	// Commands with a required argument ("<...>") or agent commands that declare
	// a non-optional input hint pre-fill the input and prompt the user clearly.
	needsArg := strings.HasPrefix(sel.hint, "<") || (!sel.builtin && sel.hint != "" && !strings.HasPrefix(sel.hint, "["))
	if needsArg {
		m.input.SetValue("/" + sel.name + " ")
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
	return m.submitInput("/" + sel.name)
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

	// Ignore border top/bottom and header row inside popup.
	rowIdx := y - (popTop + 2)
	if m.slActive && len(m.slMatches) > 0 {
		boxW := min(m.chatWidth(), 80)
		if x >= boxW {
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
		if x >= boxW {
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

func (m *Model) openRenamePicker(s *session) tea.Cmd {
	if s == nil {
		return m.setNotice("no active session")
	}
	m.pickerKind = pickerRename
	m.pickerAll = nil
	m.pickerMatches = nil
	m.pickerCursor = 0
	m.pickerFilter.SetValue(s.title)
	m.pickerFilter.CursorEnd()
	m.pickerFilter.Focus()
	m.overlay = overlayPicker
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
		m.overlay = overlayNone
		m.pickerKind = pickerNone
		return m, nil
	case "up", "ctrl+p":
		if m.pickerCursor > 0 {
			m.pickerCursor--
		}
		return m, nil
	case "down", "ctrl+n":
		if m.pickerCursor < len(m.pickerMatches)-1 {
			m.pickerCursor++
		}
		return m, nil
	case "pgup":
		m.pickerCursor = max(0, m.pickerCursor-8)
		return m, nil
	case "pgdown":
		m.pickerCursor = clampIndex(m.pickerCursor+8, len(m.pickerMatches))
		return m, nil
	case "enter":
		if len(m.pickerMatches) == 0 || m.pickerCursor >= len(m.pickerMatches) {
			return m, nil
		}
		sel := m.pickerMatches[m.pickerCursor]
		kind := m.pickerKind
		m.overlay = overlayNone
		m.pickerKind = pickerNone
		s := m.activeSession()
		if s == nil || s.client == nil {
			return m, m.setNotice("no active session")
		}
		if kind == pickerModel {
			return m.submitInput("/model " + sel.id)
		}
		return m.submitInput("/mode " + sel.id)
	}
	var cmd tea.Cmd
	m.pickerFilter, cmd = m.pickerFilter.Update(msg)
	m.filterPicker()
	return m, cmd
}
