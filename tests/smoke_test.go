package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "coffin")
	cmd := exec.Command("go", "build", "-o", bin, "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin
}

func runCmd(t *testing.T, bin string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	if env != nil {
		cmd.Env = env
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return ansiRe.ReplaceAllString(buf.String(), ""), err
}

func TestCLISmoke(t *testing.T) {
	bin := buildBinary(t)
	stateEnv := append(os.Environ(), "XDG_STATE_HOME="+t.TempDir())

	t.Run("help", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "--help")
		if err != nil {
			t.Fatalf("coffin --help failed: %v\n%s", err, out)
		}
		for _, want := range []string{"acp", "agents", "sessions", "replay"} {
			if !strings.Contains(out, want) {
				t.Errorf("help output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("agents", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "agents")
		if err != nil {
			t.Fatalf("coffin agents failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, "COFFIN") || !strings.Contains(out, "Bundled ACP Agents") {
			t.Errorf("unexpected agents output:\n%s", out)
		}
	})

	t.Run("sessions_empty", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "sessions")
		if err != nil {
			t.Fatalf("coffin sessions failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, "No saved sessions.") {
			t.Errorf("expected empty sessions message, got:\n%s", out)
		}
	})

	t.Run("doctor", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "doctor")
		if err != nil {
			t.Fatalf("coffin doctor failed: %v\n%s", err, out)
		}
		for _, want := range []string{"COFFIN", "Doctor", "ACP protocol", "runtime:", "tty(in/out)=", "logs:", "disabled", "opt-in", "terminal:", "TERM=", "COLORTERM=", "database:", "schema ok", "metadata only", "loadSession", "agents:"} {
			if !strings.Contains(out, want) {
				t.Errorf("doctor output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("unknown_agent_fails", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "--agent", "definitely-not-an-agent")
		if err == nil {
			t.Fatalf("expected error for unknown agent, got output:\n%s", out)
		}
		if !strings.Contains(out, "unknown agent") {
			t.Errorf("expected unknown agent error, got:\n%s", out)
		}
	})

	t.Run("themes_and_flag", func(t *testing.T) {
		cfgHome := t.TempDir()
		env := append(append([]string{}, stateEnv...), "XDG_CONFIG_HOME="+cfgHome, "NO_COLOR=")
		out, err := runCmd(t, bin, env, "themes")
		if err != nil {
			t.Fatalf("coffin themes failed: %v\n%s", err, out)
		}
		for _, want := range []string{"auto", "dark", "light", "ocean", "mint", "sunset", "orchid", "mono"} {
			if !strings.Contains(out, want) {
				t.Errorf("coffin themes missing %q:\n%s", want, out)
			}
		}
		out, err = runCmd(t, bin, env, "theme", "ocean")
		if err != nil {
			t.Fatalf("coffin theme ocean failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, "Default theme set to ocean") {
			t.Errorf("unexpected theme set output:\n%s", out)
		}
		// Unknown --theme fails clearly.
		if _, err := runCmd(t, bin, env, "agents", "--theme", "neon-rainbow"); err == nil {
			t.Errorf("expected error for unknown --theme flag")
		}
		// COFFIN_THEME env accepted.
		envMint := append(append([]string{}, env...), "COFFIN_THEME=mint")
		if out, err := runCmd(t, bin, envMint, "agents"); err != nil {
			t.Fatalf("COFFIN_THEME=mint coffin agents failed: %v\n%s", err, out)
		}
	})

	t.Run("no_tui_flag", func(t *testing.T) {
		out, err := runCmd(t, bin, stateEnv, "--no-tui")
		if err != nil {
			t.Fatalf("coffin --no-tui failed: %v\n%s", err, out)
		}
		if !strings.Contains(out, "non-interactive mode") || !strings.Contains(out, "agents:") {
			t.Errorf("unexpected --no-tui output:\n%s", out)
		}
	})

	t.Run("non_tty_stdout_skips_tui", func(t *testing.T) {
		// runCmd captures stdout via bytes.Buffer (non-TTY), so default command must not emit alt-screen escapes.
		out, err := runCmd(t, bin, stateEnv)
		if err != nil {
			t.Fatalf("non-tty coffin failed: %v\n%s", err, out)
		}
		if strings.Contains(out, "\x1b[?1049h") || !strings.Contains(out, "non-interactive mode") {
			t.Errorf("expected plain non-interactive output for piped stdout, got:\n%s", out)
		}
	})

	t.Run("replay", func(t *testing.T) {
		logFile := filepath.Join(t.TempDir(), "wire.log")
		content := strings.Join([]string{
			`[client] {"jsonrpc":"2.0","id":1,"method":"initialize"}`,
			`[agent] {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hello from replay"}}}}`,
			`[agent] {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"read file","kind":"read","status":"completed"}}}`,
			`[agent] {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"current_mode_update","currentModeId":"code"}}}`,
		}, "\n")
		if err := os.WriteFile(logFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := runCmd(t, bin, stateEnv, "replay", logFile)
		if err != nil {
			t.Fatalf("coffin replay failed: %v\n%s", err, out)
		}
		for _, want := range []string{"hello from replay", "[tool:completed] read file (read)", "[mode] code"} {
			if !strings.Contains(out, want) {
				t.Errorf("replay output missing %q:\n%s", want, out)
			}
		}
	})
}
