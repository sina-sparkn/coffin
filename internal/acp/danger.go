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
	"env": true, "printenv": true, "true": true, "false": true, "test": true,
}

var highDangerBins = map[string]bool{
	"rm": true, "rmdir": true, "shred": true, "dd": true, "mkfs": true,
	"fdisk": true, "parted": true, "shutdown": true, "reboot": true,
	"poweroff": true, "sudo": true, "su": true, "doas": true,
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

	base := command
	if idx := strings.LastIndexAny(base, `/\`); idx >= 0 {
		base = base[idx+1:]
	}
	base = strings.ToLower(base)

	// Unwrap "sh -c <cmd>" to inspect the inner command too.
	if (base == "sh" || base == "bash" || base == "zsh") && len(args) >= 2 && args[0] == "-c" {
		parts := strings.Fields(args[1])
		if len(parts) > 0 {
			return ClassifyCommand(parts[0], parts[1:])
		}
	}

	if highDangerBins[base] {
		return DangerHigh, "potentially destructive command (" + base + ")"
	}
	if base == "git" && len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "status", "diff", "log", "show", "branch", "rev-parse":
			return DangerSafe, "read-only git command"
		case "push", "clean", "checkout", "restore", "reset", "rebase":
			return DangerCaution, "modifies repository state"
		}
	}
	if safeCommandBins[base] {
		return DangerSafe, "read-only inspection command"
	}
	return DangerCaution, "may modify files or run arbitrary code"
}
