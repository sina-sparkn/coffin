package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	"coffin/internal/acp"
	"coffin/internal/agents"
	"coffin/internal/store"
	"coffin/internal/styles"
	"coffin/internal/tui"
)

func main() {
	var agentFlag string

	root := &cobra.Command{
		Use:   "coffin [path]",
		Short: "Universal ACP AI agent shell with Crush's Charmtone look",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := resolveDir(args)
			if err != nil {
				return err
			}
			var initAgent *agents.Agent
			if agentFlag != "" {
				a, ok := agents.Find(agentFlag)
				if !ok {
					return fmt.Errorf("unknown agent %q (run 'coffin agents' to list)", agentFlag)
				}
				initAgent = &a
			}
			return runTUI(cwd, initAgent)
		},
	}
	root.Flags().StringVarP(&agentFlag, "agent", "a", "", "Launch a bundled ACP agent by short name or identity")

	root.AddCommand(&cobra.Command{
		Use:   "acp <command...>",
		Short: "Launch any custom ACP agent command",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			a := agents.Custom(strings.Join(args, " "))
			return runTUI(cwd, &a)
		},
	})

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
				fmt.Printf("#%-3d %-16s %-22s %s  (%s)\n", s.ID, s.Agent, s.Title, s.LastUsed, s.CWD)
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

func resolveDir(args []string) (string, error) {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	return filepath.Abs(dir)
}

func runTUI(cwd string, initAgent *agents.Agent) error {
	var notice string
	db, err := store.Open("")
	if err != nil {
		notice = "db disabled: " + err.Error()
		db = nil
	} else {
		defer db.Close()
	}
	m := tui.New(tui.Options{
		CWD:          cwd,
		DB:           db,
		InitialAgent: initAgent,
		Notice:       notice,
	})
	p := tea.NewProgram(m)
	_, err = p.Run()
	return err
}
