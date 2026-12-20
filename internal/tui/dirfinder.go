package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"coffin/internal/styles"
)

type dirEntry struct {
	name  string
	isDir bool
}

// dirFinder is a collapsible Gum-styled left-hand file & directory browser for
// switching working directories and attaching @files without leaving coffin.
type dirFinder struct {
	open     bool
	focused  bool
	browse   string
	entries  []dirEntry
	filtered []dirEntry
	cursor   int
	filter   textinput.Model
}

func newDirFinder(t styles.Theme, cwd string) dirFinder {
	fi := textinput.New()
	fi.Placeholder = "filter files & dirs…"
	fi.Prompt = "/ "
	fi.SetStyles(t.TextInputStyles())
	df := dirFinder{
		open:   true,
		browse: cwd,
		filter: fi,
	}
	df.reload()
	return df
}

func (d *dirFinder) setBrowse(dir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return
	}
	d.browse = abs
	d.filter.SetValue("")
	d.cursor = 0
	d.reload()
}

func (d *dirFinder) reload() {
	list, err := os.ReadDir(d.browse)
	if err != nil {
		d.entries = nil
		d.applyFilter()
		return
	}
	var dirs, files []dirEntry
	for _, e := range list {
		name := e.Name()
		if name == ".git" {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, dirEntry{name: name, isDir: true})
		} else {
			files = append(files, dirEntry{name: name, isDir: false})
		}
	}
	byName := func(slice []dirEntry) {
		sort.Slice(slice, func(i, j int) bool {
			return strings.ToLower(slice[i].name) < strings.ToLower(slice[j].name)
		})
	}
	byName(dirs)
	byName(files)
	d.entries = append(dirs, files...)
	d.applyFilter()
}

func (d *dirFinder) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(d.filter.Value()))
	var out []dirEntry
	parent := filepath.Dir(d.browse)
	if parent != d.browse && q == "" {
		out = append(out, dirEntry{name: "..", isDir: true})
	}
	for _, e := range d.entries {
		if q == "" || strings.Contains(strings.ToLower(e.name), q) {
			out = append(out, e)
		}
	}
	d.filtered = out
	if len(d.filtered) == 0 {
		d.cursor = 0
	} else if d.cursor >= len(d.filtered) {
		d.cursor = len(d.filtered) - 1
	}
}

func (d *dirFinder) selected() (path string, isDir bool, ok bool) {
	if len(d.filtered) == 0 || d.cursor < 0 || d.cursor >= len(d.filtered) {
		return "", false, false
	}
	e := d.filtered[d.cursor]
	if e.name == ".." {
		return filepath.Dir(d.browse), true, true
	}
	return filepath.Join(d.browse, e.name), e.isDir, true
}

func (d *dirFinder) goUp() bool {
	parent := filepath.Dir(d.browse)
	if parent == d.browse {
		return false
	}
	d.setBrowse(parent)
	return true
}

func (d *dirFinder) view(t styles.Theme, activeCWD string, width, height int) string {
	inner := max(8, width-4)
	borderColor := t.FgMostSubtle
	title := t.BadgeSubtle.Render("FILES")
	if d.focused {
		borderColor = t.Primary
		title = t.BadgePrimary.Render("FILES") + " " + lipgloss.NewStyle().Foreground(t.Secondary).Bold(true).Render("●")
	}
	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Padding(0, 1)

	dirChip := t.DirChip.Render(styles.Truncate(prettyDir(d.browse), max(4, inner-2)))
	d.filter.SetWidth(max(6, inner-2))

	var lines []string
	lines = append(lines, title)
	lines = append(lines, dirChip)
	lines = append(lines, d.filter.View())
	lines = append(lines, t.SectionLine.Render(strings.Repeat(styles.SectionRule, inner)))

	maxRows := max(1, height-7)
	start := 0
	if d.cursor >= maxRows {
		start = d.cursor - maxRows + 1
	}
	end := min(len(d.filtered), start+maxRows)
	for i := start; i < end; i++ {
		e := d.filtered[i]
		icon, iconStyle := entryIcon(t, e)
		mark := ""
		if e.isDir && e.name != ".." && filepath.Join(d.browse, e.name) == activeCWD {
			mark = " ✓"
		}
		nameText := styles.Truncate(e.name+mark, max(4, inner-4))
		if d.focused && i == d.cursor {
			row := t.Key.Render("▸ ") + iconStyle.Render(icon) + " " + nameText
			lines = append(lines, t.RowSelected.Width(inner).Render(row))
		} else {
			st := t.Subtle
			if e.name == ".." {
				st = t.Muted
			} else if e.isDir {
				st = lipgloss.NewStyle().Foreground(t.FgBase)
			}
			lines = append(lines, "  "+iconStyle.Render(icon)+" "+st.Render(nameText))
		}
	}
	if len(d.filtered) == 0 {
		lines = append(lines, t.Muted.Render(styles.Truncate("  (empty)", inner)))
	}

	target := max(len(lines), height-2)
	for len(lines) < target-1 {
		lines = append(lines, "")
	}
	hint := "tab focus • f1 help"
	if d.focused {
		hint = "enter open/@file • bs up"
	}
	lines = append(lines, t.Muted.Render(styles.Truncate(hint, inner)))
	return boxStyle.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}
