package acp

import "strings"

// DangerLevel classifies a shell/terminal command's risk profile.
type DangerLevel string

const (
	DangerSafe    DangerLevel = "safe"
	DangerCaution DangerLevel = "caution"
	DangerHigh    DangerLevel = "danger"
)

var safeCommandBins = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "pwd": true,
	"echo": true, "printf": true, "whoami": true, "id": true, "uname": true,
	"date": true, "which": true, "whereis": true, "find": true, "grep": true,
	"rg": true, "wc": true, "sort": true, "uniq": true, "diff": true,
	"stat": true, "file": true, "df": true, "du": true, "tree": true,
	"true": true, "false": true, "test": true,
}

var highDangerBins = map[string]bool{
	"rm": true, "rmdir": true, "shred": true, "dd": true, "mkfs": true,
	"fdisk": true, "parted": true, "shutdown": true, "reboot": true,
	"poweroff": true, "sudo": true, "su": true, "doas": true,
}

func hasShellMetachar(s string) (string, bool) {
	for _, m := range []struct {
		tok    string
		reason string
	}{
		{"&&", "chains commands with &&"},
		{"||", "chains commands with ||"},
		{"$(", "uses command substitution $("},
		{";", "chains commands with ;"},
		{"|", "pipes output with |"},
		{">", "redirects output with >"},
		{"<", "redirects input with <"},
		{"`", "uses backtick command substitution"},
		{"\n", "contains multiple command lines"},
	} {
		if strings.Contains(s, m.tok) {
			return m.reason, true
		}
	}
	return "", false
}

// ClassifyCommand returns a conservative risk classification (safe, caution, danger)
// and a short human-readable reason for display in terminal confirmation dialogs.
func ClassifyCommand(command string, args []string) (DangerLevel, string) {
	full := strings.TrimSpace(command + " " + strings.Join(args, " "))
	lower := strings.ToLower(full)
	if lower == "" {
		return DangerCaution, "empty command"
	}

	// Destructive patterns anywhere in command line (including sh -c "...").
	for _, pat := range []struct {
		substr string
		reason string
	}{
		{"rm -rf", "recursive forced delete"},
		{"rm -fr", "recursive forced delete"},
		{"curl ", "network request"},
		{"wget ", "network request"},
		{"git push --force", "force-pushes git history"},
		{"git reset --hard", "discards uncommitted git changes"},
		{"chmod 777", "grants world read/write/execute"},
		{"> /dev/", "writes to device file"},
		{"| sh", "pipes remote/generated output to shell"},
		{"| bash", "pipes remote/generated output to shell"},
	} {
		if strings.Contains(lower, pat.substr) {
			if pat.substr == "curl " || pat.substr == "wget " {
				if strings.Contains(lower, "| sh") || strings.Contains(lower, "| bash") {
					return DangerHigh, "downloads and executes shell script"
				}
				return DangerCaution, pat.reason
			}
			return DangerHigh, pat.reason
		}
	}

	// Unwrap "sh -c <cmd>" to inspect the inner command and its flags.
	// Track any shell metacharacter so chaining/piping/redirection/substitution
	// always promotes the result to at least caution while allowing high-danger
	// checks (e.g. find -delete / find -exec ... \;) to win.
	metaReason, metaFound := hasShellMetachar(full)
	base := command
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	base = strings.ToLower(base)

	if (base == "sh" || base == "bash" || base == "zsh") && len(args) >= 2 && args[0] == "-c" {
		inner := args[1]
		if mr, ok := hasShellMetachar(inner); ok {
			metaReason, metaFound = mr, true
		}
		parts := strings.Fields(inner)
		if len(parts) > 0 {
			lvl, reason := ClassifyCommand(parts[0], parts[1:])
			if lvl == DangerHigh {
				return lvl, reason
			}
			if metaFound {
				return DangerCaution, metaReason
			}
			return lvl, reason
		}
		return DangerCaution, "empty shell command"
	}

	if highDangerBins[base] {
		return DangerHigh, "potentially destructive command (" + base + ")"
	}

	// Inspect flags on otherwise read-only tools that can delete, execute, or write files.
	switch base {
	case "find":
		for _, a := range args {
			la := strings.ToLower(a)
			switch la {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir":
				return DangerHigh, "find flag " + a + " deletes or executes"
			case "-fprint", "-fprint0", "-fprintf", "-fls":
				return DangerCaution, "find flag " + a + " writes to a file"
			}
		}
	case "sort":
		for _, a := range args {
			la := strings.ToLower(a)
			if la == "-o" || la == "--output" || strings.HasPrefix(la, "--output=") ||
				la == "--compress-program" || strings.HasPrefix(la, "--compress-program=") {
				return DangerCaution, "sort flag " + a + " writes files or runs a program"
			}
			// Combined short flags such as -uo or -ro.
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'o') {
				return DangerCaution, "sort flag " + a + " writes output to a file"
			}
		}
	case "git":
		if len(args) > 0 && !metaFound {
			switch strings.ToLower(args[0]) {
			case "status", "diff", "log", "show", "branch", "rev-parse":
				return DangerSafe, "read-only git command"
			case "push", "clean", "checkout", "restore", "reset", "rebase":
				return DangerCaution, "modifies repository state"
			}
		}
	}

	if metaFound {
		return DangerCaution, metaReason
	}
	if safeCommandBins[base] {
		return DangerSafe, "read-only inspection command"
	}
	return DangerCaution, "may modify files or run arbitrary code"
}
