// Package tui implements Coffin's Bubble Tea v2 universal ACP agent shell.
package tui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	"charm.land/glamour/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
)

// permGrace is how long a new permission dialog ignores approval keys.
const permGrace = 500 * time.Millisecond

type viewMode int

const (
	modeLauncher viewMode = iota
	modeChat
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayPermission
	overlaySessions
	overlayPalette
	overlayHelp
	overlayDoctor
)

type sessState int

const (
	stateConnecting sessState = iota
	stateIdle
	stateBusy
	stateAsking
	stateExited
)

type session struct {
	id           int
	agent        agents.Agent
	client       *acp.Client
	sessionPK    int64
	title        string
	autoTitled   bool
	cwd          string
	state        sessState
	blocks       []*block
	nextBlockID  uint64
	toolIndex    map[string]uint64
	plan         []acp.PlanEntry
	commands     []acp.AvailableCommand
	modes        *acp.SessionModeState
	currentMode  string
	usageUsed    int
	usageSize    int
	usageCost    *acp.Cost
	terminals    map[string]string
	streaming    bool
	thinking     bool
	busySince    time.Time
	turnCancel   context.CancelFunc
	shellCancel  context.CancelFunc
	shellRunID   int
	followBottom bool
	vp           viewport.Model
	renderedBody string
	dirty        bool
}

// Messages emitted by background goroutines.
type acpEventMsg struct {
	sessionID int
	ev        acp.Event
}
type promptDoneMsg struct {
	sessionID int
	stop      string
	err       error
}
type modeSetMsg struct {
	sessionID int
	modeID    string
	err       error
}
type shellDoneMsg struct {
	sessionID int
	blockID   uint64
	runID     int
	output    string
	exitCode  int
	cancelled bool
	timedOut  bool
	truncated bool
}
type filesIndexedMsg struct {
	cwd   string
	files []string
}
type clearNoticeMsg struct {
	seq int
}
type startAgentMsg struct {
	agent     agents.Agent
	resumeID  string
	sessionPK int64
	title     string
	cwd       string
}

type slashItem struct {
	name    string
	desc    string
	hint    string
	builtin bool
}

var builtinCommands = []slashItem{
	{name: "help", desc: "Show keybindings and commands", builtin: true},
	{name: "palette", desc: "Open command palette (ctrl+k)", builtin: true},
	{name: "new", desc: "Open Agent Store to start another session", builtin: true},
	{name: "sessions", desc: "Browse, search, rename, or delete saved sessions", builtin: true},
	{name: "rename", desc: "Rename current session", hint: "<title>", builtin: true},
	{name: "mode", desc: "Switch or list agent modes", hint: "[id]", builtin: true},
	{name: "tools", desc: "Toggle expanded tool cards (ctrl+o)", builtin: true},
	{name: "thoughts", desc: "Toggle agent reasoning blocks", builtin: true},
	{name: "copy", desc: "Copy last assistant reply to clipboard", builtin: true},
	{name: "export", desc: "Export conversation to Markdown file", hint: "[path]", builtin: true},
	{name: "doctor", desc: "Show diagnostics & environment status", builtin: true},
	{name: "clear", desc: "Clear local conversation view", builtin: true},
	{name: "close", desc: "Close current session tab", builtin: true},
	{name: "quit", desc: "Exit coffin", builtin: true},
}

type paletteAction struct {
	id    string
	title string
	desc  string
	key   string
}

// Model is the single Bubble Tea v2 model driving Coffin.
type Model struct {
	theme           styles.Theme
	cwd             string
	branch          string
	db              *store.DB
	promptHist      *store.History
	shellHist       *store.History
	histIdx         int
	histDraft       string
	width           int
	height          int
	mode            viewMode
	overlay         overlayKind
	sidebarOpen     bool
	userToggledDirs bool
	showThoughts    bool
	expandTools     bool
	notice          string
	noticeKind      styles.BadgeKind
	noticeSeq       int
	md              *glamour.TermRenderer
	mdWidth         int
	spin            spinner.Model
	spinning        bool
	spinFrame       int

	// Left directory finder
	dirs dirFinder

	// Launcher state
	catalog        []agents.Agent
	filteredAgents []agents.Agent
	agentAvail     map[string]bool
	installedOnly  bool
	launcherFilter textinput.Model
	launcherCursor int
	lastSession    *store.Session

	// Active sessions
	sessions  []*session
	activeIdx int
	nextSess  int

	// Prompt editor & completions
	input     textarea.Model
	files     []string
	atActive  bool
	atMatches []string
	atCursor  int
	slActive  bool
	slMatches []slashItem
	slCursor  int

	// Permission overlay
	permQueue []*permRequest

	// Sessions browser overlay
	savedSessions []store.Session
	sessFilter    textinput.Model
	sessRename    textinput.Model
	sessRenaming  bool
	sessConfirmID int64
	sessShowArch  bool
	sessCursor    int

	// Command palette overlay
	paletteFilter  textinput.Model
	paletteAll     []paletteAction
	paletteMatches []paletteAction
	paletteCursor  int

	initialAgent *agents.Agent
}

// Options configures the TUI at startup.
type Options struct {
	CWD          string
	DB           *store.DB
	InitialAgent *agents.Agent
	Notice       string
}
