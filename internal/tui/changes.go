package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/aymanbagabas/go-udiff"
	"coffin/internal/acp"
	"coffin/internal/styles"
)

type fileChange struct {
	path       string
	existed    bool
	oldContent string
	newContent string
	added      int
	removed    int
	reverted   bool
}

// diffStats counts added and removed lines in a unified diff between oldText and newText.
func diffStats(path, oldText, newText string) (added, removed int) {
	u := udiff.Unified(path, path, oldText, newText)
	for _, line := range strings.Split(u, "\n") {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

func (s *session) recordFileChange(snap *acp.FileWriteSnapshot) {
	if snap == nil || snap.Path == "" {
		return
	}
	if s.changes == nil {
		s.changes = make(map[string]*fileChange)
	}
	fc, ok := s.changes[snap.Path]
	if !ok {
		added, removed := diffStats(snap.Path, snap.OldContent, snap.NewContent)
		fc = &fileChange{
			path:       snap.Path,
			existed:    snap.Existed,
			oldContent: snap.OldContent,
			newContent: snap.NewContent,
			added:      added,
			removed:    removed,
		}
		s.changes[snap.Path] = fc
		s.changeOrder = append(s.changeOrder, snap.Path)
		return
	}
	// Preserve the original pre-session snapshot so revert restores true initial state.
	fc.newContent = snap.NewContent
	fc.reverted = false
	fc.added, fc.removed = diffStats(fc.path, fc.oldContent, fc.newContent)
}

func (m *Model) revertFileChange(s *session, fc *fileChange) error {
	resolved, err := acp.ResolveWithinRoot(s.cwd, fc.path)
	if err != nil {
		return err
	}
	if !fc.existed {
		if err := os.Remove(resolved); err != nil && !os.IsNotExist(err) {
			return err
		}
		fc.reverted = true
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(resolved), ".coffin-revert-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(fc.oldContent); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, resolved); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	fc.reverted = true
	return nil
}

func renderChangesModal(t styles.Theme, s *session, cursor, scroll int, confirmPath string, width, height int) string {
	boxW := modalBoxWidth(width, 108)
	innerW := max(16, boxW-6)

	var lines []string
	count := 0
	if s != nil {
		count = len(s.changeOrder)
	}
	lines = append(lines, t.BadgeInfo.Render("CHANGES")+" "+t.BadgeSubtle.Render(fmt.Sprintf("%d files", count)))
	lines = append(lines, t.Muted.Render(styles.Truncate("Tracks ACP fs/write_text_file writes only (shell edits are not tracked).", innerW)))
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))

	if s == nil || len(s.changeOrder) == 0 {
		lines = append(lines, t.Muted.Render("No files written in this session yet."))
	} else {
		if cursor >= len(s.changeOrder) {
			cursor = len(s.changeOrder) - 1
		}
		maxList := max(3, min(6, (height-10)/2))
		start := 0
		if cursor >= maxList {
			start = cursor - maxList + 1
		}
		end := min(len(s.changeOrder), start+maxList)
		for i := start; i < end; i++ {
			p := s.changeOrder[i]
			fc := s.changes[p]
			stat := fmt.Sprintf("+%d −%d", fc.added, fc.removed)
			tag := ""
			if fc.reverted {
				tag = " [reverted]"
			} else if p == confirmPath {
				tag = " [press r again to revert]"
			}
			label := styles.Truncate(p+tag, max(8, innerW-len(stat)-5))
			pad := max(1, innerW-lipgloss.Width(label)-len(stat)-2)
			row := label + strings.Repeat(" ", pad) + stat
			if i == cursor {
				if p == confirmPath {
					lines = append(lines, t.DangerRow(innerW,
						styles.RowSeg{Text: label + strings.Repeat(" ", pad), Bold: true},
						styles.RowSeg{Text: stat, Bold: true},
					))
				} else {
					lines = append(lines, t.SelectedRow(innerW,
						styles.RowSeg{Text: label + strings.Repeat(" ", pad), FG: t.FgBase, Bold: true},
						styles.RowSeg{Text: stat, FG: t.Accent, Bold: true},
					))
				}
			} else {
				lines = append(lines, "  "+t.Subtle.Render(row))
			}
		}

		// Diff preview of selected file.
		sel := s.changes[s.changeOrder[cursor]]
		lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, innerW)))
		diffRaw := t.RenderDiff(sel.path, sel.oldContent, sel.newContent, innerW)
		diffLines := strings.Split(diffRaw, "\n")
		viewH := max(3, height-len(lines)-6)
		if scroll > max(0, len(diffLines)-viewH) {
			scroll = max(0, len(diffLines)-viewH)
		}
		if scroll < 0 {
			scroll = 0
		}
		dEnd := min(len(diffLines), scroll+viewH)
		lines = append(lines, diffLines[scroll:dEnd]...)
		if len(diffLines) > viewH {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("lines %d–%d of %d", scroll+1, dEnd, len(diffLines))))
		}
	}

	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("↑/↓ file • pgup/pgdn diff • c copy diff • r revert • esc close", innerW)))

	box := t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
