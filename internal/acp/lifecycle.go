package acp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// CheckLogWritable verifies whether ACP wire logging is enabled and writable.
func CheckLogWritable() (status string, target string, err error) {
	envPath := strings.TrimSpace(os.Getenv("COFFIN_LOG"))
	switch strings.ToLower(envPath) {
	case "off", "none", "0", "false":
		return "disabled", "COFFIN_LOG=" + envPath, nil
	}
	dir := LogDir()
	target = dir
	if envPath != "" {
		target = envPath
		dir = filepath.Dir(envPath)
	}
	if dir == "" {
		return "error", target, errors.New("unable to determine log directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "error", target, err
	}
	f, err := os.CreateTemp(dir, ".coffin-log-probe-*")
	if err != nil {
		return "error", target, err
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

func (c *Client) openLog() error {
	envPath := strings.TrimSpace(os.Getenv("COFFIN_LOG"))
	switch strings.ToLower(envPath) {
	case "off", "none", "0", "false":
		return nil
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
