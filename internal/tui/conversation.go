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
	id             uint64
	kind           blockKind
	text           string
	toolCall       acp.ToolCall
	cmd            string
	exitCode       *int
	shellRunID     int
	shellRunning   bool
	shellCancelled bool
	shellTimedOut  bool
	shellTruncated bool
	rendered       string
	renderW        int
	renderS        string
}

func (s *session) appendBlock(b *block) *block {
	s.nextBlockID++
	b.id = s.nextBlockID
	s.blocks = append(s.blocks, b)
	return b
}

func (s *session) findBlockByID(id uint64) *block {
	if id == 0 {
		return nil
	}
	for _, b := range s.blocks {
		if b.id == id {
			return b
		}
	}
	return nil
}

// clearBlocks drops all displayed conversation blocks without resetting
// nextBlockID so previously issued block IDs are never reused.
func (s *session) clearBlocks() {
	s.blocks = nil
	s.toolIndex = make(map[string]uint64)
}

func (b *block) render(t styles.Theme, width int, md *glamour.TermRenderer, showThoughts, expandTools bool) string {
	if width < 20 {
		width = 20
	}
	switch b.kind {
	case blockUser:
		label := lipgloss.NewStyle().Foreground(t.Accent).Bold(true).Render("you")
		body := wrapText(styles.EscapeControl(b.text, true), max(12, width-4))
		return t.UserBlock.Width(width).Render(label + "\n" + body)

	case blockAgent:
		label := t.AgentLabel.Render(styles.BrandMark + " assistant")
		text := strings.TrimRight(styles.EscapeControl(b.text, true), "\n")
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
		body := wrapText(strings.TrimSpace(styles.EscapeControl(b.text, true)), max(12, width-4))
		return t.ThoughtText.Render("thinking\n" + body)

	case blockTool:
		return renderToolCall(t, b.toolCall, width, expandTools)

	case blockShell:
		badge := t.PromptShellIcon.Render() + " " + t.ToolParam.Render(styles.EscapeControl(b.cmd, false))
		switch {
		case b.shellRunning:
			badge += " " + t.Badge(styles.BadgeKindInfo, "running")
		case b.shellCancelled:
			badge += " " + t.Badge(styles.BadgeKindWarn, "cancelled")
		case b.shellTimedOut:
			badge += " " + t.Badge(styles.BadgeKindError, "timed out")
		case b.exitCode != nil:
			if *b.exitCode == 0 {
				badge += " " + t.Badge(styles.BadgeKindSuccess, "exit 0")
			} else {
				badge += " " + t.Badge(styles.BadgeKindError, fmt.Sprintf("exit %d", *b.exitCode))
			}
		}
		if b.shellTruncated {
			badge += " " + t.Badge(styles.BadgeKindSubtle, "truncated")
		}
		out := strings.TrimRight(styles.EscapeControl(b.text, true), "\n")
		if out == "" {
			return t.ShellBlock.Width(width).Render(badge)
		}
		maxRunes := 1600
		if expandTools {
			maxRunes = 8000
		}
		out = truncateRunes(out, maxRunes, "\n… (truncated)")
		return t.ShellBlock.Width(width).Render(badge + "\n" + t.Subtle.Render(out))

	case blockError:
		return t.BadgeError.Render("ERROR") + " " + lipgloss.NewStyle().Foreground(t.Error).Render(wrapText(styles.EscapeControl(b.text, true), max(12, width-8)))

	default:
		return t.Muted.Render(wrapText(styles.EscapeControl(b.text, true), max(12, width-2)))
	}
}

func renderToolCall(t styles.Theme, tc acp.ToolCall, width int, expanded bool) string {
	var icon string
	card := t.ToolCard
	switch tc.Status {
	case "completed":
		icon = t.IconSuccess.Render(styles.ToolSuccess)
		card = t.ToolCardDone
	case "failed":
		icon = t.IconError.Render(styles.ToolError)
		card = t.ToolCardFail
	default:
		icon = t.IconPending.Render(styles.ToolPending)
	}
	title := styles.EscapeControl(tc.Title, false)
	if title == "" {
		title = "tool call"
	}
	header := icon + " " + t.ToolTitle.Render(styles.Truncate(title, max(12, width-20)))
	if tc.Kind != "" {
		header += " " + t.Badge(styles.BadgeKindSubtle, styles.EscapeControl(tc.Kind, false))
	}
	if len(tc.Locations) > 0 {
		var locs []string
		for _, l := range tc.Locations {
			lp := styles.EscapeControl(l.Path, false)
			if l.Line != nil {
				locs = append(locs, fmt.Sprintf("%s:%d", lp, *l.Line))
			} else {
				locs = append(locs, lp)
			}
		}
		header += " " + t.Muted.Render(styles.Truncate(strings.Join(locs, ", "), max(10, width/2)))
	}

	// Collapse successful tool calls to one compact line unless expanded globally.
	// Failed tool calls auto-expand so errors are immediately visible.
	shouldShowBody := expanded || tc.Status == "failed" || (tc.Status != "completed" && len(tc.Content) > 0)
	if !shouldShowBody {
		return card.Render(header)
	}

	var parts []string
	parts = append(parts, header)

	bodyLimit := 800
	diffLines := 18
	if expanded {
		bodyLimit = 6000
		diffLines = 200
	}

	for _, c := range tc.Content {
		switch c.Type {
		case "diff":
			old := ""
			if c.OldText != nil {
				old = *c.OldText
			}
			diff := t.RenderDiff(c.Path, old, c.NewText, max(20, width-6))
			if !expanded {
				diff = limitLines(diff, diffLines)
			}
			parts = append(parts, t.ToolBody.Render(diff))
		case "content":
			if c.Content != nil && c.Content.Text != "" {
				txt := strings.TrimSpace(styles.EscapeControl(c.Content.Text, true))
				if !expanded {
					txt = truncateRunes(txt, bodyLimit, "\n… (truncated)")
				} else {
					txt = truncateRunes(txt, bodyLimit, "\n… (truncated)")
				}
				parts = append(parts, t.ToolBody.Render(txt))
			}
		case "terminal":
			parts = append(parts, t.ToolBody.Render(t.Muted.Render("terminal: "+styles.EscapeControl(c.TerminalID, false))))
		}
	}
	return card.Render(strings.Join(parts, "\n"))
}

// formatConversationMarkdown exports a session's conversation as clean Markdown.
func formatConversationMarkdown(s *session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.title)
	fmt.Fprintf(&b, "- **Agent:** %s\n", s.agent.Name)
	fmt.Fprintf(&b, "- **Directory:** `%s`\n", s.cwd)
	if s.currentMode != "" {
		fmt.Fprintf(&b, "- **Mode:** `%s`\n", s.currentMode)
	}
	b.WriteString("\n---\n\n")
	for _, blk := range s.blocks {
		switch blk.kind {
		case blockUser:
			b.WriteString("## You\n\n" + blk.text + "\n\n")
		case blockAgent:
			b.WriteString("## Assistant\n\n" + blk.text + "\n\n")
		case blockThought:
			b.WriteString("> **Thinking:** " + strings.ReplaceAll(strings.TrimSpace(blk.text), "\n", "\n> ") + "\n\n")
		case blockTool:
			fmt.Fprintf(&b, "### Tool: %s (`%s`)\n\n", blk.toolCall.Title, blk.toolCall.Status)
			for _, c := range blk.toolCall.Content {
				if c.Type == "content" && c.Content != nil && c.Content.Text != "" {
					b.WriteString("```\n" + c.Content.Text + "\n```\n\n")
				} else if c.Type == "diff" {
					fmt.Fprintf(&b, "Diff: `%s`\n\n", c.Path)
				}
			}
		case blockShell:
			fmt.Fprintf(&b, "### Shell: `%s`\n\n```\n%s\n```\n\n", blk.cmd, blk.text)
		case blockError:
			b.WriteString("**Error:** " + blk.text + "\n\n")
		}
	}
	return b.String()
}

func truncateRunes(s string, maxRunes int, suffix string) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + suffix
}

func newMarkdownRenderer(width int, themeName string) *glamour.TermRenderer {
	w := max(30, width-4)
	styleName := "dark"
	switch themeName {
	case "light":
		styleName = "light"
	case "no-color":
		styleName = "notty"
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(styleName),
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
