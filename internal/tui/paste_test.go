package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/styles"
)

func TestHandleChatPasteBlocksBinaryAndAttachesFiles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	img := filepath.Join(root, "shot.png")
	if err := os.WriteFile(img, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00}, 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, []byte{0x89, 'P', 'N', 'G'}, 0o600); err != nil {
		t.Fatal(err)
	}

	m := New(Options{CWD: root})
	m.width, m.height = 100, 30
	s := makeTestSession(1, "Paste", "Antigravity", root, stateIdle, 100, 30)
	m.sessions = []*session{s}
	m.mode = modeChat

	// 1. Raw binary / image bytes must be blocked, never inserted into the composer.
	next, _ := m.Update(tea.PasteMsg{Content: "\x89PNG\x00\x01\xffgarbage"})
	m = next.(Model)
	if m.input.Value() != "" {
		t.Fatalf("expected binary paste blocked, got composer=%q", m.input.Value())
	}
	if !strings.Contains(m.notice, "blocked") {
		t.Fatalf("expected blocked notice, got %q", m.notice)
	}

	// 2. Pasted file:// URI to an in-root image becomes a clean @shot.png token.
	next, _ = m.Update(tea.PasteMsg{Content: "file://" + img})
	m = next.(Model)
	if got := m.input.Value(); got != "@shot.png " {
		t.Fatalf("expected '@shot.png ', got %q", got)
	}
	if !strings.Contains(m.notice, "attached shot.png") {
		t.Fatalf("expected attach notice, got %q", m.notice)
	}

	// 3. Outside-root file path is rejected with a clear notice (strict root confinement).
	m.input.Reset()
	next, _ = m.Update(tea.PasteMsg{Content: "'" + outside + "'"})
	m = next.(Model)
	if m.input.Value() != "" || !strings.Contains(m.notice, "outside project root") {
		t.Fatalf("expected outside-root rejection, got input=%q notice=%q", m.input.Value(), m.notice)
	}

	// 4. Valid-UTF-8 binary mojibake (exact screenshot pattern, zero control bytes) is blocked.
	m.input.Reset()
	moji := "UU0}HK07AcC\">;;\u00d4?,F\u06beYewVh\u0639k9z{{!`\"IH?\\1\n0:}4--t=RAU<j\\Vxr\"RcX;6J^#aUl=0"
	next, _ = m.Update(tea.PasteMsg{Content: moji})
	m = next.(Model)
	if m.input.Value() != "" || !strings.Contains(m.notice, "blocked") {
		t.Fatalf("expected mojibake media paste blocked, got input=%q notice=%q", m.input.Value(), m.notice)
	}

	// 5. Real Persian prose, URLs, and Go code are NOT blocked.
	for _, okText := range []string{
		"سلام چطوری خوبی؟ این یک متن فارسی است.",
		"https://example.com/a/very/long/path?foo=bar&baz=123",
		`func main() { fmt.Println("hello") }`,
		"line one\r\nline two",
	} {
		m.input.Reset()
		next, _ = m.Update(tea.PasteMsg{Content: okText})
		m = next.(Model)
		want := strings.ReplaceAll(okText, "\r\n", "\n")
		if got := m.input.Value(); got != want {
			t.Fatalf("valid text was blocked or mangled:\n  got:  %q\n  want: %q", got, want)
		}
	}

	// 6. ctrl+v uses our guarded clipboard Cmd (never textarea's raw Paste).
	if m.input.KeyMap.Paste.Enabled() {
		t.Fatal("expected textarea built-in ctrl+v Paste disabled")
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected ctrl+v to return readClipboardCmd")
	}
	// Clipboard holding image/png saves inside .coffin/attachments/, shows a green
	// attached notice + persistent ATTACHED pill above the composer, and removes on backspace.
	m.input.Reset()
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01, 0x02, 0x03}
	next, _ = m.Update(clipboardPasteMsg{mediaType: "image/png", mediaData: pngBytes})
	m = next.(Model)
	if m.input.Value() != "" {
		t.Fatalf("expected composer clean when image attached, got %q", m.input.Value())
	}
	if len(s.attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(s.attachments))
	}
	if m.noticeKind != styles.BadgeKindSuccess || !strings.Contains(m.notice, "attached ") {
		t.Fatalf("expected success attach notice, got kind=%q notice=%q", m.noticeKind, m.notice)
	}
	savedPath := filepath.Join(root, s.attachments[0].relPath)
	if got, err := os.ReadFile(savedPath); err != nil || string(got) != string(pngBytes) {
		t.Fatalf("expected saved PNG at %s, err=%v len=%d", savedPath, err, len(got))
	}
	if view := m.View().Content; !strings.Contains(view, "ATTACHED") {
		t.Fatalf("expected ATTACHED chip in chat view:\n%s", view)
	}
	// Backspace on empty composer removes the attached image.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = next.(Model)
	if len(s.attachments) != 0 || !strings.Contains(m.notice, "removed ") {
		t.Fatalf("expected attachment removed on backspace, got len=%d notice=%q", len(s.attachments), m.notice)
	}
	// Oversized image is rejected with a clear warning.
	next, _ = m.Update(clipboardPasteMsg{mediaType: "image/png", tooLarge: true})
	m = next.(Model)
	if len(s.attachments) != 0 || !strings.Contains(m.notice, "2 MiB") {
		t.Fatalf("expected oversized image warning, got len=%d notice=%q", len(s.attachments), m.notice)
	}
	// Non-image media (video/mp4) shows clear warning without dumping bytes.
	next, _ = m.Update(clipboardPasteMsg{mediaType: "video/mp4"})
	m = next.(Model)
	if len(s.attachments) != 0 || !strings.Contains(m.notice, "video/mp4") {
		t.Fatalf("expected video/mp4 warning, got len=%d notice=%q", len(s.attachments), m.notice)
	}
	// Clipboard returning raw PNG bytes (even on non-type-checking fallback) is blocked too.
	m.input.Reset()
	next, _ = m.Update(clipboardPasteMsg{content: "\x89PNG\x00\r\nIEND"})
	m = next.(Model)
	if m.input.Value() != "" || !strings.Contains(m.notice, "blocked") {
		t.Fatalf("expected raw PNG clipboard content blocked, got input=%q notice=%q", m.input.Value(), m.notice)
	}
	// readClipboardCmd reads image/png bytes via wl-paste.
	binDir := t.TempDir()
	wl := filepath.Join(binDir, "wl-paste")
	script := "#!/bin/sh\nif [ \"$1\" = \"--list-types\" ]; then\n  printf 'image/png\\n'\nelse\n  printf '\\211PNG\\r\\n\\032\\n'\nfi\n"
	if err := os.WriteFile(wl, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	msg := readClipboardCmd()()
	cp, ok := msg.(clipboardPasteMsg)
	if !ok || cp.mediaType != "image/png" || len(cp.mediaData) == 0 || cp.err != nil {
		t.Fatalf("expected readClipboardCmd to return image/png bytes, got %#v", msg)
	}
}
