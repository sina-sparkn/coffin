package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/store"
	"coffin/internal/styles"
)

func (m Model) submitInput(text string) (tea.Model, tea.Cmd) {
	return m.submitInputWithOpts(text, false)
}

func (m Model) submitInputWithOpts(text string, forceAgent bool) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}

	if strings.HasPrefix(text, "/") && !forceAgent {
		fields := strings.Fields(text)
		cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
		arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))

		// Explicit /agent:<cmd> bypasses built-in interception and sends /<cmd> directly to the agent.
		if strings.HasPrefix(cmd, "agent:") {
			agentCmd := strings.TrimPrefix(cmd, "agent:")
			if agentCmd == "" {
				return m, m.setNotice("usage: /agent:<command> [args]")
			}
			forwarded := "/" + agentCmd
			if arg != "" {
				forwarded += " " + arg
			}
			return m.submitInputWithOpts(forwarded, true)
		}

		if spec, ok := lookupCommand(cmd); ok {
			next, c, handled := spec.run(m, s, arg)
			if handled {
				return next, c
			}
		} else if !s.hasAgentCommand(cmd) {
			return m, m.openUnknownCmdPicker(s, text, cmd)
		}
	}

	if strings.HasPrefix(text, "!") || strings.HasPrefix(text, "$") {
		shellCmd := strings.TrimSpace(text[1:])
		if shellCmd == "" {
			return m, nil
		}
		var histNotice tea.Cmd
		if err := m.shellHist.Append(shellCmd); err != nil {
			histNotice = m.setNotice("shell history save failed: " + err.Error())
		}
		if s.shellCancel != nil {
			s.shellCancel()
		}
		s.shellRunID++
		runID := s.shellRunID
		shellCtx, shellCancel := context.WithCancel(context.Background())
		s.shellCancel = shellCancel
		blk := s.appendBlock(&block{
			kind:         blockShell,
			cmd:          shellCmd,
			shellRunID:   runID,
			shellRunning: true,
		})
		s.followBottom = true
		m.refreshViewport(s)
		shellCmdExec := runShellCmd(shellCtx, s.id, blk.id, runID, s.cwd, shellCmd, defaultShellTimeout, maxShellOutputBytes)
		if histNotice != nil {
			return m, tea.Batch(shellCmdExec, histNotice)
		}
		return m, shellCmdExec
	}

	if s.state == stateBusy || s.state == stateConnecting {
		s.queue = append(s.queue, text)
		m.resizeViewports()
		label := fmt.Sprintf("queued prompt (%d)", len(s.queue))
		if s.state == stateConnecting {
			label = fmt.Sprintf("queued prompt (%d) — sends when ready", len(s.queue))
		}
		return m, m.setNoticeKind(styles.BadgeKindInfo, label)
	}
	if s.state != stateIdle {
		return m, m.setNotice("agent is not ready")
	}
	return m.dispatchPrompt(s, text)
}

func (m Model) dispatchPrompt(s *session, text string) (tea.Model, tea.Cmd) {
	var dbNotice tea.Cmd
	if !s.autoTitled {
		title := deriveSessionTitle(text)
		if title != "" {
			if m.db != nil && s.sessionPK != 0 {
				if err := m.db.RenameSession(s.sessionPK, title); err != nil {
					dbNotice = m.setNoticeKind(styles.BadgeKindError, "auto-title save failed: "+err.Error())
				} else {
					s.title = title
					s.autoTitled = true
				}
			} else {
				s.title = title
				s.autoTitled = true
			}
		}
	}

	var histNotice tea.Cmd
	if err := m.promptHist.Append(text); err != nil {
		histNotice = m.setNotice("prompt history save failed: " + err.Error())
	} else if dbNotice == nil {
		m.clearNotice()
	}
	if m.db != nil && s.sessionPK != 0 {
		if err := m.db.TouchSession(s.sessionPK, true); err != nil && dbNotice == nil {
			dbNotice = m.setNoticeKind(styles.BadgeKindError, "session update failed: "+err.Error())
		}
	}
	s.streaming = false
	s.thinking = false
	s.state = stateBusy
	s.busySince = time.Now()
	m.spinFrame = 0
	m.resizeViewports()
	blk := s.appendBlock(&block{kind: blockUser, text: text})
	m.persistBlock(s, blk)
	s.followBottom = true
	m.refreshViewport(s)

	turnCtx, turnCancel := context.WithCancel(context.Background())
	s.turnCancel = turnCancel
	sid := s.id
	client := s.client
	cmds := []tea.Cmd{
		func() tea.Msg {
			resp, err := client.SendPrompt(turnCtx, text)
			return promptDoneMsg{sessionID: sid, stop: resp.StopReason, err: err}
		},
		m.ensureSpinner(),
	}
	if dbNotice != nil {
		cmds = append(cmds, dbNotice)
	} else if histNotice != nil {
		cmds = append(cmds, histNotice)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) persistBlock(s *session, b *block) {
	if m.db == nil || !m.cfg.TranscriptsEnabled() || s == nil || s.sessionPK == 0 || b == nil {
		return
	}
	role := "system"
	content := b.text
	meta := "{}"
	switch b.kind {
	case blockUser:
		role = "user"
	case blockAgent:
		role = "agent"
	case blockThought:
		role = "thought"
	case blockTool:
		role = "tool"
		if content == "" {
			content = b.toolCall.Title
		}
		if data, err := json.Marshal(b.toolCall); err == nil {
			meta = string(data)
		}
	case blockShell:
		role = "shell"
		if b.cmd != "" {
			content = "$ " + b.cmd + "\n" + b.text
		}
	case blockError:
		role = "error"
	}
	if err := m.db.SaveMessage(s.sessionPK, b.id, role, content, meta); err != nil {
		m.notice = "transcript save failed: " + err.Error()
		m.noticeKind = styles.BadgeKindWarn
	}
}

func blockFromStoredMessage(msg store.Message) *block {
	switch msg.Role {
	case "user":
		return &block{kind: blockUser, text: msg.Content}
	case "agent":
		return &block{kind: blockAgent, text: msg.Content}
	case "thought":
		return &block{kind: blockThought, text: msg.Content}
	case "tool":
		tc := acp.ToolCall{Title: msg.Content, Status: "completed"}
		if msg.MetaJSON != "" && msg.MetaJSON != "{}" {
			var decoded acp.ToolCall
			if err := json.Unmarshal([]byte(msg.MetaJSON), &decoded); err == nil {
				if decoded.Title == "" {
					decoded.Title = msg.Content
				}
				tc = decoded
			}
		}
		return &block{kind: blockTool, toolCall: tc}
	case "shell":
		cmd, out := "", msg.Content
		if strings.HasPrefix(out, "$ ") {
			if nl := strings.IndexByte(out, '\n'); nl >= 0 {
				cmd = out[2:nl]
				out = out[nl+1:]
			}
		}
		return &block{kind: blockShell, cmd: cmd, text: out}
	case "error":
		return &block{kind: blockError, text: msg.Content}
	default:
		return &block{kind: blockSystem, text: msg.Content}
	}
}

func deriveSessionTitle(prompt string) string {
	line := strings.TrimSpace(prompt)
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return ""
	}
	return styles.Truncate(line, 36)
}

func (m Model) copyLastReply() (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, m.setNotice("no active session")
	}
	for i := len(s.blocks) - 1; i >= 0; i-- {
		if s.blocks[i].kind == blockAgent && strings.TrimSpace(s.blocks[i].text) != "" {
			return m, tea.Batch(
				tea.SetClipboard(s.blocks[i].text),
				m.setNoticeKind(styles.BadgeKindSuccess, "copied last reply to clipboard"),
			)
		}
	}
	return m, m.setNotice("no assistant reply to copy yet")
}

func (m Model) exportConversation(rawPath string) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, m.setNotice("no active session")
	}
	name := strings.TrimSpace(rawPath)
	if name == "" {
		safe := strings.NewReplacer(" ", "-", "/", "-", ":", "-").Replace(strings.ToLower(s.title))
		if safe == "" {
			safe = "session"
		}
		name = fmt.Sprintf("coffin-%s-%s.md", safe, time.Now().Format("20060102-150405"))
	}
	resolved, err := acp.ResolveWithinRoot(s.cwd, name)
	if err != nil {
		return m, m.setNotice("export path must stay inside project root")
	}
	md := formatConversationMarkdown(s)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return m, m.setNotice("export failed: " + err.Error())
	}
	if err := os.WriteFile(resolved, []byte(md), 0o600); err != nil {
		return m, m.setNotice("export failed: " + err.Error())
	}
	_ = os.Chmod(resolved, 0o600)
	rel, _ := filepath.Rel(s.cwd, resolved)
	if rel == "" {
		rel = resolved
	}
	return m, m.setNoticeKind(styles.BadgeKindSuccess, "exported "+rel)
}

func slashMatchRank(name, q string) (int, bool) {
	if q == "" {
		return 0, true
	}
	lower := strings.ToLower(name)
	switch {
	case lower == q:
		return 0, true
	case strings.HasPrefix(lower, q):
		return 1, true
	case strings.Contains(lower, q):
		return 2, true
	default:
		return 0, false
	}
}

func sortSlashMatches(matches []slashItem, q string) {
	if q == "" {
		return
	}
	for i := 1; i < len(matches); i++ {
		cur := matches[i]
		curRank, _ := slashMatchRank(cur.name, q)
		j := i - 1
		for j >= 0 {
			prev := matches[j]
			prevRank, _ := slashMatchRank(prev.name, q)
			swap := false
			if curRank < prevRank {
				swap = true
			} else if curRank == prevRank {
				if cur.builtin != prev.builtin {
					swap = cur.builtin && !prev.builtin
				} else if strings.ToLower(cur.name) < strings.ToLower(prev.name) {
					swap = true
				}
			}
			if !swap {
				break
			}
			matches[j+1] = prev
			j--
		}
		matches[j+1] = cur
	}
}

func (m *Model) updateCompletions() {
	val := m.input.Value()
	m.atActive = false
	m.slActive = false

	if strings.HasPrefix(val, "/") && !strings.ContainsAny(val, " \t\n") {
		q := strings.ToLower(strings.TrimPrefix(val, "/"))
		queryChanged := q != m.slQuery
		m.slQuery = q
		s := m.activeSession()
		var matches []slashItem
		for _, bc := range builtinCommands {
			if _, ok := slashMatchRank(bc.name, q); !ok {
				continue
			}
			matches = append(matches, bc)
		}
		if s != nil {
			for _, ac := range s.commands {
				if _, ok := slashMatchRank(ac.Name, q); !ok {
					continue
				}
				hint := ""
				if ac.Input != nil {
					hint = ac.Input.Hint
				}
				matches = append(matches, slashItem{name: ac.Name, desc: ac.Description, hint: hint, builtin: false})
			}
		}
		sortSlashMatches(matches, q)
		if len(matches) > 0 {
			m.slActive = true
			m.slMatches = matches
			if queryChanged {
				m.slCursor = 0
				m.slOffset = 0
			} else {
				m.slCursor = clampIndex(m.slCursor, len(matches))
				m.slOffset = adjustScrollOffset(m.slCursor, m.slOffset, completionPopupMaxRows, len(matches))
			}
		} else {
			m.slMatches = nil
			m.slCursor = 0
			m.slOffset = 0
		}
		return
	}
	m.slQuery = ""

	if idx := strings.LastIndexAny(val, " \t\n"); idx+1 < len(val) && val[idx+1] == '@' {
		q := strings.TrimPrefix(val[idx+2:], `"`)
		queryChanged := q != m.atQuery
		m.atQuery = q
		matches := rankFuzzy(m.files, q, func(f string) string { return f })
		if len(matches) > 40 {
			matches = matches[:40]
		}
		if len(matches) > 0 {
			m.atActive = true
			m.atMatches = matches
			if queryChanged {
				m.atCursor = 0
				m.atOffset = 0
			} else {
				m.atCursor = clampIndex(m.atCursor, len(matches))
				m.atOffset = adjustScrollOffset(m.atCursor, m.atOffset, completionPopupMaxRows, len(matches))
			}
		} else {
			m.atMatches = nil
			m.atCursor = 0
			m.atOffset = 0
		}
		return
	}
	m.atQuery = ""
}

func (m *Model) acceptAtCompletion(path string) {
	val := m.input.Value()
	idx := strings.LastIndexAny(val, " \t\n")
	replacement := "@" + path + " "
	if strings.Contains(path, " ") {
		replacement = `@"` + path + `" `
	}
	m.input.SetValue(val[:idx+1] + replacement)
	m.input.CursorEnd()
	m.atActive = false
}

func indexFilesCmd(root string) tea.Cmd {
	return func() tea.Msg {
		var files []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				switch name {
				case ".git", "node_modules", "dist", "build", ".venv", "__pycache__", "target":
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			files = append(files, rel)
			if len(files) >= 5000 {
				return fs.SkipAll
			}
			return nil
		})
		return filesIndexedMsg{cwd: root, files: files}
	}
}

func normalizeAgentCommands(in []acp.AvailableCommand) []acp.AvailableCommand {
	if len(in) == 0 {
		return nil
	}
	out := make([]acp.AvailableCommand, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		name := strings.TrimPrefix(strings.TrimSpace(c.Name), "/")
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		c.Name = name
		out = append(out, c)
	}
	return out
}

func (s *session) hasAgentCommand(name string) bool {
	if s == nil {
		return false
	}
	target := strings.TrimPrefix(strings.TrimSpace(name), "/")
	for _, c := range s.commands {
		if strings.EqualFold(strings.TrimPrefix(c.Name, "/"), target) {
			return true
		}
	}
	return false
}
