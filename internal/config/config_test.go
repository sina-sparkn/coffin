package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveAndValidateConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "coffin", "config.json")

	// Missing file returns defaults without error.
	def, err := Load(p)
	if err != nil || def.Theme != "auto" || def.Keybindings.Palette != "ctrl+k" {
		t.Fatalf("unexpected default config: %+v (err=%v)", def, err)
	}

	// Save & reload custom config.
	want := def
	want.DefaultAgent = "claude"
	want.Theme = "light"
	want.SidebarOpen = true
	want.Notifications.Bell = false
	want.Keybindings.Changes = "ctrl+u"
	if err := Save(p, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.DefaultAgent != "claude" || got.Theme != "light" || !got.SidebarOpen || got.Notifications.Bell || got.Keybindings.Changes != "ctrl+u" {
		t.Fatalf("loaded config mismatch: %+v", got)
	}
	// Unspecified keybinding keeps default.
	if got.Keybindings.Palette != "ctrl+k" {
		t.Fatalf("expected default palette binding preserved, got %q", got.Keybindings.Palette)
	}

	// Invalid theme rejected.
	bad := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(bad, []byte(`{"theme":"neon-rainbow"}`), 0o600)
	if _, err := Load(bad); err == nil {
		t.Fatal("expected error for unknown theme")
	}
}
