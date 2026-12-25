package acp

import "strings"

// DangerLevel classifies a shell/terminal command's risk profile.
// Per audit finding #5, there is no SAFE badge — only caution (default)
// and danger warnings for known destructive or code-executing patterns.
type DangerLevel string

const (
	DangerCaution DangerLevel = "caution"
	DangerHigh    DangerLevel = "danger"
)

var highDangerBins = map[string]bool{
	"rm": true, "rmdir": true, "shred": true, "dd": true, "mkfs": true,
	"fdisk": true, "parted": true, "shutdown": true, "reboot": true,
	"poweroff": true, "halt": true, "sudo": true, "su": true, "doas": true,
}

func stripQuotes(s string) string {
	return strings.Trim(s, `"'`)
}

// ClassifyCommand returns a conservative risk classification (caution or danger)
// and a short human-readable reason. It never labels commands as "safe".
func ClassifyCommand(command string, args []string) (DangerLevel, string) {
	full := strings.TrimSpace(command + " " + strings.Join(args, " "))
	lower := strings.ToLower(full)
	if lower == "" {
		return DangerCaution, "empty command"
	}

	// Destructive patterns anywhere in the full command string.
	for _, pat := range []struct {
		substr string
		reason string
	}{
		{"rm -rf", "recursive forced delete"},
		{"rm -fr", "recursive forced delete"},
		{"git push --force", "force-pushes git history"},
		{"git push -f", "force-pushes git history"},
		{"git reset --hard", "discards uncommitted git changes"},
		{"chmod 777", "grants world read/write/execute"},
		{"> /dev/", "writes to device file"},
		{"| sh", "pipes output to shell"},
		{"| bash", "pipes output to shell"},
		{"| zsh", "pipes output to shell"},
	} {
		if strings.Contains(lower, pat.substr) {
			return DangerHigh, pat.reason
		}
	}

	base := stripQuotes(command)
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	base = strings.ToLower(base)

	// Unwrap shell invocations (sh -c, bash -c, zsh -c) and inspect every segment
	// separated by ;, &, &&, ||, |, or newlines.
	if (base == "sh" || base == "bash" || base == "zsh") && len(args) >= 2 && args[0] == "-c" {
		inner := args[1]
		segs := splitShellSegments(inner)
		if len(segs) == 0 {
			return DangerCaution, "empty shell command"
		}
		for _, seg := range segs {
			parts := strings.Fields(seg)
			if len(parts) == 0 {
				continue
			}
			lvl, reason := classifySingle(stripQuotes(parts[0]), parts[1:])
			if lvl == DangerHigh {
				return lvl, reason
			}
		}
		return DangerCaution, "shell command may modify files or execute code"
	}

	return classifySingle(stripQuotes(command), args)
}

func splitShellSegments(s string) []string {
	var segs []string
	var cur strings.Builder
	for _, r := range s {
		switch r {
		case ';', '&', '|', '\n':
			if seg := strings.TrimSpace(cur.String()); seg != "" {
				segs = append(segs, seg)
			}
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if seg := strings.TrimSpace(cur.String()); seg != "" {
		segs = append(segs, seg)
	}
	return segs
}

func classifySingle(command string, args []string) (DangerLevel, string) {
	if strings.HasPrefix(command, "./") || strings.HasPrefix(command, "../") {
		return DangerHigh, "executes local script or binary (" + command + ")"
	}
	base := command
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	base = strings.ToLower(base)

	if highDangerBins[base] {
		return DangerHigh, "potentially destructive or privileged command (" + base + ")"
	}

	switch base {
	case "find":
		for _, a := range args {
			switch strings.ToLower(stripQuotes(a)) {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir":
				return DangerHigh, "find flag " + stripQuotes(a) + " deletes or executes"
			case "-fprint", "-fprint0", "-fprintf", "-fls":
				return DangerCaution, "find flag " + stripQuotes(a) + " writes to a file"
			}
		}
	case "rg":
		for _, a := range args {
			la := strings.ToLower(stripQuotes(a))
			if la == "--pre" || strings.HasPrefix(la, "--pre=") {
				return DangerHigh, "rg --pre executes an arbitrary command"
			}
		}
	case "sort":
		for _, a := range args {
			raw := stripQuotes(a)
			la := strings.ToLower(raw)
			if la == "-o" || la == "--output" || strings.HasPrefix(la, "--output=") ||
				la == "--compress-program" || strings.HasPrefix(la, "--compress-program=") {
				return DangerCaution, "sort flag " + raw + " writes files or runs a program"
			}
			if strings.HasPrefix(raw, "-") && !strings.HasPrefix(raw, "--") && strings.ContainsRune(raw[1:], 'o') {
				return DangerCaution, "sort flag " + raw + " writes output to a file"
			}
		}
	case "git":
		if len(args) > 0 {
			sub := strings.ToLower(stripQuotes(args[0]))
			switch sub {
			case "branch":
				for _, a := range args[1:] {
					raw := stripQuotes(a)
					if raw == "-D" || raw == "-d" || raw == "--delete" {
						return DangerHigh, "git branch " + raw + " deletes a branch"
					}
				}
			case "diff":
				for _, a := range args[1:] {
					la := strings.ToLower(stripQuotes(a))
					if la == "--output" || strings.HasPrefix(la, "--output=") {
						return DangerCaution, "git diff --output writes to a file"
					}
				}
			case "clean":
				return DangerHigh, "git clean deletes untracked files"
			case "reset":
				for _, a := range args[1:] {
					if stripQuotes(a) == "--hard" {
						return DangerHigh, "git reset --hard discards changes"
					}
				}
			}
		}
	}
	return DangerCaution, "may modify files or run arbitrary code"
}
