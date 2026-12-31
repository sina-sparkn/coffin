package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	glamourStyles "charm.land/glamour/v2/styles"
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
		ruleStyle := lipgloss.NewStyle().Foreground(t.Primary)
		if t.NoColor {
			ruleStyle = lipgloss.NewStyle()
		}
		rule := ruleStyle.Render(strings.Repeat(t.Glyphs.SectionRule, width))
		return rule + "\n" + t.UserBlock.Width(width).Render(label+"\n"+body) + "\n" + rule

	case blockAgent:
		label := t.AgentLabel.Render(t.Glyphs.Brand + " assistant")
		text := strings.TrimRight(styles.EscapeControl(b.text, true), "\n")
		if text == "" {
			return label + "\n" + t.Muted.Render(t.Glyphs.Ellipsis)
		}
		if b.rendered == "" || b.renderW != width || b.renderS != text {
			cleaned := stripLocalFileLinks(text)
			if md != nil {
				if out, err := md.Render(cleaned); err == nil {
					b.rendered = strings.TrimSpace(out)
				} else {
					b.rendered = wrapText(cleaned, max(12, width-2))
				}
			} else {
				b.rendered = wrapText(cleaned, max(12, width-2))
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
		icon = t.IconSuccess.Render(t.Glyphs.ToolSuccess)
		card = t.ToolCardDone
	case "failed":
		icon = t.IconError.Render(t.Glyphs.ToolError)
		card = t.ToolCardFail
	default:
		icon = t.IconPending.Render(t.Glyphs.ToolPending)
	}
	title := styles.EscapeControl(tc.Title, false)
	if title == "" {
		title = "tool call"
	}
	header := icon + " " + t.ToolTitle.Render(t.Truncate(title, max(12, width-20)))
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
		header += " " + t.Muted.Render(t.Truncate(strings.Join(locs, ", "), max(10, width/2)))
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
			// Account for ToolCard left border (1) + padding (1) + ToolBody padding (1) + safety (1).
			diff := t.RenderDiff(c.Path, old, c.NewText, max(20, width-4))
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

// renderConversationBlocks formats all session blocks. When expandTools is false
// (the calm Antigravity-style ^o default), every turn—including previous and
// resumed turns—folds all intermediate thoughts, tool calls, and pre-tool
// assistant narration between the user prompt and the turn's final answer into
// one calm summary row.
func renderConversationBlocks(t styles.Theme, blocks []*block, width int, md *glamour.TermRenderer, showThoughts, expandTools bool, expandKey string) []string {
	if expandTools {
		var parts []string
		for _, b := range blocks {
			if r := b.render(t, width, md, showThoughts, true); r != "" {
				parts = append(parts, r)
			}
		}
		return parts
	}

	var parts []string
	i := 0
	for i < len(blocks) {
		b := blocks[i]
		if b.kind != blockThought && b.kind != blockTool && b.kind != blockAgent {
			if r := b.render(t, width, md, showThoughts, false); r != "" {
				parts = append(parts, r)
			}
			i++
			continue
		}

		// Collect one contiguous assistant segment until the next user/shell/system/error block.
		j := i
		hasActivity := false
		lastAgentIdx := -1
		for j < len(blocks) {
			bk := blocks[j].kind
			if bk != blockThought && bk != blockTool && bk != blockAgent {
				break
			}
			if bk == blockTool || (bk == blockThought && showThoughts) {
				hasActivity = true
			}
			if bk == blockAgent {
				lastAgentIdx = j
			}
			j++
		}

		// Preserve the turn's final assistant reply (only if it comes AFTER the last tool/thought).
		finalReplyIdx := -1
		if lastAgentIdx >= i {
			hasActivityAfterLastAgent := false
			for k := lastAgentIdx + 1; k < j; k++ {
				if blocks[k].kind == blockTool || (blocks[k].kind == blockThought && showThoughts) {
					hasActivityAfterLastAgent = true
					break
				}
			}
			if !hasActivityAfterLastAgent {
				finalReplyIdx = lastAgentIdx
			}
		}

		if hasActivity {
			var activity []*block
			for k := i; k < j; k++ {
				if k == finalReplyIdx {
					continue
				}
				if blocks[k].kind == blockThought && !showThoughts {
					continue
				}
				activity = append(activity, blocks[k])
			}
			if s := renderActivitySummary(t, activity, width, showThoughts, expandKey); s != "" {
				parts = append(parts, s)
			}
		} else {
			// Pure assistant reply with no tools or thoughts: render non-final chunks (final renders below).
			for k := i; k < j; k++ {
				if k == finalReplyIdx {
					continue
				}
				if blocks[k].kind == blockAgent {
					if r := blocks[k].render(t, width, md, showThoughts, false); r != "" {
						parts = append(parts, r)
					}
				}
			}
		}

		if finalReplyIdx >= i {
			if r := blocks[finalReplyIdx].render(t, width, md, showThoughts, false); r != "" {
				parts = append(parts, r)
			}
		}
		i = j
	}
	return parts
}

func renderActivitySummary(t styles.Theme, group []*block, width int, showThoughts bool, expandKey string) string {
	thoughts := 0
	tools := 0
	notes := 0
	failed := 0
	pending := 0
	var activeTitle string
	var firstFail string
	var onlyTool *block

	for _, b := range group {
		switch b.kind {
		case blockThought:
			if showThoughts {
				thoughts++
			}
		case blockAgent:
			if strings.TrimSpace(b.text) != "" {
				notes++
			}
		case blockTool:
			tools++
			onlyTool = b
			switch b.toolCall.Status {
			case "failed":
				failed++
				if firstFail == "" {
					firstFail = styles.EscapeControl(b.toolCall.Title, false)
				}
			case "completed":
			default:
				pending++
				activeTitle = styles.EscapeControl(b.toolCall.Title, false)
			}
		}
	}
	if thoughts == 0 && tools == 0 && notes == 0 {
		return ""
	}
	if expandKey == "" {
		expandKey = "^o"
	}

	// Single compact tool call with no thoughts, notes, or failure: render as 1 quiet line + hint.
	if thoughts == 0 && notes == 0 && tools == 1 && failed == 0 && pending == 0 && onlyTool != nil {
		title := styles.EscapeControl(onlyTool.toolCall.Title, false)
		if title == "" {
			title = "tool call"
		}
		icon := t.IconSuccess.Render(t.Glyphs.ToolSuccess)
		line := icon + " " + t.Subtle.Render(t.Truncate(title, max(12, width-18)))
		if width >= 46 {
			line += "  " + t.Muted.Render(expandKey+" details")
		}
		return line
	}

	var segs []string
	if thoughts > 0 {
		noun := "thought"
		if thoughts != 1 {
			noun = "thoughts"
		}
		segs = append(segs, fmt.Sprintf("%d %s", thoughts, noun))
	}
	if tools > 0 {
		noun := "tool"
		if tools != 1 {
			noun = "tools"
		}
		segs = append(segs, fmt.Sprintf("%d %s", tools, noun))
	}
	if notes > 0 {
		noun := "note"
		if notes != 1 {
			noun = "notes"
		}
		segs = append(segs, fmt.Sprintf("%d %s", notes, noun))
	}

	sep := " " + t.Glyphs.Sep + " "
	icon := t.Muted.Render(t.Glyphs.Pointer)
	statusText := strings.Join(segs, sep)
	if failed > 0 {
		icon = t.IconError.Render(t.Glyphs.ToolError)
		failSeg := fmt.Sprintf("%d failed", failed)
		if firstFail != "" && width >= 64 {
			failSeg += ": " + t.Truncate(firstFail, max(8, width/3))
		}
		statusText += sep + t.IconError.Render(failSeg)
	} else if pending > 0 {
		icon = t.IconPending.Render(t.Glyphs.ToolPending)
		if activeTitle != "" && width >= 56 {
			statusText += sep + t.Truncate(activeTitle, max(8, width/3))
		} else {
			statusText += sep + fmt.Sprintf("%d running", pending)
		}
	}

	hint := ""
	if width >= 44 {
		hint = "  " + t.Muted.Render(expandKey+" expand")
	}
	return icon + " " + t.Muted.Render(statusText) + hint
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

var localFileLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(file://[^)]+\)`)

// stripLocalFileLinks simplifies verbose [label](file:///abs/path) links to
// clean link labels so Glamour doesn't print duplicated file:// URIs inline.
func stripLocalFileLinks(md string) string {
	return localFileLinkRe.ReplaceAllString(md, "$1")
}

func stringPtr(s string) *string { return &s }
func uintPtr(u uint) *uint       { return &u }
func boolPtr(b bool) *bool       { return &b }

func newMarkdownRenderer(width int, themeName string) *glamour.TermRenderer {
	w := max(24, width-2)
	cfg := glamourStyles.DarkStyleConfig
	switch themeName {
	case "light":
		cfg = glamourStyles.LightStyleConfig
	case "no-color":
		cfg = glamourStyles.NoTTYStyleConfig
	}
	// Calm Charmtone overrides: drop double left margin, raw ##/### prefixes,
	// and loud pink inline-code blobs.
	cfg.Document.Margin = uintPtr(0)
	cfg.Document.BlockPrefix = ""
	cfg.Document.BlockSuffix = ""
	cfg.H1.Prefix = ""
	cfg.H1.Suffix = ""
	cfg.H1.BackgroundColor = nil
	cfg.H2.Prefix = ""
	cfg.H3.Prefix = ""
	cfg.H4.Prefix = ""
	cfg.H5.Prefix = ""
	cfg.H6.Prefix = ""
	cfg.Heading.Bold = boolPtr(true)
	if themeName != "no-color" {
		cfg.Heading.Color = stringPtr("141")
		cfg.H1.Color = stringPtr("141")
		cfg.H2.Color = stringPtr("141")
		cfg.H3.Color = stringPtr("183")
		cfg.Code.Prefix = ""
		cfg.Code.Suffix = ""
		if themeName == "light" {
			cfg.Code.Color = stringPtr("57")
			cfg.Code.BackgroundColor = nil
			cfg.Heading.Color = stringPtr("57")
			cfg.H1.Color = stringPtr("57")
			cfg.H2.Color = stringPtr("57")
			cfg.H3.Color = stringPtr("62")
		} else {
			cfg.Code.Color = stringPtr("183")
			cfg.Code.BackgroundColor = nil
		}
	}
	cfg.CodeBlock.Margin = uintPtr(1)

	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(cfg),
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
