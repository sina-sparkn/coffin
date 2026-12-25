package acp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type cappedBuffer struct {
	mu        sync.Mutex
	limit     int
	data      []byte
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if b.limit > 0 && len(b.data) > b.limit {
		drop := len(b.data) - b.limit
		b.data = append([]byte(nil), b.data[drop:]...)
		b.truncated = true
	}
	return len(p), nil
}

func (b *cappedBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data), b.truncated
}

func isStopped(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func readLineLimit(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			if len(buf) > 0 && errors.Is(err, io.EOF) {
				return buf, nil
			}
			return nil, err
		}
		buf = append(buf, chunk...)
		if len(buf) > limit {
			return nil, errors.New("json-rpc line exceeds limit")
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

// LogDir returns the default directory for Coffin ACP wire logs.
func LogDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "coffin", "logs")
}

const (
	maxLogFiles = 20
	maxLogAge   = 14 * 24 * time.Hour
)

// pruneOldLogs removes stale Coffin wire logs from dir (>14 days or beyond newest 20).
func pruneOldLogs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type logEntry struct {
		path string
		mod  time.Time
	}
	var logs []logEntry
	cutoff := time.Now().Add(-maxLogAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(p)
			continue
		}
		logs = append(logs, logEntry{path: p, mod: info.ModTime()})
	}
	if len(logs) <= maxLogFiles {
		return
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].mod.After(logs[j].mod) })
	for _, old := range logs[maxLogFiles:] {
		_ = os.Remove(old.path)
	}
}

// CheckLogWritable non-destructively verifies whether the configured ACP wire
// log destination (file or directory) is usable and writable.
func CheckLogWritable() (status string, target string, err error) {
	envPath := strings.TrimSpace(os.Getenv("COFFIN_LOG"))
	switch strings.ToLower(envPath) {
	case "", "off", "none", "0", "false":
		if envPath == "" {
			return "disabled", "opt-in (set COFFIN_LOG=on or file path)", nil
		}
		return "disabled", "COFFIN_LOG=" + envPath, nil
	case "on", "1", "true":
		envPath = ""
	}
	dir := LogDir()
	target = dir
	if envPath != "" {
		target = envPath
		info, statErr := os.Stat(envPath)
		if statErr == nil {
			if info.IsDir() {
				return "error", target, errors.New("configured COFFIN_LOG path is a directory, expected a file")
			}
			// Existing file: verify append/write access without truncating or writing bytes.
			f, openErr := os.OpenFile(envPath, os.O_WRONLY|os.O_APPEND, 0)
			if openErr != nil {
				return "error", target, openErr
			}
			if closeErr := f.Close(); closeErr != nil {
				return "error", target, closeErr
			}
			return "writable", target, nil
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "error", target, statErr
		}
		dir = filepath.Dir(envPath)
	}
	if dir == "" {
		return "error", target, errors.New("unable to determine log directory")
	}

	// Non-destructively inspect dir or its nearest existing ancestor without
	// leaving newly created directories behind during diagnostics.
	checkDir := dir
	for {
		info, statErr := os.Stat(checkDir)
		if statErr == nil {
			if !info.IsDir() {
				return "error", target, fmt.Errorf("parent path %q is not a directory", checkDir)
			}
			f, probeErr := os.CreateTemp(checkDir, ".coffin-log-probe-*")
			if probeErr != nil {
				return "error", target, probeErr
			}
			name := f.Name()
			closeErr := f.Close()
			removeErr := os.Remove(name)
			if closeErr != nil {
				return "error", target, closeErr
			}
			if removeErr != nil {
				return "error", target, removeErr
			}
			return "writable", target, nil
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "error", target, statErr
		}
		parent := filepath.Dir(checkDir)
		if parent == checkDir {
			return "error", target, statErr
		}
		checkDir = parent
	}
}

func (c *Client) openLog() error {
	// Wire logging is strictly opt-in so prompts and file contents are never
	// written to disk unexpectedly (audit #6). Set COFFIN_LOG=on or a path to enable.
	envPath := strings.TrimSpace(os.Getenv("COFFIN_LOG"))
	switch strings.ToLower(envPath) {
	case "", "off", "none", "0", "false":
		return nil
	case "on", "1", "true":
		envPath = ""
	}
	path := envPath
	if path == "" {
		dir := LogDir()
		if dir == "" {
			return errors.New("unable to determine log directory")
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		pruneOldLogs(dir)
		safe := strings.NewReplacer(" ", "_", "/", "_", ":", "_", ".", "_").Replace(c.AgentName)
		path = filepath.Join(dir, fmt.Sprintf("%s_%s.log", safe, time.Now().Format("20060102_150405")))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	c.logMu.Lock()
	c.logFile = f
	c.logMu.Unlock()
	return nil
}

func (c *Client) logLine(prefix, body string) {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	if c.logFile == nil {
		return
	}
	_, _ = fmt.Fprintf(c.logFile, "%s %s\n", prefix, strings.TrimSpace(body))
}
