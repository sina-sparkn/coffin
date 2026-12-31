package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/config"
	"coffin/internal/styles"
)

// commandArgRule describes how a built-in command handles arguments.
type commandArgRule int

const (
	argNone commandArgRule = iota
	argOptional
	argRequired
)

// commandSpec is the single source of truth for built-in Coffin commands.
// Help overlay, Command Palette, slash popup, and dispatch all read from it.
type commandSpec struct {
	name      string
	aliases   []string
	title     string
	desc      string
	hint      string
	argRule   commandArgRule
	key       string
	inPalette bool
	paletteID string
	available func(m *Model, s *session) bool
	run       func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) // bool=false forwards to agent
}

func commandRegistry() []commandSpec {
	return []commandSpec{
		{
			name:      "help",
			title:     "Keyboard Shortcuts",
			desc:      "Show keybindings and commands",
			key:       "ctrl+g",
			inPalette: true,
			paletteID: "help",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.openHelpModal()
				return m, nil, true
			},
		},
		{
			name:  "palette",
			title: "Command Palette",
			desc:  "Open command palette",
			key:   "ctrl+k",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.openPalette()
				return m, nil, true
			},
		},
		{
			name:      "new",
			title:     "New Agent Session",
			desc:      "Open Agent Store to start another session",
			key:       "ctrl+n",
			inPalette: true,
			paletteID: "new",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.agentAvail = refreshAvailability(m.catalog)
				m.refreshLastSession()
				m.filterCatalog()
				m.dirs.focused = false
				m.dirs.filter.Blur()
				if !m.userToggledDirs {
					m.dirs.open = false
				}
				m.input.Blur()
				m.mode = modeLauncher
				m.launcherFilter.Focus()
				return m, nil, true
			},
		},
		{
			name:  "resume",
			title: "Resume Session",
			desc:  "Resume a previous session",
			run: func(m Model, s *session, _ string) (tea.Model, tea.Cmd, bool) {
				return m, m.openResumePicker(s), true
			},
		},
		{
			name:      "sessions",
			title:     "Browse Sessions",
			desc:      "Browse, search, rename, or delete saved sessions",
			key:       "ctrl+r",
			inPalette: true,
			paletteID: "sessions",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				return m, m.openSessionsModal(), true
			},
		},
		{
			name:      "search",
			title:     "Search Saved Transcripts",
			desc:      "Search across saved local transcripts",
			hint:      "[query]",
			argRule:   argOptional,
			key:       "/search",
			inPalette: true,
			paletteID: "search",
			run: func(m Model, _ *session, arg string) (tea.Model, tea.Cmd, bool) {
				return m, m.openTranscriptSearch(arg), true
			},
		},
		{
			name:    "transcripts",
			title:   "Manage Transcripts",
			desc:    "Inspect or delete saved local transcripts",
			hint:    "[delete [all]]",
			argRule: argOptional,
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if m.db == nil {
					return m, m.setNotice("session store unavailable"), true
				}
				fields := strings.Fields(strings.ToLower(arg))
				if len(fields) >= 1 && fields[0] == "delete" {
					if len(fields) >= 2 && fields[1] == "all" {
						if err := m.db.DeleteAllMessages(); err != nil {
							return m, m.setNoticeKind(styles.BadgeKindError, "delete transcripts failed: "+err.Error()), true
						}
						return m, m.setNoticeKind(styles.BadgeKindSuccess, "deleted all saved transcripts"), true
					}
					if s == nil || s.sessionPK == 0 {
						return m, m.setNotice("current session has no saved transcript"), true
					}
					if err := m.db.DeleteMessages(s.sessionPK); err != nil {
						return m, m.setNoticeKind(styles.BadgeKindError, "delete transcript failed: "+err.Error()), true
					}
					return m, m.setNoticeKind(styles.BadgeKindSuccess, "deleted saved transcript for this session"), true
				}
				status := "enabled"
				if !m.cfg.TranscriptsEnabled() {
					status = "disabled"
				}
				count, _ := m.db.CountMessages(0)
				return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("transcripts: %s (%d saved messages · /transcripts delete [all])", status, count)), true
			},
		},
		{
			name:      "changes",
			title:     "Changes Panel",
			desc:      "Inspect, copy, or revert ACP file changes",
			key:       "ctrl+y",
			inPalette: true,
			paletteID: "changes",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.openChangesModal()
				return m, nil, true
			},
		},
		{
			name:      "find",
			title:     "Find in Conversation",
			desc:      "Search within active conversation",
			key:       "ctrl+f",
			inPalette: true,
			paletteID: "find",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.openConvSearch()
				return m, nil, true
			},
		},
		{
			name:    "queue",
			title:   "Prompt Queue",
			desc:    "Manage queued prompts",
			hint:    "[clear]",
			argRule: argOptional,
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "clear" {
					s.queue = nil
					m.resizeViewports()
					return m, m.setNoticeKind(styles.BadgeKindInfo, "prompt queue cleared"), true
				}
				if len(s.queue) == 0 {
					return m, m.setNoticeKind(styles.BadgeKindInfo, "prompt queue is empty"), true
				}
				preview := styles.Truncate(strings.ReplaceAll(s.queue[0], "\n", " "), 40)
				return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("%d queued (next: %s · /queue clear)", len(s.queue), preview)), true
			},
		},
		{
			name:    "rename",
			title:   "Rename Session",
			desc:    "Rename current session",
			hint:    "[title]",
			argRule: argOptional,
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "" {
					return m, m.openRenamePicker(s), true
				}
				if m.db != nil && s.sessionPK != 0 {
					if err := m.db.RenameSession(s.sessionPK, arg); err != nil {
						return m, m.setNoticeKind(styles.BadgeKindError, "rename failed: "+err.Error()), true
					}
				}
				s.title = arg
				s.autoTitled = true
				m.refreshLastSession()
				return m, m.setNoticeKind(styles.BadgeKindSuccess, "renamed: "+arg), true
			},
		},
		{
			name:      "mode",
			title:     "Switch Mode",
			desc:      "Switch or list agent modes",
			hint:      "[id]",
			argRule:   argOptional,
			key:       "/mode",
			inPalette: true,
			paletteID: "mode",
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "" {
					if s.modes != nil && len(s.modes.AvailableModes) > 0 {
						return m, m.openModePicker(s), true
					}
					if s.hasAgentCommand("mode") {
						return m, nil, false
					}
					return m, m.setNotice("agent exposes no modes via ACP"), true
				}
				if s.client == nil {
					return m, m.setNotice("agent is not connected"), true
				}
				sid := s.id
				client := s.client
				return m, func() tea.Msg {
					return modeSetMsg{sessionID: sid, modeID: arg, err: client.SetMode(context.Background(), arg)}
				}, true
			},
		},
		{
			name:      "model",
			title:     "Switch Model",
			desc:      "Switch or list agent models",
			hint:      "[id]",
			argRule:   argOptional,
			key:       "/model",
			inPalette: true,
			paletteID: "model",
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "" {
					if s.models != nil && len(s.models.AvailableModels) > 0 {
						return m, m.openModelPicker(s), true
					}
					if s.hasAgentCommand("model") {
						return m, nil, false
					}
					if s.currentModel != "" {
						return m, m.setNoticeKind(styles.BadgeKindInfo, "current model: "+s.modelDisplayName()), true
					}
					return m, m.setNotice("agent exposes no models via ACP"), true
				}
				if s.client == nil {
					return m, m.setNotice("agent is not connected"), true
				}
				sid := s.id
				client := s.client
				return m, func() tea.Msg {
					return modelSetMsg{sessionID: sid, modelID: arg, err: client.SetModel(context.Background(), arg)}
				}, true
			},
		},
		{
			name:      "thinking",
			title:     "Switch Thinking Level",
			desc:      "Switch or list agent thinking/effort levels",
			hint:      "[level]",
			argRule:   argOptional,
			key:       "/thinking",
			inPalette: true,
			paletteID: "thinking",
			run: func(m Model, s *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "" {
					if s != nil && s.thoughtLevels != nil && len(s.thoughtLevels.AvailableLevels) > 0 {
						return m, m.openThinkingPicker(s), true
					}
					if s != nil && s.currentThoughtLevel != "" {
						return m, m.setNoticeKind(styles.BadgeKindInfo, "current thinking level: "+s.currentThoughtLevel), true
					}
					return m, m.setNotice("agent exposes no thinking levels via ACP"), true
				}
				if s == nil || s.client == nil {
					return m, m.setNotice("agent is not connected"), true
				}
				sid := s.id
				client := s.client
				return m, func() tea.Msg {
					return thoughtSetMsg{sessionID: sid, levelID: arg, err: client.SetThoughtLevel(context.Background(), arg)}
				}, true
			},
		},
		{
			name:      "fork",
			title:     "Fork Session",
			desc:      "Fork current ACP session into a new tab",
			key:       "/fork",
			inPalette: true,
			paletteID: "fork",
			run: func(m Model, s *session, _ string) (tea.Model, tea.Cmd, bool) {
				if s == nil || s.client == nil {
					return m, m.setNotice("agent is not connected"), true
				}
				if !s.client.Capabilities.CanForkSession() {
					return m, m.setNotice("agent does not advertise session/fork"), true
				}
				sid := s.id
				client := s.client
				cwd := s.cwd
				return m, func() tea.Msg {
					fid, err := client.ForkSession(context.Background(), cwd)
					return forkDoneMsg{sessionID: sid, forkedID: fid, err: err}
				}, true
			},
		},
		{
			name:      "theme",
			title:     "Switch Theme",
			desc:      "Preview and choose a CLI/TUI color theme",
			hint:      "[name]",
			argRule:   argOptional,
			key:       "/theme",
			inPalette: true,
			paletteID: "theme",
			run: func(m Model, _ *session, arg string) (tea.Model, tea.Cmd, bool) {
				if arg == "" {
					return m, m.openThemePicker(), true
				}
				name := strings.ToLower(strings.TrimSpace(arg))
				if !styles.IsValidTheme(name) {
					return m, m.setNoticeKind(styles.BadgeKindError, "unknown theme: "+name+" (try: "+strings.Join(styles.ThemeNames(), ", ")+")"), true
				}
				m.cfg.Theme = name
				m.rebuildTheme()
				if err := config.Save("", m.cfg); err != nil {
					return m, m.setNoticeKind(styles.BadgeKindError, "save config failed: "+err.Error()), true
				}
				return m, m.setNoticeKind(styles.BadgeKindSuccess, "theme: "+name), true
			},
		},
		{
			name:      "settings",
			title:     "Settings",
			desc:      "Edit theme, terminal policy, transcripts, notifications",
			key:       "/settings",
			inPalette: true,
			paletteID: "settings",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.openSettingsModal()
				return m, nil, true
			},
		},
		{
			name:      "tools",
			title:     "Toggle Tool Details",
			desc:      "Toggle expanded tool cards",
			key:       "ctrl+o",
			inPalette: true,
			paletteID: "tools",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				return m, m.toggleExpandTools(), true
			},
		},
		{
			name:      "thoughts",
			title:     "Toggle Thinking Blocks",
			desc:      "Toggle agent reasoning blocks",
			key:       "/thoughts",
			inPalette: true,
			paletteID: "thoughts",
			run: func(m Model, s *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.showThoughts = !m.showThoughts
				if s != nil {
					m.refreshViewport(s)
				}
				return m, m.setNoticeKind(styles.BadgeKindInfo, fmt.Sprintf("thoughts: %v", m.showThoughts)), true
			},
		},
		{
			name:      "copy",
			title:     "Copy Last Reply",
			desc:      "Copy last assistant reply to clipboard",
			key:       "/copy",
			inPalette: true,
			paletteID: "copy",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				nm, cmd := m.copyLastReply()
				return nm, cmd, true
			},
		},
		{
			name:      "export",
			title:     "Export Conversation",
			desc:      "Export conversation to Markdown file",
			hint:      "[path]",
			argRule:   argOptional,
			key:       "/export",
			inPalette: true,
			paletteID: "export",
			run: func(m Model, _ *session, arg string) (tea.Model, tea.Cmd, bool) {
				nm, cmd := m.exportConversation(arg)
				return nm, cmd, true
			},
		},
		{
			name:      "doctor",
			title:     "Diagnostics",
			desc:      "Show diagnostics & environment status",
			key:       "/doctor",
			inPalette: true,
			paletteID: "doctor",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.overlay = overlayDoctor
				return m, nil, true
			},
		},
		{
			name:      "notices",
			title:     "Message Log",
			desc:      "View recent status messages, warnings, and errors",
			key:       "/notices",
			inPalette: true,
			paletteID: "notices",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.noticeScroll = 0
				m.overlay = overlayNotices
				return m, nil, true
			},
		},
		{
			name:  "clear",
			title: "Clear View",
			desc:  "Clear local conversation view",
			run: func(m Model, s *session, _ string) (tea.Model, tea.Cmd, bool) {
				s.clearBlocks()
				m.refreshViewport(s)
				return m, m.setNoticeKind(styles.BadgeKindInfo, "conversation cleared"), true
			},
		},
		{
			name:  "close",
			title: "Close Session",
			desc:  "Close current session tab",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				nm, cmd := m.closeActiveSession()
				return nm, cmd, true
			},
		},
		{
			name:      "guide",
			title:     "Setup Guide",
			desc:      "Replay the first-time setup and quick tour",
			inPalette: true,
			paletteID: "guide",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				m.onboard = newOnboardingState(m.cfg.Theme)
				m.dirs.focused = false
				m.input.Blur()
				m.mode = modeOnboarding
				return m, nil, true
			},
		},
		{
			name:      "quit",
			aliases:   []string{"exit"},
			title:     "Quit Coffin",
			desc:      "Exit coffin",
			key:       "ctrl+c",
			inPalette: true,
			paletteID: "quit",
			run: func(m Model, _ *session, _ string) (tea.Model, tea.Cmd, bool) {
				nm, cmd := m.confirmQuit()
				return nm, cmd, true
			},
		},
	}
}

var builtinRegistry []commandSpec
var builtinCommands []slashItem

func init() {
	builtinRegistry = commandRegistry()
	builtinCommands = make([]slashItem, 0, len(builtinRegistry))
	for _, spec := range builtinRegistry {
		builtinCommands = append(builtinCommands, slashItem{
			name:    spec.name,
			desc:    spec.desc,
			hint:    spec.hint,
			builtin: true,
		})
	}
}

func lookupCommand(name string) (*commandSpec, bool) {
	target := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	for i := range builtinRegistry {
		spec := &builtinRegistry[i]
		if spec.name == target {
			return spec, true
		}
		for _, a := range spec.aliases {
			if a == target {
				return spec, true
			}
		}
	}
	return nil, false
}

func isBuiltinName(name string) bool {
	_, ok := lookupCommand(name)
	return ok
}

func buildPaletteActions(m *Model) []paletteAction {
	var actions []paletteAction
	s := m.activeSession()
	for _, spec := range builtinRegistry {
		if !spec.inPalette {
			continue
		}
		if spec.available != nil && !spec.available(m, s) {
			continue
		}
		key := spec.key
		switch spec.paletteID {
		case "sessions":
			key = m.cfg.Keybindings.Sessions
		case "changes":
			key = m.cfg.Keybindings.Changes
		case "find":
			key = m.cfg.Keybindings.Search
		case "tools":
			key = m.cfg.Keybindings.Tools
		case "help":
			key = m.cfg.Keybindings.Help
		}
		actions = append(actions, paletteAction{
			id:    spec.paletteID,
			title: spec.title,
			desc:  spec.desc,
			key:   key,
		})
	}
	// Panel toggles that are not slash commands.
	actions = append(actions,
		paletteAction{id: "files", title: "Toggle Files Panel", desc: "Show or hide left file finder", key: m.cfg.Keybindings.Files},
		paletteAction{id: "sidebar", title: "Toggle Info Sidebar", desc: "Plan, mode, usage, terminals", key: m.cfg.Keybindings.Sidebar},
	)
	return actions
}
