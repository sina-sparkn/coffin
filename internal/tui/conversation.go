package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/styles"
)

type blockKind int

const (
	blockUser blockKind = iota
	blockAgent
	blockThought
	blockTool
	blockShell
	blockSystem
	blockError
)

type block struct {
	kind     blockKind
	text     string
	toolCall acp.ToolCall
	cmd      string
	exitCode *int
	rendered string
	renderW  int
	renderS  string
}

func (b *block) render(t styles.Theme, width int, md *glamour.TermRenderer, showThoughts bool) string {
	if width < 20 {
		width = 20
	}
	switch b.kind {
	case blockUser:
		body := wrapText(b.text, max(12, width-4))
		return t.UserBlock.Width(width).Render(body)

	case blockAgent:
		label := t.AgentLabel.Render("assistant")
		text := strings.TrimRight(b.text, "\n")
		if text == "" {
			return label + "\n" + t.Muted.Render("…")
		}
		if b.rendered == "" || b.renderW != width || b.renderS != text {
			if md != nil {
				if out, err := md.Render(text); err == nil {
					b.rendered = strings.TrimSpace(out)
				} else {
					b.rendered = wrapText(text, max(12, width-2))
				}
			} else {
				b.rendered = wrapText(text, max(12, width-2))
			}
			b.renderW = width
			b.renderS = text
		}
		return label + "\n" + b.rendered

	case blockThought:
		if !showThoughts {
			return ""
		}
		body := wrapText(strings.TrimSpace(b.text), max(12, width-4))
		return t.ThoughtText.Render("thinking\n" + body)

	case blockTool:
		return renderToolCall(t, b.toolCall, width)

	case blockShell:
		badge := t.PromptShellIcon.Render() + t.ToolParam.Render(b.cmd)
		if b.exitCode != nil {
			if *b.exitCode == 0 {
				badge += " " + t.IconSuccess.Render(styles.ToolSuccess)
			} else {
				badge += " " + t.IconError.Render(fmt.Sprintf("%s exit %d", styles.ToolError, *b.exitCode))
			}
		}
		out := strings.TrimRight(b.text, "\n")
		if out == "" {
			return t.ShellBlock.Width(width).Render(badge)
		}
		out = truncateRunes(out, 4000, "\n… (truncated)")
		return t.ShellBlock.Width(width).Render(badge + "\n" + t.Subtle.Render(out))

	case blockError:
		return t.BadgeError.Render("ERROR") + " " + lipgloss.NewStyle().Foreground(t.Error).Render(wrapText(b.text, max(12, width-8)))

	default:
		return t.Muted.Render(wrapText(b.text, max(12, width-2)))
	}
}

func renderToolCall(t styles.Theme, tc acp.ToolCall, width int) string {
	var icon string
	switch tc.Status {
	case "completed":
		icon = t.IconSuccess.Render(styles.ToolSuccess)
	case "failed":
		icon = t.IconError.Render(styles.ToolError)
	default:
		icon = t.IconPending.Render(styles.ToolPending)
	}
	title := tc.Title
	if title == "" {
		title = "tool call"
	}
	header := icon + " " + t.ToolTitle.Render(title)
	if tc.Kind != "" {
		header += " " + t.ToolParam.Render("["+tc.Kind+"]")
	}
	if len(tc.Locations) > 0 {
		var locs []string
		for _, l := range tc.Locations {
			if l.Line != nil {
				locs = append(locs, fmt.Sprintf("%s:%d", l.Path, *l.Line))
			} else {
				locs = append(locs, l.Path)
			}
		}
		header += " " + t.Muted.Render(strings.Join(locs, ", "))
	}

	var parts []string
	parts = append(parts, header)
	for _, c := range tc.Content {
		switch c.Type {
		case "diff":
			old := ""
			if c.OldText != nil {
				old = *c.OldText
			}
			diff := t.RenderDiff(c.Path, old, c.NewText, max(20, width-4))
			parts = append(parts, t.ToolBody.Render(diff))
		case "content":
			if c.Content != nil && c.Content.Text != "" {
				txt := truncateRunes(strings.TrimSpace(c.Content.Text), 1200, "\n… (truncated)")
				parts = append(parts, t.ToolBody.Render(txt))
			}
		case "terminal":
			parts = append(parts, t.ToolBody.Render(t.Muted.Render("terminal: "+c.TerminalID)))
		}
	}
	return strings.Join(parts, "\n")
}

func truncateRunes(s string, maxRunes int, suffix string) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + suffix
}

func newMarkdownRenderer(width int) *glamour.TermRenderer {
	w := max(30, width-4)
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle("dark"),
		glamour.WithWordWrap(w),
	)
	if err != nil {
		return nil
	}
	return r
}

// wrapText wraps paragraphs to width display cells while preserving leading
// indentation, internal spaces, and hard-breaking overly long tokens.
func wrapText(s string, width int) string {
	if width <= 4 || s == "" {
		return s
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if lipgloss.Width(para) <= width {
			out = append(out, para)
			continue
		}
		var line strings.Builder
		lineW := 0
		runes := []rune(para)
		i := 0
		for i < len(runes) {
			// Scan a whitespace run or a non-whitespace token.
			isSpace := runes[i] == ' ' || runes[i] == '\t'
			j := i
			for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') == isSpace {
				j++
			}
			tok := string(runes[i:j])
			if isSpace {
				tok = strings.ReplaceAll(tok, "\t", "    ")
			}
			tw := lipgloss.Width(tok)
			if lineW == 0 {
				if !isSpace && tw > width {
					// Hard-break single long token (URL, path, hash).
					for _, r := range tok {
						rw := lipgloss.Width(string(r))
						if lineW+rw > width && lineW > 0 {
							out = append(out, line.String())
							line.Reset()
							lineW = 0
						}
						line.WriteRune(r)
						lineW += rw
					}
				} else {
					line.WriteString(tok)
					lineW += tw
				}
			} else if lineW+tw <= width {
				line.WriteString(tok)
				lineW += tw
			} else {
				out = append(out, strings.TrimRight(line.String(), " "))
				line.Reset()
				lineW = 0
				if !isSpace {
					if tw > width {
						for _, r := range tok {
							rw := lipgloss.Width(string(r))
							if lineW+rw > width && lineW > 0 {
								out = append(out, line.String())
								line.Reset()
								lineW = 0
							}
							line.WriteRune(r)
							lineW += rw
						}
					} else {
						line.WriteString(tok)
						lineW = tw
					}
				}
			}
			i = j
		}
		if line.Len() > 0 {
			out = append(out, line.String())
		}
	}
	return strings.Join(out, "\n")
}

func detectGitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	b := strings.TrimSpace(string(out))
	if b == "HEAD" {
		return ""
	}
	return b
}

func prettyDir(dir string) string {
	base := filepath.Base(dir)
	parent := filepath.Base(filepath.Dir(dir))
	if parent != "" && parent != "." && parent != "/" {
		return parent + "/" + base
	}
	return base
}
