package tui

import (
	tea "charm.land/bubbletea/v2"
)

// attentionCmd emits terminal bell and/or desktop notification via Bubble Tea v2
// based on user config when a background tab finishes or asks for permission.
func (m *Model) attentionCmd(title, body string, urgent bool) tea.Cmd {
	var cmds []tea.Cmd
	if m.cfg.Notifications.Bell {
		cmds = append(cmds, tea.Raw("\a"))
	}
	if m.cfg.Notifications.Desktop {
		n := tea.Notification{
			Title:             title,
			Body:              body,
			OnlyWhenUnfocused: !urgent,
		}
		if urgent {
			n.Urgency = tea.UrgencyHigh
		}
		cmds = append(cmds, tea.SendNotification(n))
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}
