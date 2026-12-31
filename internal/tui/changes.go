package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/styles"
	"github.com/aymanbagabas/go-udiff"
)

type fileChange struct {
	path        string
	existed     bool
	hasSnapshot bool
	oldContent  string
	newContent  string
	added       int
	removed     int
	reverted    bool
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
		hasSnap := snap.HasSnapshot || !snap.Existed || snap.OldContent != ""
		added, removed := 0, 0
		if hasSnap {
			added, removed = diffStats(snap.Path, snap.OldContent, snap.NewContent)
		}
		fc = &fileChange{
			path:        snap.Path,
			existed:     snap.Existed,
			hasSnapshot: hasSnap,
			oldContent:  snap.OldContent,
			newContent:  snap.NewContent,
			added:       added,
			removed:     removed,
		}
		s.changes[snap.Path] = fc
		s.changeOrder = append(s.changeOrder, snap.Path)
		return
	}
	// Preserve the original pre-session snapshot so revert restores true initial state.
	fc.newContent = snap.NewContent
	fc.reverted = false
	if fc.hasSnapshot {
		fc.added, fc.removed = diffStats(fc.path, fc.oldContent, fc.newContent)
	}
}

func (m *Model) revertFileChange(s *session, fc *fileChange) error {
	if fc.existed && !fc.hasSnapshot {
		return fmt.Errorf("cannot revert %s: no pre-write snapshot was captured (file >4 MiB or unreadable)", fc.path)
	}
	resolved, err := acp.ResolveWithinRoot(s.cwd, fc.path)
	if err != nil {
		return err
	}
	if !fc.existed {
		data, err := os.ReadFile(resolved)
		if err != nil {
			if os.IsNotExist(err) {
				fc.reverted = true
				return nil
			}
			return err
		}
		if string(data) != fc.newContent {
			return fmt.Errorf("%s was modified after the agent's write — refusing to delete", fc.path)
		}
		if err := os.Remove(resolved); err != nil && !os.IsNotExist(err) {
			return err
		}
		fc.reverted = true
		return nil
	}
	current, err := os.ReadFile(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s was removed after the agent's write — refusing to overwrite", fc.path)
		}
		return err
	}
	if string(current) != fc.newContent {
		return fmt.Errorf("%s was modified after the agent's write — refusing to overwrite", fc.path)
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

func renderChangesModal(t styles.Theme, s *session, cursor, scroll int, confirmPath string, sideBySide bool, width, height int) string {
	desired := 108
	if sideBySide && width >= 120 {
		desired = max(116, width-4)
	}
	boxW := modalBoxWidth(width, desired)
	innerW := max(16, boxW-6)

	var lines []string
	count := 0
	if s != nil {
		count = len(s.changeOrder)
	}
	lines = append(lines, t.DialogTitleBar("Changes", innerW, fmt.Sprintf("%d files", count)))
	lines = append(lines, t.Muted.Render(styles.Truncate("Tracks ACP fs/write_text_file writes only (shell edits are not tracked).", innerW)))
	lines = append(lines, "")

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
		if sideBySide && innerW >= 110 {
			diffRaw = t.RenderSideBySideDiff(sel.path, sel.oldContent, sel.newContent, innerW)
		}
		diffLines := strings.Split(diffRaw, "\n")
		viewH := max(3, height-len(lines)-6)
		if scroll > max(0, len(diffLines)-viewH) {
			scroll = max(0, len(diffLines)-viewH)
		}
		if scroll < 0 {
			scroll = 0
		}
		dEnd := min(len(diffLines), scroll+viewH)
		shown := diffLines[scroll:dEnd]
		if bar := t.RenderScrollbar(len(diffLines), viewH, scroll, len(shown)); bar != nil && innerW > 16 {
			shown = styles.AttachScrollbar(shown, bar, innerW-1)
		}
		lines = append(lines, shown...)
		if len(diffLines) > viewH {
			lines = append(lines, t.Muted.Render(fmt.Sprintf("lines %d–%d of %d", scroll+1, dEnd, len(diffLines))))
		}
	}

	lines = append(lines, "")
	lines = append(lines, t.Muted.Render(styles.Truncate("↑/↓ file • d side-by-side • c copy • r revert • esc close", innerW)))

	return t.DialogBox.Width(boxW).Render(strings.Join(lines, "\n"))
}
