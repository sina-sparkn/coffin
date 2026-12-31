package acp

import (
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Match either @"quoted path" or @unquoted-token, preceded by start-of-string
// or whitespace so email addresses like foo@bar.com are ignored.
var rePromptPath = regexp.MustCompile(`(?:^|\s)(?:@"([^"]+)"|@([^\s]+))`)

// ExtractPaths returns deduplicated @path tokens found in a prompt string.
func ExtractPaths(prompt string) []string {
	matches := rePromptPath.FindAllStringSubmatch(prompt, -1)
	seen := make(map[string]bool, len(matches))
	var out []string
	for _, m := range matches {
		p := m[1]
		if p == "" {
			p = m[2]
		}
		if p == "" || strings.HasSuffix(p, "/") || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// ResolveWithinRoot resolves rel (or abs) strictly inside root, rejecting
// traversal ("../") and symlinks pointing outside root.
func ResolveWithinRoot(root, p string) (string, error) {
	if p == "" {
		return "", errors.New("empty path")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = filepath.Clean(absRoot)
	}

	target := p
	if !filepath.IsAbs(target) {
		target = filepath.Join(absRoot, target)
	}
	target = filepath.Clean(target)

	// Walk up to the nearest existing ancestor when the target doesn't exist yet (e.g. write).
	check := target
	var suffix []string
	for {
		if realCheck, err := filepath.EvalSymlinks(check); err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				realCheck = filepath.Join(realCheck, suffix[i])
			}
			rel, err := filepath.Rel(realRoot, realCheck)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("path %q escapes project root", p)
			}
			return realCheck, nil
		}
		// A symlink that cannot be resolved (dangling or looping) would be
		// followed on write, possibly outside the root.
		if fi, err := os.Lstat(check); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("path %q is an unresolvable symlink", p)
		}
		parent := filepath.Dir(check)
		if parent == check {
			break
		}
		suffix = append(suffix, filepath.Base(check))
		check = parent
	}
	rel, err := filepath.Rel(realRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes project root", p)
	}
	return target, nil
}

// maxEmbeddedBytes caps individual @file attachments so accidental binary picks
// cannot blow up memory or stall the JSON-RPC pipe.
const maxEmbeddedBytes = 2 * 1024 * 1024

// BuildPrompt turns raw prompt text into ACP ContentBlocks, embedding any
// valid @path files inside projectRoot as text or base64 blob resources.
func BuildPrompt(projectRoot, prompt string) []ContentBlock {
	blocks := []ContentBlock{{Type: "text", Text: prompt}}
	for _, raw := range ExtractPaths(prompt) {
		resolved, err := ResolveWithinRoot(projectRoot, raw)
		if err != nil {
			continue
		}
		info, err := os.Stat(resolved)
		if err != nil || info.IsDir() || info.Size() > maxEmbeddedBytes {
			continue
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		mimeType := mime.TypeByExtension(filepath.Ext(resolved))
		if mimeType == "" {
			if utf8.Valid(data) {
				mimeType = "text/plain"
			} else {
				mimeType = "application/octet-stream"
			}
		}
		if strings.HasPrefix(mimeType, "image/") {
			blocks = append(blocks, ContentBlock{
				Type:     "image",
				Data:     base64.StdEncoding.EncodeToString(data),
				MimeType: mimeType,
			})
			continue
		}
		res := &EmbeddedResource{
			URI:      "file://" + resolved,
			MimeType: mimeType,
		}
		if utf8.Valid(data) && !strings.ContainsRune(string(data), '\x00') {
			res.Text = string(data)
		} else {
			res.Blob = base64.StdEncoding.EncodeToString(data)
		}
		blocks = append(blocks, ContentBlock{Type: "resource", Resource: res})
	}
	return blocks
}
