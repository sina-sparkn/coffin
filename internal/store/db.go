// Package store persists ACP sessions in SQLite and prompt/shell history in JSONL.
package store

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Session matches Toad's SQLite sessions table schema.
type Session struct {
	ID             int64
	Agent          string
	AgentIdentity  string
	AgentSessionID string
	Title          string
	Protocol       string
	PromptCount    int
	CWD            string
	Command        string
	CreatedAt      string
	LastUsed       string
}

type DB struct {
	conn *sql.DB
}

func StateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "coffin")
}

// Open initializes the SQLite database at path (or default XDG state path).
func Open(path string) (*DB, error) {
	if path == "" {
		dir := StateDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "coffin.db")
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Single connection prevents WAL/header races across concurrent sessions (from Crush).
	conn.SetMaxOpenConns(1)
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	const schema = `
CREATE TABLE IF NOT EXISTS sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	agent TEXT NOT NULL,
	agent_identity TEXT NOT NULL,
	agent_session_id TEXT NOT NULL,
	title TEXT NOT NULL,
	protocol TEXT NOT NULL DEFAULT 'acp',
	prompt_count INTEGER NOT NULL DEFAULT 0,
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	last_used TEXT NOT NULL
);`
	if _, err := conn.Exec(schema); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &DB{conn: conn}, nil
}

func (d *DB) Close() error {
	if d == nil || d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

type sessionMeta struct {
	CWD     string `json:"cwd,omitempty"`
	Command string `json:"command,omitempty"`
}

func (d *DB) CreateSession(title, agent, identity, agentSessionID, cwd, command string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	meta, _ := json.Marshal(sessionMeta{CWD: cwd, Command: command})
	res, err := d.conn.Exec(
		`INSERT INTO sessions (agent, agent_identity, agent_session_id, title, protocol, meta_json, created_at, last_used)
		 VALUES (?, ?, ?, ?, 'acp', ?, ?, ?)`,
		agent, identity, agentSessionID, title, string(meta), now, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *DB) TouchSession(id int64, incPrompt bool) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if incPrompt {
		_, err := d.conn.Exec(`UPDATE sessions SET last_used = ?, prompt_count = prompt_count + 1 WHERE id = ?`, now, id)
		return err
	}
	_, err := d.conn.Exec(`UPDATE sessions SET last_used = ? WHERE id = ?`, now, id)
	return err
}

func (d *DB) RenameSession(id int64, title string) error {
	_, err := d.conn.Exec(`UPDATE sessions SET title = ? WHERE id = ?`, title, id)
	return err
}

func (d *DB) ListSessions(limit int) ([]Session, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.conn.Query(
		`SELECT id, agent, agent_identity, agent_session_id, title, protocol, prompt_count, meta_json, created_at, last_used
		 FROM sessions ORDER BY last_used DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		var metaJSON string
		if err := rows.Scan(&s.ID, &s.Agent, &s.AgentIdentity, &s.AgentSessionID, &s.Title, &s.Protocol, &s.PromptCount, &metaJSON, &s.CreatedAt, &s.LastUsed); err != nil {
			return nil, err
		}
		var m sessionMeta
		_ = json.Unmarshal([]byte(metaJSON), &m)
		s.CWD = m.CWD
		s.Command = m.Command
		out = append(out, s)
	}
	return out, rows.Err()
}

// History persists prompt/shell entries per project as JSONL.
type History struct {
	path  string
	items []string
}

func LoadHistory(projectRoot, kind string) *History {
	safe := strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(filepath.Clean(projectRoot))
	dir := filepath.Join(StateDir(), "history", safe)
	h := &History{path: filepath.Join(dir, kind+".jsonl")}
	f, err := os.Open(h.path)
	if err != nil {
		return h
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var entry struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(sc.Bytes(), &entry) == nil && entry.Text != "" {
			h.items = append(h.items, entry.Text)
		}
	}
	return h
}

func (h *History) Append(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(h.items) > 0 && h.items[len(h.items)-1] == text {
		return
	}
	h.items = append(h.items, text)
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, err := json.Marshal(struct {
		Text string `json:"text"`
		At   string `json:"at"`
	}{Text: text, At: time.Now().UTC().Format(time.RFC3339)})
	if err == nil {
		_, _ = f.Write(append(b, '\n'))
	}
}

func (h *History) Items() []string { return h.items }
