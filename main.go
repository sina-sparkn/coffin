package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/config"
	"coffin/internal/store"
	"coffin/internal/styles"
	"coffin/internal/tui"
	"github.com/spf13/cobra"
)

func main() {
	var agentFlag string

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
			return runTUI(cwd, initAgent, &cfg, cfgErr)
		},
	}
	root.Flags().StringVarP(&agentFlag, "agent", "a", "", "Launch a bundled ACP agent by short name or identity")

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
			return runTUI(cwd, &a, &cfg, cfgErr)
		},
	}
	// Everything after the agent binary belongs to the agent, flags included.
	acpCmd.Flags().SetInterspersed(false)
	root.AddCommand(acpCmd)

	root.AddCommand(&cobra.Command{
		Use:   "agents",
		Short: "List bundled ACP agents and whether they are on PATH",
		Run: func(cmd *cobra.Command, args []string) {
			t := styles.Default()
			fmt.Println(t.Gradient("COFFIN") + " " + t.Muted.Render("Bundled ACP Agents"))
			for _, a := range agents.Catalog() {
				status := t.Muted.Render("missing")
				if a.Available() {
					status = t.IconSuccess.Render("✓ ready")
				}
				fmt.Printf("  %-12s %-26s %s  %s\n", a.ShortName, a.Name, status, t.Muted.Render(a.Command))
			}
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
		Run: func(cmd *cobra.Command, args []string) {
			t := styles.Default()
			fmt.Println(t.Gradient(styles.BrandMark+" COFFIN") + " " + t.Muted.Render("Doctor"))
			fmt.Printf("  version:   coffin %s (ACP protocol v%d)\n", acp.Version, acp.ProtocolVersion)
			fmt.Printf("  runtime:   %s (%s/%s)\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
			stateDir := store.StateDir()
			if info, err := os.Stat(stateDir); err == nil {
				fmt.Printf("  state dir: %s (%s)\n", stateDir, info.Mode().Perm())
			} else if os.IsNotExist(err) {
				fmt.Printf("  state dir: %s (not created yet)\n", stateDir)
			} else {
				fmt.Printf("  state dir: %s (%v)\n", t.IconError.Render(stateDir), err)
			}

			logStatus, logTarget, logErr := acp.CheckLogWritable()
			switch logStatus {
			case "writable":
				fmt.Printf("  logs:      %s (%s)\n", t.IconSuccess.Render("writable"), logTarget)
			case "disabled":
				fmt.Printf("  logs:      %s (%s)\n", t.Muted.Render("disabled"), logTarget)
			default:
				fmt.Printf("  logs:      %s (%s: %v)\n", t.IconError.Render("unwritable"), logTarget, logErr)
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
				fmt.Printf("  database:  %s (%v)\n", t.IconError.Render("error"), err)
			} else {
				herr := db.CheckHealth()
				list, lerr := db.ListSessions(100)
				_ = db.Close()
				switch {
				case herr != nil:
					fmt.Printf("  database:  %s (migration check failed: %v)\n", t.IconError.Render("error"), herr)
				case lerr != nil:
					fmt.Printf("  database:  %s (%v)\n", t.IconError.Render("error"), lerr)
				default:
					fmt.Printf("  database:  %s (%d active sessions, schema ok)\n", t.IconSuccess.Render("ok"), len(list))
				}
			}
			fmt.Printf("  sessions:  %s\n", t.Muted.Render("metadata only; transcript restore requires agent ACP loadSession"))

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
					fmt.Printf("    %s %-12s %s\n", t.IconSuccess.Render("✓"), st.Agent.ShortName, t.Muted.Render(st.Path))
				}
			}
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

func runTUI(cwd string, initAgent *agents.Agent, cfg *config.Config, cfgErr error) error {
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
	})
	p := tea.NewProgram(m)
	finalModel, err := p.Run()
	if err == nil {
		if fm, ok := finalModel.(tui.Model); ok {
			if banner := fm.Farewell(); banner != "" {
				fmt.Println("\n" + banner + "\n")
			}
		}
	}
	return err
}
