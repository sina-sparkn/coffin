package acp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxReadFileBytes = 4 * 1024 * 1024 // prevents OOM or exceeding the 10 MiB RPC line limit
	maxTerminals     = 16
)

type managedTerminal struct {
	id       string
	cmd      *exec.Cmd
	buf      *cappedBuffer
	done     chan struct{}
	exitCode *int
	signal   *string
	mu       sync.Mutex
}

func readBounded(r io.Reader, limit int64, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file %q exceeds %d MiB read limit", label, limit/(1024*1024))
	}
	return data, nil
}

func (c *Client) readTextFile(p FSReadParams) (string, error) {
	resolved, err := ResolveWithinRoot(c.ProjectRoot, p.Path)
	if err != nil {
		return "", err
	}
	f, err := os.Open(resolved)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%q is a directory", p.Path)
	}
	if info.Size() > maxReadFileBytes {
		return "", fmt.Errorf("file %q exceeds %d MiB read limit", p.Path, maxReadFileBytes/(1024*1024))
	}
	data, err := readBounded(f, maxReadFileBytes, p.Path)
	if err != nil {
		return "", err
	}
	text := string(data)
	if p.Line != nil {
		lines := strings.Split(text, "\n")
		start := max(0, *p.Line-1)
		if start >= len(lines) {
			return "", nil
		}
		end := len(lines)
		if p.Limit != nil && *p.Limit >= 0 && start+*p.Limit < end {
			end = start + *p.Limit
		}
		text = strings.Join(lines[start:end], "\n")
	}
	return text, nil
}

// realProjectRoot returns the absolute, symlink-resolved path for root.
func realProjectRoot(root string) string {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return filepath.Clean(root)
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		return realRoot
	}
	return filepath.Clean(absRoot)
}

// isSensitiveWritePath reports whether rel targets VCS hooks, CI workflows,
// or Coffin configuration files that can execute code or weaken safeguards.
// rel must already be symlink-resolved relative to the resolved project root.
func isSensitiveWritePath(rel string) (bool, string) {
	norm := strings.ToLower(filepath.ToSlash(filepath.Clean(rel)))
	norm = strings.TrimPrefix(norm, "./")
	segs := strings.Split(norm, "/")
	for _, seg := range segs {
		switch seg {
		case ".git":
			return true, "writes inside .git/ (can install executable hooks or alter repository config)"
		case ".githooks":
			return true, "writes inside .githooks/ (executable git hooks)"
		case ".github":
			return true, "writes inside .github/ (workflows, actions, or repository automation)"
		case ".husky":
			return true, "writes inside .husky/ (executable git hooks)"
		case ".circleci":
			return true, "writes CI pipeline configuration"
		}
	}
	base := segs[len(segs)-1]
	switch {
	case base == ".gitlab-ci.yml" || base == ".gitlab-ci.yaml":
		return true, "writes CI pipeline configuration"
	case strings.Contains(norm, ".config/coffin") || strings.HasSuffix(norm, "coffin/config.json") || base == ".coffin.json":
		return true, "writes Coffin configuration"
	}
	return false, ""
}

// writeTextFile writes atomically via a temporary file in the target directory
// so interrupted writes cannot truncate or corrupt project files.
func (c *Client) writeTextFile(p FSWriteParams) error {
	resolved, err := ResolveWithinRoot(c.ProjectRoot, p.Path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(resolved)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	existed := false
	hasSnapshot := true
	oldContent := ""
	if info, err := os.Stat(resolved); err == nil {
		perm = info.Mode().Perm()
		existed = true
		hasSnapshot = false
		if info.Size() <= maxReadFileBytes {
			if f, oerr := os.Open(resolved); oerr == nil {
				if data, rerr := readBounded(f, maxReadFileBytes, p.Path); rerr == nil {
					oldContent = string(data)
					hasSnapshot = true
				}
				_ = f.Close()
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		existed = true
		hasSnapshot = false
	}
	rel := p.Path
	if r, rerr := filepath.Rel(realProjectRoot(c.ProjectRoot), resolved); rerr == nil {
		rel = r
	}
	if c.OnBeforeWrite != nil && hasSnapshot {
		c.OnBeforeWrite(rel, existed, oldContent, p.Content)
	}
	tmp, err := os.CreateTemp(dir, ".coffin-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.WriteString(p.Content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, resolved); err != nil {
		return err
	}
	cleanup = false
	// Clear all session-scoped terminal approvals whenever the agent modifies a file
	// so previously approved commands cannot run against changed project state.
	c.termPolicyMu.Lock()
	c.termSessionAllowed = nil
	c.termPolicyMu.Unlock()
	c.emit(Event{
		Kind: EventFileWrite,
		FileWrite: &FileWriteSnapshot{
			Path:        rel,
			Existed:     existed,
			HasSnapshot: hasSnapshot,
			OldContent:  oldContent,
			NewContent:  p.Content,
		},
	})
	return nil
}

func (c *Client) terminalCreate(p TerminalCreateParams) (string, error) {
	if strings.TrimSpace(p.Command) == "" {
		return "", errors.New("empty command")
	}
	cwd := c.ProjectRoot
	if p.CWD != "" {
		resolved, err := ResolveWithinRoot(c.ProjectRoot, p.CWD)
		if err != nil {
			return "", err
		}
		cwd = resolved
	}
	limit := p.OutputByteLimit
	if limit <= 0 {
		limit = defaultTermMaxBuf
	}
	buf := &cappedBuffer{limit: limit}

	// Atomically reserve a terminal slot while holding termMu so concurrent
	// requests can never exceed maxTerminals.
	c.termMu.Lock()
	if len(c.terminals) >= maxTerminals {
		c.termMu.Unlock()
		return "", fmt.Errorf("maximum concurrent terminals reached (%d)", maxTerminals)
	}
	c.termSeq++
	id := fmt.Sprintf("terminal-%d", c.termSeq)
	doneCh := make(chan struct{})
	c.terminals[id] = &managedTerminal{id: id, buf: buf, done: doneCh}
	c.termMu.Unlock()

	started := false
	defer func() {
		if !started {
			c.termMu.Lock()
			delete(c.terminals, id)
			c.termMu.Unlock()
		}
	}()

	cmd := exec.CommandContext(c.ctx, p.Command, p.Args...)
	cmd.Dir = cwd
	setProcessGroup(cmd)
	env := os.Environ()
	for _, ev := range p.Env {
		env = append(env, ev.Name+"="+ev.Value)
	}
	cmd.Env = env
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	started = true

	mt := &managedTerminal{id: id, cmd: cmd, buf: buf, done: doneCh}
	c.termMu.Lock()
	c.terminals[id] = mt
	c.termMu.Unlock()

	displayCmd := strings.TrimSpace(p.Command + " " + strings.Join(p.Args, " "))
	c.emit(Event{Kind: EventTerminal, TermID: id, TermCmd: displayCmd})

	go func() {
		err := cmd.Wait()
		code := 0
		var sigStr *string
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
				sigStr = exitSignal(ee)
			} else {
				code = -1
			}
		}
		mt.mu.Lock()
		mt.exitCode = &code
		mt.signal = sigStr
		mt.mu.Unlock()
		close(mt.done)
		out, _ := buf.snapshot()
		c.emit(Event{Kind: EventTerminal, TermID: id, TermCmd: displayCmd, TermOut: out, TermExit: &code})
	}()

	return id, nil
}

func (c *Client) getTerminal(id string) (*managedTerminal, error) {
	c.termMu.Lock()
	defer c.termMu.Unlock()
	t, ok := c.terminals[id]
	if !ok {
		return nil, fmt.Errorf("unknown terminal %q", id)
	}
	return t, nil
}

func (c *Client) terminalOutput(id string) (TerminalOutputResponse, error) {
	t, err := c.getTerminal(id)
	if err != nil {
		return TerminalOutputResponse{}, err
	}
	out, trunc := t.buf.snapshot()
	resp := TerminalOutputResponse{Output: out, Truncated: trunc}
	t.mu.Lock()
	if t.exitCode != nil {
		resp.ExitStatus = &TerminalExitStatus{ExitCode: t.exitCode, Signal: t.signal}
	}
	t.mu.Unlock()
	return resp, nil
}

func (c *Client) terminalKill(id string) {
	t, err := c.getTerminal(id)
	if err != nil {
		return
	}
	killProcessGroup(t.cmd, t.done)
}

func (c *Client) terminalWait(id string) (TerminalExitStatus, error) {
	t, err := c.getTerminal(id)
	if err != nil {
		return TerminalExitStatus{}, err
	}
	select {
	case <-t.done:
	case <-c.stopCh:
		return TerminalExitStatus{}, errors.New("agent stopped")
	case <-c.ctx.Done():
		return TerminalExitStatus{}, c.ctx.Err()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return TerminalExitStatus{ExitCode: t.exitCode, Signal: t.signal}, nil
}

func (c *Client) terminalRelease(id string) {
	c.terminalKill(id)
	c.termMu.Lock()
	delete(c.terminals, id)
	c.termMu.Unlock()
}
