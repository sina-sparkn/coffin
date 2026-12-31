package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"coffin/internal/acp"
	"coffin/internal/styles"
)

const maxClipboardImageBytes = 2 * 1024 * 1024

type clipboardPasteMsg struct {
	content   string
	mediaType string
	mediaData []byte
	tooLarge  bool
	err       error
}

// readClipboardCmd reads the system clipboard in a background Cmd. On Linux it
// inspects advertised MIME types first so image clipboards are read as bounded
// binary bytes (and saved/attached inside the project root) while video/audio
// clipboards are caught cleanly without flooding the prompt composer.
func readClipboardCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		// Wayland: check advertised types before reading bytes.
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if wl, err := exec.LookPath("wl-paste"); err == nil {
				if types, err := exec.CommandContext(ctx, wl, "--list-types").Output(); err == nil {
					tStr := string(types)
					if imgMIME := preferredImageMIME(tStr); imgMIME != "" && !hasPlainTextMIME(tStr) {
						data, tooLarge, err := readBoundedCmd(ctx, wl, "--type", imgMIME, "--no-newline")
						if err != nil {
							return clipboardPasteMsg{mediaType: imgMIME, err: err}
						}
						return clipboardPasteMsg{mediaType: imgMIME, mediaData: data, tooLarge: tooLarge}
					}
					if mt := detectMediaMIME(tStr); mt != "" && !hasPlainTextMIME(tStr) {
						return clipboardPasteMsg{mediaType: mt}
					}
					if hasMIME(tStr, "text/uri-list") && !hasPlainTextMIME(tStr) {
						if out, err := exec.CommandContext(ctx, wl, "--type", "text/uri-list", "--no-newline").Output(); err == nil {
							return clipboardPasteMsg{content: string(out)}
						}
					}
				}
				out, err := exec.CommandContext(ctx, wl, "--no-newline").Output()
				if err != nil {
					return clipboardPasteMsg{err: err}
				}
				return clipboardPasteMsg{content: string(out)}
			}
		}

		// X11: check TARGETS before reading bytes.
		if os.Getenv("DISPLAY") != "" {
			if xc, err := exec.LookPath("xclip"); err == nil {
				if targets, err := exec.CommandContext(ctx, xc, "-selection", "clipboard", "-o", "-t", "TARGETS").Output(); err == nil {
					tStr := string(targets)
					if imgMIME := preferredImageMIME(tStr); imgMIME != "" && !hasPlainTextMIME(tStr) {
						data, tooLarge, err := readBoundedCmd(ctx, xc, "-selection", "clipboard", "-o", "-t", imgMIME)
						if err != nil {
							return clipboardPasteMsg{mediaType: imgMIME, err: err}
						}
						return clipboardPasteMsg{mediaType: imgMIME, mediaData: data, tooLarge: tooLarge}
					}
					if mt := detectMediaMIME(tStr); mt != "" && !hasPlainTextMIME(tStr) {
						return clipboardPasteMsg{mediaType: mt}
					}
				}
				out, err := exec.CommandContext(ctx, xc, "-selection", "clipboard", "-o").Output()
				if err != nil {
					return clipboardPasteMsg{err: err}
				}
				return clipboardPasteMsg{content: string(out)}
			}
		}

		// macOS fallback.
		if pb, err := exec.LookPath("pbpaste"); err == nil {
			out, err := exec.CommandContext(ctx, pb).Output()
			if err != nil {
				return clipboardPasteMsg{err: err}
			}
			return clipboardPasteMsg{content: string(bytes.TrimSuffix(out, []byte("\r")))}
		}

		return clipboardPasteMsg{err: fmt.Errorf("no clipboard tool found (install wl-paste or xclip)")}
	}
}

func readBoundedCmd(ctx context.Context, name string, args ...string) ([]byte, bool, error) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxClipboardImageBytes+1))
	tooLarge := len(data) > maxClipboardImageBytes
	if tooLarge {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return nil, true, nil
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, false, readErr
	}
	if waitErr != nil {
		return nil, false, waitErr
	}
	return data, false, nil
}

func preferredImageMIME(types string) string {
	for _, want := range []string{"image/png", "image/jpeg", "image/webp", "image/gif"} {
		if hasMIME(types, want) {
			return want
		}
	}
	for _, line := range strings.Split(types, "\n") {
		t := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(t, "image/") {
			return t
		}
	}
	return ""
}

func imageExtForMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	if exts, err := mime.ExtensionsByType(mimeType); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ".png"
}

func saveClipboardImage(root, mimeType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("clipboard image is empty")
	}
	if len(data) > maxClipboardImageBytes {
		return "", fmt.Errorf("image exceeds 2 MiB embed cap")
	}
	ext := imageExtForMIME(mimeType)
	name := "paste-" + time.Now().Format("20060102-150405.000") + ext
	rel := filepath.Join(".coffin", "attachments", name)
	resolved, err := acp.ResolveWithinRoot(root, rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(resolved, data, 0o600); err != nil {
		return "", err
	}
	return rel, nil
}

func formatByteSize(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (m Model) handleClipboardImagePaste(mimeType string, data []byte) (tea.Model, tea.Cmd) {
	s := m.activeSession()
	if s == nil {
		return m, nil
	}
	rel, err := saveClipboardImage(m.activeProjectRoot(), mimeType, data)
	if err != nil {
		return m, m.setNoticeKind(styles.BadgeKindWarn, "image paste failed: "+err.Error())
	}
	s.attachments = append(s.attachments, attachment{
		relPath:  rel,
		mimeType: mimeType,
		size:     int64(len(data)),
	})
	m.resizeViewports()
	return m, m.setNoticeKind(styles.BadgeKindSuccess, fmt.Sprintf("attached %s (%s)", filepath.Base(rel), formatByteSize(int64(len(data)))))
}

func detectMediaMIME(types string) string {
	for _, line := range strings.Split(types, "\n") {
		t := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(t, "image/") || strings.HasPrefix(t, "video/") || strings.HasPrefix(t, "audio/") {
			return t
		}
	}
	return ""
}

func hasPlainTextMIME(types string) bool {
	return hasMIME(types, "text/plain") || hasMIME(types, "utf8_string") || hasMIME(types, "string")
}

func hasMIME(types, want string) bool {
	want = strings.ToLower(want)
	for _, line := range strings.Split(types, "\n") {
		t := strings.ToLower(strings.TrimSpace(line))
		if t == want || strings.HasPrefix(t, want+";") {
			return true
		}
	}
	return false
}

const maxPastedTextBytes = 256 * 1024

// looksLikeBinaryPaste detects raw image/video/archive bytes, control garbage,
// or high-entropy mojibake pasted into the composer so it never floods the prompt textarea.
func looksLikeBinaryPaste(s string) bool {
	if s == "" {
		return false
	}
	for _, sig := range []string{"\x89PNG", "\xff\xd8\xff", "GIF8", "RIFF", "%PDF", "PK\x03\x04", "BM"} {
		if strings.HasPrefix(s, sig) {
			return true
		}
	}
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r == 0 || r == 0x7f || r == utf8.RuneError {
			return true
		}
		if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	// Catch valid-UTF-8 binary mojibake emitted when clipboards/terminals drop
	// control bytes (e.g. mixed unrelated scripts + dense random symbols in a spaceless token).
	for _, tok := range strings.Fields(s) {
		if looksLikeMojibakeToken(tok) {
			return true
		}
	}
	return false
}

func looksLikeMojibakeToken(tok string) bool {
	if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") || strings.HasPrefix(tok, "file://") {
		return false
	}
	runes := []rune(tok)
	if len(runes) < 20 {
		return false
	}
	var punct, digits, upper, lower, nonASCII int
	var hasLatinExt, hasArabic, hasOtherScript bool
	for _, r := range runes {
		switch {
		case r > 127:
			nonASCII++
			switch {
			case r >= 0x00C0 && r <= 0x024F:
				hasLatinExt = true
			case unicode.Is(unicode.Arabic, r):
				hasArabic = true
			case unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r):
				hasOtherScript = true
			}
		case unicode.IsDigit(r):
			digits++
		case unicode.IsUpper(r):
			upper++
		case unicode.IsLower(r):
			lower++
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			punct++
		}
	}
	scripts := 0
	if hasLatinExt {
		scripts++
	}
	if hasArabic {
		scripts++
	}
	if hasOtherScript {
		scripts++
	}
	// Mixed non-ASCII scripts inside one spaceless token with dense ASCII punctuation
	// is a strong fingerprint of raw image/video bytes decoded as UTF-8.
	if scripts >= 2 && punct*5 >= len(runes) {
		return true
	}
	if nonASCII > 0 && punct*4 >= len(runes) && digits > 0 && upper > 0 && lower > 0 {
		return true
	}
	return false
}

// parsePastedFilePath extracts a single existing local file path from a pasted
// file:// URI, quoted drag-and-drop path, or backslash-escaped path.
func parsePastedFilePath(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return "", false
	}
	if strings.HasPrefix(s, "file://") {
		u, err := url.Parse(s)
		if err != nil || u.Path == "" {
			return "", false
		}
		s = u.Path
	} else if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		s = s[1 : len(s)-1]
	} else {
		s = strings.ReplaceAll(s, `\ `, " ")
	}
	if !filepath.IsAbs(s) && !strings.HasPrefix(s, "./") && !strings.HasPrefix(s, "../") {
		return "", false
	}
	info, err := os.Stat(s)
	if err != nil || info.IsDir() {
		return "", false
	}
	return s, true
}

func (m Model) handleChatPaste(content string) (tea.Model, tea.Cmd) {
	if looksLikeBinaryPaste(content) || len(content) > maxPastedTextBytes {
		return m, m.setNoticeKind(styles.BadgeKindWarn, "binary/media paste blocked — drag a file path or use @file (<=2 MiB)")
	}

	if path, ok := parsePastedFilePath(content); ok {
		root := m.activeProjectRoot()
		resolved, err := acp.ResolveWithinRoot(root, path)
		if err != nil {
			return m, m.setNoticeKind(styles.BadgeKindWarn, fmt.Sprintf("%s is outside project root — copy it into the project to @attach", filepath.Base(path)))
		}
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return m, m.setNoticeKind(styles.BadgeKindWarn, "file outside project root — copy it into the project to @attach")
		}
		token := "@" + rel + " "
		if strings.Contains(rel, " ") {
			token = `@"` + rel + `" `
		}
		m.input.InsertString(token)
		m.syncComposerHeight()
		m.updateCompletions()
		mimeType := mime.TypeByExtension(filepath.Ext(resolved))
		label := "attached " + rel
		if mimeType != "" {
			label += " (" + mimeType + ")"
		}
		kind := styles.BadgeKindSuccess
		if info, err := os.Stat(resolved); err == nil {
			label += " · " + formatByteSize(info.Size())
			if info.Size() > maxClipboardImageBytes {
				label += " — over 2 MiB embed cap"
				kind = styles.BadgeKindWarn
			}
		}
		return m, m.setNoticeKind(kind, label)
	}

	// Safe text paste: normalize CRLF to LF and update composer height.
	clean := strings.ReplaceAll(content, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	m.input.InsertString(clean)
	m.syncComposerHeight()
	m.updateCompletions()
	return m, nil
}
