// Package config loads and validates Coffin's JSON configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"coffin/internal/styles"
)

// NotificationConfig controls attention signals for background tabs and permissions.
type NotificationConfig struct {
	Bell    bool `json:"bell"`
	Desktop bool `json:"desktop"`
}

// KeybindingConfig allows customizing primary TUI shortcuts.
type KeybindingConfig struct {
	Palette  string `json:"palette"`
	Help     string `json:"help"`
	Sessions string `json:"sessions"`
	Files    string `json:"files"`
	Sidebar  string `json:"sidebar"`
	Tools    string `json:"tools"`
	Changes  string `json:"changes"`
	Search   string `json:"search"`
}

// Config holds persistent user preferences for Coffin.
type Config struct {
	DefaultAgent    string             `json:"default_agent"`
	Theme           string             `json:"theme"`           // auto, dark, light, high-contrast
	Icons           string             `json:"icons"`           // unicode, nerd, ascii
	TerminalPolicy  string             `json:"terminal_policy"` // ask, session, always
	SaveTranscripts *bool              `json:"save_transcripts,omitempty"`
	Mouse           *bool              `json:"mouse,omitempty"`
	ReducedMotion   bool               `json:"reduced_motion"`
	SidebarOpen     bool               `json:"sidebar_open"`
	Onboarded       bool               `json:"onboarded,omitempty"`
	Notifications   NotificationConfig `json:"notifications"`
	Keybindings     KeybindingConfig   `json:"keybindings"`
}

// TranscriptsEnabled reports whether local transcript persistence is enabled (defaults to true).
func (c Config) TranscriptsEnabled() bool {
	return c.SaveTranscripts == nil || *c.SaveTranscripts
}

// MouseEnabled reports whether TUI mouse capture is enabled (defaults to true).
func (c Config) MouseEnabled() bool {
	return c.Mouse == nil || *c.Mouse
}

// Default returns Coffin's built-in defaults.
func Default() Config {
	save := true
	mouse := true
	return Config{
		Theme:           "auto",
		Icons:           "unicode",
		TerminalPolicy:  "ask",
		SaveTranscripts: &save,
		Mouse:           &mouse,
		ReducedMotion:   false,
		SidebarOpen:     false,
		Notifications: NotificationConfig{
			Bell:    true,
			Desktop: true,
		},
		Keybindings: KeybindingConfig{
			Palette:  "ctrl+k",
			Help:     "ctrl+g",
			Sessions: "ctrl+r",
			Files:    "ctrl+b",
			Sidebar:  "ctrl+d",
			Tools:    "ctrl+o",
			Changes:  "ctrl+y",
			Search:   "ctrl+f",
		},
	}
}

// Path returns the default config file path under XDG_CONFIG_HOME.
func Path() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "coffin", "config.json")
}

// Load reads config from path (or default Path when empty), falling back to
// defaults when the file does not exist yet.
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		path = Path()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.fillDefaults()
	if err := cfg.Validate(); err != nil {
		return Default(), fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, nil
}

func (c *Config) fillDefaults() {
	def := Default()
	if strings.TrimSpace(c.Theme) == "" {
		c.Theme = def.Theme
	}
	if strings.TrimSpace(c.Icons) == "" {
		c.Icons = def.Icons
	}
	if strings.TrimSpace(c.TerminalPolicy) == "" {
		c.TerminalPolicy = def.TerminalPolicy
	}
	if c.SaveTranscripts == nil {
		save := true
		c.SaveTranscripts = &save
	}
	if c.Mouse == nil {
		mouse := true
		c.Mouse = &mouse
	}
	kb := &c.Keybindings
	dk := def.Keybindings
	if kb.Palette == "" {
		kb.Palette = dk.Palette
	}
	if kb.Help == "" {
		kb.Help = dk.Help
	}
	if kb.Sessions == "" {
		kb.Sessions = dk.Sessions
	}
	if kb.Files == "" {
		kb.Files = dk.Files
	}
	if kb.Sidebar == "" {
		kb.Sidebar = dk.Sidebar
	}
	if kb.Tools == "" {
		kb.Tools = dk.Tools
	}
	if kb.Changes == "" {
		kb.Changes = dk.Changes
	}
	if kb.Search == "" {
		kb.Search = dk.Search
	}
}

// Validate checks configuration values.
func (c Config) Validate() error {
	if !styles.IsValidTheme(c.Theme) {
		return fmt.Errorf("unknown theme %q (expected one of: %s)", c.Theme, strings.Join(styles.ThemeNames(), ", "))
	}
	switch strings.ToLower(strings.TrimSpace(c.Icons)) {
	case "", "unicode", "nerd", "ascii":
	default:
		return fmt.Errorf("unknown icons mode %q (expected unicode, nerd, or ascii)", c.Icons)
	}
	switch strings.ToLower(strings.TrimSpace(c.TerminalPolicy)) {
	case "", "ask", "session", "always":
	default:
		return fmt.Errorf("unknown terminal_policy %q (expected ask, session, or always)", c.TerminalPolicy)
	}
	return nil
}

// Save atomically writes cfg to path (or default Path when empty).
func Save(path string, cfg Config) error {
	cfg.fillDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if path == "" {
		path = Path()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".coffin-cfg-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
