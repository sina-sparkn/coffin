package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/config"
	"coffin/internal/store"
	"coffin/internal/styles"
	"coffin/internal/tui"
	"github.com/spf13/cobra"
)

func main() {
	var (
		agentFlag   string
		themeFlag   string
		asciiFlag   bool
		noMouseFlag bool
		noTUIFlag   bool
		setupFlag   bool
		iconsFlag   string
	)

	root := &cobra.Command{
		Use:   "coffin [path]",
		Short: "Universal ACP AI agent shell with Charmtone Pantera styling",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := resolveDir(args)
			if err != nil {
				return err
			}
			cfg, cfgErr := config.Load("")
			if err := applyRuntimeFlags(&cfg, themeFlag, asciiFlag, noMouseFlag, iconsFlag); err != nil {
				return err
			}
			var initAgent *agents.Agent
			targetAgent := agentFlag
			if targetAgent == "" {
				targetAgent = cfg.DefaultAgent
			}
			if targetAgent != "" {
				a, ok := agents.Find(targetAgent)
				if !ok {
					if agentFlag != "" {
						return fmt.Errorf("unknown agent %q (run 'coffin agents' to list)", agentFlag)
					}
				} else {
					initAgent = &a
				}
			}
			if noTUIFlag || !isCharDevice(os.Stdout) {
				return printPlainSummary(cwd, initAgent, &cfg)
			}
			// Show first-run onboarding when unconfigured (or --setup), unless launching a specific agent directly.
			showOnboarding := setupFlag || (!cfg.Onboarded && initAgent == nil && strings.TrimSpace(themeFlag) == "")
			return runTUI(cwd, initAgent, &cfg, cfgErr, asciiFlag, showOnboarding)
		},
	}
	root.PersistentFlags().StringVar(&themeFlag, "theme", "", "Color theme ("+strings.Join(styles.ThemeNames(), ", ")+"; env: COFFIN_THEME)")
	root.PersistentFlags().BoolVar(&asciiFlag, "ascii", false, "Use 7-bit ASCII borders and symbols")
	root.PersistentFlags().StringVar(&iconsFlag, "icons", "", "Icon mode: unicode (default), nerd (requires Nerd Font), or ascii")
	root.PersistentFlags().BoolVar(&noTUIFlag, "no-tui", false, "Print linear non-interactive output instead of launching interactive UI")
	root.Flags().StringVarP(&agentFlag, "agent", "a", "", "Launch a bundled ACP agent by short name or identity")
	root.Flags().BoolVar(&noMouseFlag, "no-mouse", false, "Disable terminal mouse capture (keeps native click-drag copy)")
	root.Flags().BoolVar(&setupFlag, "setup", false, "Re-run the first-time guided setup flow")

	acpCmd := &cobra.Command{
		Use:   "acp <command...>",
		Short: "Launch any custom ACP agent command",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			a := agents.Custom(commandLine(args))
			cfg, cfgErr := config.Load("")
			if err := applyRuntimeFlags(&cfg, themeFlag, asciiFlag, noMouseFlag, iconsFlag); err != nil {
				return err
			}
			if noTUIFlag || !isCharDevice(os.Stdout) {
				return fmt.Errorf("interactive TUI requires a terminal on stdout (run without --no-tui or redirect)")
			}
			return runTUI(cwd, &a, &cfg, cfgErr, asciiFlag, false)
		},
	}
	// Everything after the agent binary belongs to the agent, flags included.
	acpCmd.Flags().SetInterspersed(false)
	root.AddCommand(acpCmd)

	root.AddCommand(&cobra.Command{
		Use:     "theme [name]",
		Aliases: []string{"themes"},
		Short:   "Interactively choose, list, or save the default CLI/TUI theme",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load("")
			ascii := asciiFlag || styles.DetectASCII()
			saveAndPrint := func(name string) error {
				cfg.Theme = name
				if err := config.Save("", cfg); err != nil {
					return err
				}
				t := styles.ResolveWithOptions(name, styles.ThemeOptions{ASCII: ascii, Icons: iconsFlag})
				_, _ = lipgloss.Printf("%s Default theme set to %s %s (%s)\n",
					t.IconSuccess.Render(t.Glyphs.ToolSuccess),
					lipgloss.NewStyle().Foreground(t.Primary).Bold(true).Render(name),
					previewSwatch(t),
					t.Muted.Render(config.Path()),
				)
				return nil
			}
			if len(args) == 1 {
				name := strings.ToLower(strings.TrimSpace(args[0]))
				if !styles.IsValidTheme(name) {
					return fmt.Errorf("unknown theme %q (available: %s)", name, strings.Join(styles.ThemeNames(), ", "))
				}
				return saveAndPrint(name)
			}
			active := cfg.Theme
			if err := applyRuntimeFlags(&cfg, themeFlag, asciiFlag, noMouseFlag, iconsFlag); err != nil {
				return err
			}
			if themeFlag != "" || os.Getenv("COFFIN_THEME") != "" {
				active = cfg.Theme
			}
			if !noTUIFlag && isCharDevice(os.Stdout) {
				chosen, ok, err := runThemeFlow(active, ascii, iconsFlag)
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
				return saveAndPrint(chosen)
			}
			headerTheme := styles.ResolveWithOptions(active, styles.ThemeOptions{ASCII: ascii, Icons: iconsFlag})
			_, _ = lipgloss.Println(headerTheme.Gradient("COFFIN") + " " + headerTheme.Muted.Render("Themes (active: "+active+")"))
			for _, info := range styles.ThemeCatalog() {
				pt := styles.ResolveWithOptions(info.Name, styles.ThemeOptions{ASCII: ascii, Icons: iconsFlag})
				mark := " "
				if strings.EqualFold(info.Name, active) {
					mark = pt.IconSuccess.Render(pt.Glyphs.DotReady)
				}
				nameSt := lipgloss.NewStyle().Foreground(pt.Primary).Bold(strings.EqualFold(info.Name, active))
				_, _ = lipgloss.Printf("  %s %-14s %s  %s\n", mark, nameSt.Render(info.Name), previewSwatch(pt), pt.Muted.Render(info.Description))
			}
			_, _ = lipgloss.Printf("\n  %s\n", headerTheme.Muted.Render("Set default: coffin theme <name>  |  One-shot: coffin --theme <name>  |  Env: COFFIN_THEME=<name>"))
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "agents",
		Short: "List bundled ACP agents and whether they are on PATH",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load("")
			if err := applyRuntimeFlags(&cfg, themeFlag, asciiFlag, noMouseFlag, iconsFlag); err != nil {
				return err
			}
			t := styles.ResolveWithOptions(cfg.Theme, styles.ThemeOptions{ASCII: asciiFlag || styles.DetectASCII(), Icons: cfg.Icons})
			_, _ = lipgloss.Println(t.Gradient("COFFIN") + " " + t.Muted.Render("Bundled ACP Agents"))
			for _, a := range agents.Catalog() {
				status := t.Muted.Render("missing")
				if a.Available() {
					status = t.IconSuccess.Render(t.Glyphs.ToolSuccess + " ready")
				}
				_, _ = lipgloss.Printf("  %-12s %-26s %s  %s\n", a.ShortName, a.Name, status, t.Muted.Render(a.Command))
			}
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "sessions",
		Short: "List saved ACP sessions from SQLite",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := store.Open("")
			if err != nil {
				return err
			}
			defer db.Close()
			list, err := db.ListSessions(50)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("No saved sessions.")
				return nil
			}
			for _, s := range list {
				fmt.Printf("#%-3d %-16s %-24s %3dp  %s  (%s)\n", s.ID, s.Agent, s.Title, s.PromptCount, s.LastUsed, s.CWD)
			}
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "doctor",
		Short: "Diagnose installed agents, database, logs, and environment",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load("")
			if err := applyRuntimeFlags(&cfg, themeFlag, asciiFlag, noMouseFlag, iconsFlag); err != nil {
				return err
			}
			t := styles.ResolveWithOptions(cfg.Theme, styles.ThemeOptions{ASCII: asciiFlag || styles.DetectASCII(), Icons: cfg.Icons})
			_, _ = lipgloss.Println(t.Gradient(t.Glyphs.Brand+" COFFIN") + " " + t.Muted.Render("Doctor"))
			fmt.Printf("  version:   coffin %s (ACP protocol v%d)\n", acp.Version, acp.ProtocolVersion)
			fmt.Printf("  runtime:   %s (%s/%s)\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
			stateDir := store.StateDir()
			if info, err := os.Stat(stateDir); err == nil {
				fmt.Printf("  state dir: %s (%s)\n", stateDir, info.Mode().Perm())
			} else if os.IsNotExist(err) {
				fmt.Printf("  state dir: %s (not created yet)\n", stateDir)
			} else {
				_, _ = lipgloss.Printf("  state dir: %s (%v)\n", t.IconError.Render(stateDir), err)
			}

			logStatus, logTarget, logErr := acp.CheckLogWritable()
			switch logStatus {
			case "writable":
				_, _ = lipgloss.Printf("  logs:      %s (%s)\n", t.IconSuccess.Render("writable"), logTarget)
			case "disabled":
				_, _ = lipgloss.Printf("  logs:      %s (%s)\n", t.Muted.Render("disabled"), logTarget)
			default:
				_, _ = lipgloss.Printf("  logs:      %s (%s: %v)\n", t.IconError.Render("unwritable"), logTarget, logErr)
			}

			termEnv := os.Getenv("TERM")
			if termEnv == "" {
				termEnv = "(unset)"
			}
			colorTerm := os.Getenv("COLORTERM")
			if colorTerm == "" {
				colorTerm = "(unset)"
			}
			noColor := os.Getenv("NO_COLOR") != ""
			stdinTTY := isCharDevice(os.Stdin)
			stdoutTTY := isCharDevice(os.Stdout)
			fmt.Printf("  terminal:  TERM=%s COLORTERM=%s NO_COLOR=%v tty(in/out)=%v/%v\n", termEnv, colorTerm, noColor, stdinTTY, stdoutTTY)

			if db, err := store.Open(""); err != nil {
				_, _ = lipgloss.Printf("  database:  %s (%v)\n", t.IconError.Render("error"), err)
			} else {
				herr := db.CheckHealth()
				list, lerr := db.ListSessions(100)
				_ = db.Close()
				switch {
				case herr != nil:
					_, _ = lipgloss.Printf("  database:  %s (migration check failed: %v)\n", t.IconError.Render("error"), herr)
				case lerr != nil:
					_, _ = lipgloss.Printf("  database:  %s (%v)\n", t.IconError.Render("error"), lerr)
				default:
					_, _ = lipgloss.Printf("  database:  %s (%d active sessions, schema ok)\n", t.IconSuccess.Render("ok"), len(list))
				}
			}
			_, _ = lipgloss.Printf("  sessions:  %s\n", t.Muted.Render("metadata only; transcript restore requires agent ACP loadSession"))

			statuses := agents.DiscoverAll()
			ready := 0
			for _, st := range statuses {
				if st.Available {
					ready++
				}
			}
			fmt.Printf("  agents:    %d/%d detected on PATH\n", ready, len(statuses))
			for _, st := range statuses {
				if st.Available {
					_, _ = lipgloss.Printf("    %s %-12s %s\n", t.IconSuccess.Render(t.Glyphs.ToolSuccess), st.Agent.ShortName, t.Muted.Render(st.Path))
				}
			}
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "replay <logfile>",
		Short: "Replay session/update events from a Coffin or Toad ACP wire log",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return acp.ReplayLog(args[0], func(ev acp.Event) {
				switch ev.Kind {
				case acp.EventAgentChunk, acp.EventUserChunk, acp.EventThoughtChunk:
					fmt.Print(ev.Text)
				case acp.EventToolCall, acp.EventToolCallUpdate:
					fmt.Printf("\n[tool:%s] %s (%s)\n", ev.ToolCall.Status, ev.ToolCall.Title, ev.ToolCall.Kind)
				case acp.EventPlan:
					fmt.Printf("\n[plan] %d entries\n", len(ev.Plan))
				case acp.EventMode:
					fmt.Printf("\n[mode] %s\n", ev.ModeID)
				}
			})
		},
	})

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func resolveDir(args []string) (string, error) {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil {
		return "", err
	} else if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	return abs, nil
}

// commandLine rebuilds a shell command. A single argument is already a full
// command line; multiple arguments keep their boundaries.
func commandLine(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	out := make([]string, len(args))
	if runtime.GOOS == "windows" {
		for i, a := range args {
			if a == "" || strings.ContainsAny(a, " \t\"") {
				a = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
			}
			out[i] = a
		}
		return strings.Join(out, " ")
	}
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n\"'\\$`&|;<>()*?[]#~") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}

func previewSwatch(t styles.Theme) string {
	if t.NoColor {
		return "[no-color]"
	}
	block := t.Glyphs.BarFull + t.Glyphs.BarFull
	if t.ASCII {
		block = "##"
	}
	return lipgloss.NewStyle().Foreground(t.Primary).Render(block) +
		lipgloss.NewStyle().Foreground(t.Success).Render(block) +
		lipgloss.NewStyle().Foreground(t.Warning).Render(block) +
		lipgloss.NewStyle().Foreground(t.Error).Render(block)
}

func applyRuntimeFlags(cfg *config.Config, themeFlag string, ascii, noMouse bool, icons string) error {
	// Precedence: --theme flag > COFFIN_THEME env > saved config > "auto".
	if t := strings.TrimSpace(themeFlag); t != "" {
		if !styles.IsValidTheme(t) {
			return fmt.Errorf("unknown theme %q (available: %s)", t, strings.Join(styles.ThemeNames(), ", "))
		}
		cfg.Theme = strings.ToLower(t)
	} else if envTheme := strings.TrimSpace(os.Getenv("COFFIN_THEME")); envTheme != "" {
		if !styles.IsValidTheme(envTheme) {
			return fmt.Errorf("unknown COFFIN_THEME %q (available: %s)", envTheme, strings.Join(styles.ThemeNames(), ", "))
		}
		cfg.Theme = strings.ToLower(envTheme)
	}
	if ascii {
		cfg.Icons = "ascii"
	} else if icons != "" {
		cfg.Icons = strings.ToLower(strings.TrimSpace(icons))
	}
	if noMouse {
		f := false
		cfg.Mouse = &f
	}
	return nil
}

func printPlainSummary(cwd string, initAgent *agents.Agent, cfg *config.Config) error {
	fmt.Printf("coffin %s (non-interactive mode)\n", acp.Version)
	fmt.Printf("cwd: %s\n", cwd)
	if initAgent != nil {
		fmt.Printf("agent: %s (%s)\n", initAgent.Name, initAgent.Command)
	}
	statuses := agents.DiscoverAll()
	ready := 0
	for _, st := range statuses {
		if st.Available {
			ready++
			fmt.Printf("ready: %s (%s)\n", st.Agent.ShortName, st.Agent.Command)
		}
	}
	fmt.Printf("agents: %d/%d ready\n", ready, len(statuses))
	fmt.Fprintln(os.Stderr, "hint: interactive TUI requires a TTY on stdout; subcommands: agents, sessions, doctor, replay")
	_ = cfg
	return nil
}

// themeFlow is an inline summon-choose-exit Bubble Tea v2 theme selector.
// Interactive chrome draws on stderr so stdout stays clean for the receipt line.
type themeFlow struct {
	items     []styles.ThemeInfo
	active    string
	cursor    int
	width     int
	ascii     bool
	icons     string
	isDark    *bool
	chosen    string
	cancelled bool
	done      bool
}

func newThemeFlow(active string, ascii bool, icons string) themeFlow {
	items := styles.ThemeCatalog()
	cursor := 0
	for i, it := range items {
		if strings.EqualFold(it.Name, active) {
			cursor = i
			break
		}
	}
	return themeFlow{items: items, active: active, cursor: cursor, width: 80, ascii: ascii, icons: icons}
}

func (m themeFlow) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m themeFlow) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.BackgroundColorMsg:
		d := msg.IsDark()
		m.isDark = &d
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.items)-1 {
				m.cursor++
			}
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = len(m.items) - 1
		case "enter":
			m.chosen = m.items[m.cursor].Name
			m.done = true
			return m, tea.Quit
		case "esc", "q", "ctrl+c":
			m.cancelled = true
			m.done = true
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m themeFlow) View() tea.View {
	if m.done {
		return tea.NewView("")
	}
	cur := m.items[m.cursor]
	w := max(40, min(78, m.width-2))
	pt := styles.ResolveWithOptions(cur.Name, styles.ThemeOptions{IsDark: m.isDark, ASCII: m.ascii, Icons: m.icons})

	var lines []string
	lines = append(lines, pt.Gradient(pt.Glyphs.Brand+" Coffin")+" "+pt.Muted.Render("Choose your theme"))
	lines = append(lines, "")
	for i, info := range m.items {
		it := styles.ResolveWithOptions(info.Name, styles.ThemeOptions{IsDark: m.isDark, ASCII: m.ascii, Icons: m.icons})
		selected := i == m.cursor
		pointer := "  "
		if selected {
			pointer = pt.Key.Render(pt.Glyphs.Pointer) + " "
		}
		tag := ""
		if strings.EqualFold(info.Name, m.active) {
			tag = " (active)"
		}
		label := fmt.Sprintf("%-14s", info.Name)
		swatch := previewSwatch(it)
		desc := info.Description + tag
		used := 2 + 14 + 1 + lipgloss.Width(swatch) + 2
		if w > used+8 {
			desc = pt.Truncate(desc, w-used)
		} else {
			desc = ""
		}
		if selected {
			if pt.NoColor {
				row := lipgloss.NewStyle().Reverse(true).Bold(true).Render(pt.Glyphs.Pointer + " " + label + " " + swatch + "  " + desc)
				lines = append(lines, row)
			} else {
				nameSt := lipgloss.NewStyle().Foreground(it.Primary).Bold(true)
				lines = append(lines, pointer+nameSt.Render(label)+" "+swatch+"  "+pt.Subtle.Render(desc))
			}
		} else {
			lines = append(lines, pointer+pt.Subtle.Render(label)+" "+swatch+"  "+pt.Muted.Render(desc))
		}
	}
	// Live single-border preview matching the highlighted theme.
	preview := pt.RenderHeader(max(24, w-6), "demo/repo "+pt.Glyphs.Sep+" "+cur.Name) + "\n" +
		pt.KeyHint(">", "Ask anything") + "  " +
		pt.IconSuccess.Render(pt.Glyphs.ToolSuccess+" ok") + "  " +
		pt.IconError.Render(pt.Glyphs.ToolError+" fail")
	lines = append(lines, "", pt.Card("", "", preview, w, true))
	lines = append(lines, " "+pt.Muted.Render("↑/↓ move "+pt.Glyphs.Sep+" enter save "+pt.Glyphs.Sep+" esc cancel"))
	return tea.NewView(strings.Join(lines, "\n") + "\n")
}

func runThemeFlow(active string, ascii bool, icons string) (string, bool, error) {
	p := tea.NewProgram(newThemeFlow(active, ascii, icons), tea.WithOutput(os.Stderr))
	final, err := p.Run()
	if err != nil {
		return "", false, err
	}
	fm, ok := final.(themeFlow)
	if !ok || fm.cancelled || fm.chosen == "" {
		return "", false, nil
	}
	return fm.chosen, true, nil
}

func runTUI(cwd string, initAgent *agents.Agent, cfg *config.Config, cfgErr error, ascii, onboarding bool) error {
	var notice string
	if cfgErr != nil {
		notice = "config error: " + cfgErr.Error()
	}
	db, err := store.Open("")
	if err != nil {
		if notice == "" {
			notice = "db disabled: " + err.Error()
		}
		db = nil
	} else {
		defer db.Close()
	}
	m := tui.New(tui.Options{
		CWD:          cwd,
		DB:           db,
		Config:       cfg,
		InitialAgent: initAgent,
		Notice:       notice,
		ASCII:        ascii,
		Onboarding:   onboarding,
	})
	p := tea.NewProgram(m)
	finalModel, err := p.Run()
	if err == nil {
		if fm, ok := finalModel.(tui.Model); ok {
			if banner := fm.Farewell(); banner != "" {
				_, _ = lipgloss.Println("\n" + banner + "\n")
			}
		}
	}
	return err
}
