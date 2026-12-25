package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"coffin/internal/acp"
	"coffin/internal/styles"
)

// Audit #1: revert must refuse to overwrite an existing file when no snapshot was captured.
func TestRevertRefusesWithoutSnapshot(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(target, []byte("original-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &session{cwd: dir}
	s.recordFileChange(&acp.FileWriteSnapshot{
		Path:        "big.bin",
		Existed:     true,
		HasSnapshot: false,
		OldContent:  "",
		NewContent:  "new-content",
	})
	fc := s.changes["big.bin"]
	if fc == nil || fc.hasSnapshot {
		t.Fatalf("expected hasSnapshot=false, got %+v", fc)
	}
	m := Model{}
	if err := m.revertFileChange(s, fc); err == nil {
		t.Fatal("expected revertFileChange to fail when hasSnapshot=false")
	}
	data, _ := os.ReadFile(target)
	if string(data) != "original-content" {
		t.Fatalf("file was modified despite missing snapshot: %q", string(data))
	}
}

// Audit #4 & #5: control characters are escaped and SAFE badge is never rendered.
func TestPermissionModalEscapesAndNoSafeBadge(t *testing.T) {
	th := styles.Default()
	p := &permRequest{
		cwd: "/tmp/proj\rfake",
		opts: []acp.PermissionOption{
			{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
			{OptionID: "reject_once", Name: "Reject", Kind: "reject_once"},
		},
		toolCall: acp.ToolCall{
			Title: "Run: rm x\rls end",
			Kind:  "execute",
			RawInput: map[string]any{
				"command": "rm x\rls end",
				"risk":    "caution (always review)",
				"env":     "PATH=/tmp/\x1b]52;c;evil\x07",
			},
		},
	}
	rendered := renderPermissionModal(th, p, 1, 100, 30)
	if strings.Contains(rendered, "\r") {
		t.Fatal("permission modal output contains raw carriage return")
	}
	if strings.Contains(rendered, "\x1b]52;") || strings.Contains(rendered, "\x07") {
		t.Fatal("permission modal output contains raw OSC 52 control sequence")
	}
	if strings.Contains(rendered, "SAFE") {
		t.Fatal("permission modal must not render a SAFE badge")
	}

	p.toolCall.RawInput["risk"] = "danger (destructive)"
	dangerView := renderPermissionModal(th, p, 1, 100, 30)
	if !strings.Contains(dangerView, "DANGER") {
		t.Fatal("expected DANGER badge for high-risk command")
	}

	blk := &block{kind: blockShell, cmd: "echo ok\rrm -rf /", text: "line1\rline2"}
	shellOut := blk.render(th, 80, nil, false, false)
	if strings.Contains(shellOut, "\r") {
		t.Fatal("shell block output contains raw carriage return")
	}
}

// Audit #11: /export must write files with mode 0600 (owner read/write only).
func TestExportConversationMode0600(t *testing.T) {
	dir := t.TempDir()
	s := &session{
		id:     1,
		title:  "Export Test",
		cwd:    dir,
		blocks: []*block{{kind: blockUser, text: "secret prompt"}},
	}
	m := Model{
		sessions:  []*session{s},
		activeIdx: 0,
	}
	m.exportConversation("out.md")
	info, err := os.Stat(filepath.Join(dir, "out.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("expected export file mode 0600, got %04o", got)
	}
}
