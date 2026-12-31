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
	fi.Placeholder = "filter" + t.Glyphs.Ellipsis
	fi.Prompt = "/ "
	fi.SetStyles(t.TextInputStyles())
	df := dirFinder{
		open:   false,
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
	borderColor := t.Palette.BorderMuted
	if d.focused {
		borderColor = t.Primary
	}
	boxStyle := lipgloss.NewStyle().
		Border(t.Box).
		BorderForeground(borderColor).
		Padding(0, 1)

	dirChip := t.DirChip.Render(t.Truncate(prettyDir(d.browse), max(4, inner-2)))
	d.filter.SetWidth(max(6, inner-2))

	var lines []string
	lines = append(lines, t.PanelHeader("FILES", inner, d.focused))
	lines = append(lines, dirChip)
	lines = append(lines, d.filter.View())
	lines = append(lines, "")

	maxRows := max(1, height-6)
	start := 0
	if d.cursor >= maxRows {
		start = d.cursor - maxRows + 1
	}
	end := min(len(d.filtered), start+maxRows)
	rowLines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		e := d.filtered[i]
		icon, iconStyle := entryIcon(t, e)
		mark := ""
		if e.isDir && e.name != ".." && filepath.Join(d.browse, e.name) == activeCWD {
			mark = " " + t.Glyphs.ToolSuccess
		}
		nameText := t.Truncate(e.name+mark, max(4, inner-5))
		if d.focused && i == d.cursor {
			rowLines = append(rowLines, t.SelectedRow(max(4, inner-1),
				styles.RowSeg{Text: icon + " ", FG: iconStyle.GetForeground()},
				styles.RowSeg{Text: nameText, FG: t.FgBase, Bold: true},
			))
		} else {
			st := t.Subtle
			if e.name == ".." {
				st = t.Muted
			} else if e.isDir {
				st = lipgloss.NewStyle().Foreground(t.FgBase)
			}
			rowLines = append(rowLines, "  "+iconStyle.Render(icon)+" "+st.Render(nameText))
		}
	}
	if bar := t.RenderScrollbar(len(d.filtered), maxRows, start, len(rowLines)); bar != nil && inner > 6 {
		rowLines = styles.AttachScrollbar(rowLines, bar, inner-1)
	}
	lines = append(lines, rowLines...)
	if len(d.filtered) == 0 {
		lines = append(lines, t.Muted.Render("  empty"))
	}
	return boxStyle.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}
