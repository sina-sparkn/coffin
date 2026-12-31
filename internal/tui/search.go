package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

var convSearchFilters = []string{"all", "prompts", "errors", "tools"}

func (m *Model) updateConvSearch() {
	s := m.activeSession()
	if s == nil {
		m.convSearchMatches = nil
		m.convSearchCursor = 0
		return
	}
	q := strings.ToLower(strings.TrimSpace(m.convSearchInput.Value()))
	filter := m.convSearchFilter
	if filter == "" {
		filter = "all"
	}
	var matches []uint64
	for _, b := range s.blocks {
		switch filter {
		case "prompts":
			if b.kind != blockUser {
				continue
			}
		case "errors":
			if b.kind != blockError {
				continue
			}
		case "tools":
			if b.kind != blockTool && b.kind != blockShell {
				continue
			}
		}
		if q == "" {
			if filter != "all" {
				matches = append(matches, b.id)
			}
			continue
		}
		hay := b.text + " " + b.cmd + " " + b.toolCall.Title
		if strings.Contains(strings.ToLower(hay), q) {
			matches = append(matches, b.id)
		}
	}
	m.convSearchMatches = matches
	if len(matches) == 0 {
		m.convSearchCursor = 0
	} else if m.convSearchCursor >= len(matches) {
		m.convSearchCursor = 0
	}
}

func (m *Model) jumpToConvMatch(delta int) {
	s := m.activeSession()
	if s == nil || len(m.convSearchMatches) == 0 {
		return
	}
	n := len(m.convSearchMatches)
	m.convSearchCursor = (m.convSearchCursor + delta + n) % n
	targetID := m.convSearchMatches[m.convSearchCursor]
	// Auto-expand folded thoughts/tools so jumping to a match actually reveals it.
	if !m.expandTools {
		if blk := s.findBlockByID(targetID); blk != nil && (blk.kind == blockThought || blk.kind == blockTool) {
			m.expandTools = true
			m.refreshViewport(s)
		}
	}

	// Compute approximate line offset of targetID in the rendered viewport.
	w := m.chatWidth()
	lineOff := 0
	for _, b := range s.blocks {
		rendered := b.render(m.theme, w, m.md, m.showThoughts, m.expandTools)
		if rendered == "" {
			continue
		}
		if b.id == targetID {
			s.followBottom = false
			s.vp.SetYOffset(max(0, lineOff))
			return
		}
		lineOff += strings.Count(rendered, "\n") + 2
	}
}

func (m *Model) cycleConvSearchFilter() {
	idx := 0
	for i, f := range convSearchFilters {
		if f == m.convSearchFilter {
			idx = i
			break
		}
	}
	m.convSearchFilter = convSearchFilters[(idx+1)%len(convSearchFilters)]
	m.convSearchCursor = 0
	m.updateConvSearch()
	if len(m.convSearchMatches) > 0 {
		m.jumpToConvMatch(0)
	}
}

func (m Model) viewConvSearchBar(width int) string {
	t := m.theme
	count := "0/0"
	if len(m.convSearchMatches) > 0 {
		count = fmt.Sprintf("%d/%d", m.convSearchCursor+1, len(m.convSearchMatches))
	}
	filter := m.convSearchFilter
	if filter == "" {
		filter = "all"
	}
	pill := t.Badge(styles.BadgeKindInfo, filter)
	meta := pill + " " + t.Muted.Render(count) + " " + t.Muted.Render("tab filter · enter next · esc")
	inputW := max(10, width-lipgloss.Width(meta)-8)
	m.convSearchInput.SetWidth(inputW)
	row := m.convSearchInput.View() + "  " + meta
	return t.FilterBoxFocus.Width(max(20, width)).Render(row)
}
