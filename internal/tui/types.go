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
	"coffin/internal/config"
	"coffin/internal/store"
	"coffin/internal/styles"
)

// permGrace is how long a new permission dialog ignores approval keys.
const permGrace = 500 * time.Millisecond

// Minimum usable terminal dimensions for the responsive single-pane layout.
const (
	minTermWidth  = 50
	minTermHeight = 14
)

type noticeEntry struct {
	at   time.Time
	kind styles.BadgeKind
	text string
}

type viewMode int

const (
	modeLauncher viewMode = iota
	modeChat
	modeOnboarding
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayPermission
	overlaySessions
	overlayChanges
	overlayTranscriptSearch
	overlayPalette
	overlayPicker
	overlayHelp
	overlayDoctor
	overlaySettings
	overlayNotices
	overlayQuit
)

type pickerKind int

const (
	pickerNone pickerKind = iota
	pickerModel
	pickerMode
	pickerThinking
	pickerRename
	pickerResume
	pickerTheme
	pickerUnknownCmd
)

type pickerOption struct {
	id            string
	name          string
	desc          string
	current       bool
	sessionID     string
	sessionPK     int64
	cwd           string
	agentName     string
	agentIdentity string
	agentCmd      string
	localOnly     bool
	canRestore    bool
}

type sessState int

const (
	stateConnecting sessState = iota
	stateIdle
	stateBusy
	stateAsking
	stateExited
)

type attachment struct {
	relPath  string
	mimeType string
	size     int64
}

type session struct {
	id                  int
	agent               agents.Agent
	client              *acp.Client
	sessionPK           int64
	title               string
	autoTitled          bool
	cwd                 string
	state               sessState
	blocks              []*block
	nextBlockID         uint64
	toolIndex           map[string]uint64
	plan                []acp.PlanEntry
	commands            []acp.AvailableCommand
	modes               *acp.SessionModeState
	currentMode         string
	models              *acp.SessionModelState
	currentModel        string
	thoughtLevels       *acp.SessionThoughtState
	currentThoughtLevel string
	usageUsed           int
	usageSize           int
	usageCost           *acp.Cost
	terminals           map[string]string
	changes             map[string]*fileChange
	changeOrder         []string
	queue               []string
	attachments         []attachment
	unread              bool
	streaming           bool
	thinking            bool
	hasLocalTranscript  bool
	replayCleared       bool
	busySince           time.Time
	turnCancel          context.CancelFunc
	shellCancel         context.CancelFunc
	shellRunID          int
	followBottom        bool
	vp                  viewport.Model
	renderedBody        string
	dirty               bool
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
type modelSetMsg struct {
	sessionID int
	modelID   string
	err       error
}
type thoughtSetMsg struct {
	sessionID int
	levelID   string
	err       error
}
type forkDoneMsg struct {
	sessionID int
	forkedID  string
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
type resumeListMsg struct {
	sessionID int
	sessions  []acp.SessionInfo
	err       error
}

type slashItem struct {
	name    string
	desc    string
	hint    string
	builtin bool
}

type paletteAction struct {
	id    string
	title string
	desc  string
	key   string
}

// Model is the single Bubble Tea v2 model driving Coffin.
type Model struct {
	cfg             config.Config
	theme           styles.Theme
	ascii           bool
	termIsDark      *bool
	keyDisambig     bool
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
	notices         []noticeEntry
	noticeScroll    int
	md              *glamour.TermRenderer
	mdWidth         int
	spin            spinner.Model
	spinning        bool
	spinFrame       int

	// Left directory finder
	dirs dirFinder

	// First-run onboarding wizard
	onboard onboardingState

	// Launcher state
	catalog           []agents.Agent
	filteredAgents    []agents.Agent
	agentAvail        map[string]bool
	installedOnly     bool
	showMissingAgents bool
	launcherFilter    textinput.Model
	launcherCursor    int
	lastSession       *store.Session

	// Active sessions
	sessions  []*session
	activeIdx int
	nextSess  int

	// Prompt editor & completions
	input     textarea.Model
	files     []string
	atActive  bool
	atQuery   string
	atMatches []string
	atCursor  int
	atOffset  int
	slActive  bool
	slQuery   string
	slMatches []slashItem
	slCursor  int
	slOffset  int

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

	// Interactive picker overlay (/model, /mode, /resume, unknown /cmd)
	pickerKind      pickerKind
	pickerSubtitle  string
	pickerLoading   bool
	pickerErr       string
	pickerFilter    textinput.Model
	pickerAll       []pickerOption
	pickerMatches   []pickerOption
	pickerCursor    int
	pickerPrevTheme string
	unknownCmdText  string

	// Changes panel overlay
	changesCursor     int
	changesScroll     int
	changesConfirm    string
	changesSideBySide bool

	// Settings overlay
	settingsCursor int

	// Help overlay
	helpTab    helpTab
	helpScroll int

	// Quit confirmation & exit banner
	quitCursor  int
	quitting    bool
	farewellMsg string

	// In-conversation search
	convSearchActive  bool
	convSearchInput   textinput.Model
	convSearchFilter  string
	convSearchMatches []uint64
	convSearchCursor  int

	// Saved transcript search overlay
	transcriptInput   textinput.Model
	transcriptResults []store.MessageSearchResult
	transcriptCursor  int

	initialAgent *agents.Agent
}

// Options configures the TUI at startup.
type Options struct {
	CWD          string
	DB           *store.DB
	Config       *config.Config
	InitialAgent *agents.Agent
	Notice       string
	ASCII        bool
	Onboarding   bool
}
