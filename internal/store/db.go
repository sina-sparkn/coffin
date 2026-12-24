// Package store persists ACP sessions in SQLite and prompt/shell history in JSONL.
package store

import (
	"bufio"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Session represents a persisted ACP session row.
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
	Archived       bool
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
	// Single connection prevents WAL/header races across concurrent sessions.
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
	// Wrap schema creation and migrations in a transaction so interrupted or
	// failing migrations never leave the database in a partial state.
	tx, err := conn.Begin()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(schema); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := migrateSessions(tx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &DB{conn: conn}, nil
}

func sessionsHasColumn(q interface {
	Query(query string, args ...any) (*sql.Rows, error)
}, want string) (bool, error) {
	rows, err := q.Query(`PRAGMA table_info(sessions)`)
	if err != nil {
		return false, err
	}
	found := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return false, err
		}
		if name == want {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, err
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	return found, nil
}

func migrateSessions(tx *sql.Tx) error {
	hasArchived, err := sessionsHasColumn(tx, "archived")
	if err != nil {
		return err
	}
	if !hasArchived {
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN archived INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	return nil
}

// CheckHealth verifies database connectivity and migrated schema readiness.
func (d *DB) CheckHealth() error {
	if err := d.Ping(); err != nil {
		return err
	}
	ok, err := sessionsHasColumn(d.conn, "archived")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("sessions table missing required archived column")
	}
	return nil
}

func (d *DB) Close() error {
	if d == nil || d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

// Ping checks database connectivity for diagnostics.
func (d *DB) Ping() error {
	if d == nil || d.conn == nil {
		return sql.ErrConnDone
	}
	return d.conn.Ping()
}

type sessionMeta struct {
	CWD     string `json:"cwd,omitempty"`
	Command string `json:"command,omitempty"`
}

func (d *DB) CreateSession(title, agent, identity, agentSessionID, cwd, command string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	meta, _ := json.Marshal(sessionMeta{CWD: cwd, Command: command})
	res, err := d.conn.Exec(
		`INSERT INTO sessions (agent, agent_identity, agent_session_id, title, protocol, meta_json, archived, created_at, last_used)
		 VALUES (?, ?, ?, ?, 'acp', ?, 0, ?, ?)`,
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

func (d *DB) ArchiveSession(id int64, archived bool) error {
	flag := 0
	if archived {
		flag = 1
	}
	_, err := d.conn.Exec(`UPDATE sessions SET archived = ? WHERE id = ?`, flag, id)
	return err
}

func (d *DB) DeleteSession(id int64) error {
	_, err := d.conn.Exec(`DELETE FROM sessions WHERE id = ?`, id)
	return err
}

func (d *DB) ListSessions(limit int) ([]Session, error) {
	return d.SearchSessions("", false, limit)
}

func (d *DB) SearchSessions(query string, includeArchived bool, limit int) ([]Session, error) {
	if limit <= 0 {
		limit = 50
	}
	var conds []string
	var args []any
	if !includeArchived {
		conds = append(conds, "archived = 0")
	}
	q := strings.TrimSpace(query)
	if q != "" {
		like := "%" + strings.ToLower(q) + "%"
		conds = append(conds, "(LOWER(title) LIKE ? OR LOWER(agent) LIKE ? OR LOWER(meta_json) LIKE ?)")
		args = append(args, like, like, like)
	}
	sqlStr := `SELECT id, agent, agent_identity, agent_session_id, title, protocol, prompt_count, meta_json, archived, created_at, last_used FROM sessions`
	if len(conds) > 0 {
		sqlStr += " WHERE " + strings.Join(conds, " AND ")
	}
	sqlStr += " ORDER BY last_used DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.conn.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		var metaJSON string
		var archived int
		if err := rows.Scan(&s.ID, &s.Agent, &s.AgentIdentity, &s.AgentSessionID, &s.Title, &s.Protocol, &s.PromptCount, &metaJSON, &archived, &s.CreatedAt, &s.LastUsed); err != nil {
			return nil, err
		}
		var m sessionMeta
		if strings.TrimSpace(metaJSON) != "" {
			if err := json.Unmarshal([]byte(metaJSON), &m); err != nil {
				return nil, fmt.Errorf("decode metadata for session %d: %w", s.ID, err)
			}
		}
		s.CWD = m.CWD
		s.Command = m.Command
		s.Archived = archived != 0
		out = append(out, s)
	}
	return out, rows.Err()
}

// LatestSession returns the most recently used non-archived session, optionally
// preferring one matching cwd.
func (d *DB) LatestSession(cwd string) (*Session, error) {
	list, err := d.SearchSessions("", false, 20)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	if cwd != "" {
		clean := filepath.Clean(cwd)
		for i := range list {
			if filepath.Clean(list[i].CWD) == clean {
				return &list[i], nil
			}
		}
	}
	return &list[0], nil
}

// History persists prompt/shell entries per project as JSONL.
type History struct {
	mu      sync.Mutex
	path    string
	items   []string
	lastErr error
}

func historyDirName(projectRoot string) (hashed, legacy string) {
	clean := filepath.Clean(projectRoot)
	legacy = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(clean)
	sum := sha256.Sum256([]byte(clean))
	hashed = legacy + "-" + hex.EncodeToString(sum[:4])
	return hashed, legacy
}

func LoadHistory(projectRoot, kind string) *History {
	hashed, legacy := historyDirName(projectRoot)
	base := filepath.Join(StateDir(), "history")
	path := filepath.Join(base, hashed, kind+".jsonl")
	readPath := path
	if _, err := os.Stat(readPath); err != nil {
		// Fall back read-only to legacy unhashed path if present.
		alt := filepath.Join(base, legacy, kind+".jsonl")
		if _, err2 := os.Stat(alt); err2 == nil {
			readPath = alt
		}
	}
	h := &History{path: path}
	f, err := os.Open(readPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.lastErr = err
		}
		return h
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	malformed := 0
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var entry struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			malformed++
			continue
		}
		if entry.Text != "" {
			h.items = append(h.items, entry.Text)
		}
	}
	scanErr := sc.Err()
	closeErr := f.Close()
	switch {
	case scanErr != nil:
		h.lastErr = scanErr
	case closeErr != nil:
		h.lastErr = closeErr
	case malformed > 0:
		h.lastErr = fmt.Errorf("%d malformed history line(s) skipped in %s", malformed, readPath)
	}
	return h
}

func (h *History) Append(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.items) > 0 && h.items[len(h.items)-1] == text {
		return nil
	}
	b, err := json.Marshal(struct {
		Text string `json:"text"`
		At   string `json:"at"`
	}{Text: text, At: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		h.lastErr = err
		return err
	}
	payload := append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		h.lastErr = err
		return err
	}
	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		h.lastErr = err
		return err
	}
	n, err := f.Write(payload)
	if err == nil && n != len(payload) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = f.Close()
		h.lastErr = err
		return err
	}
	if err := f.Close(); err != nil {
		h.lastErr = err
		return err
	}
	// Only update in-memory history after the disk write succeeds so failed
	// entries are never masked by duplicate detection on retry.
	h.items = append(h.items, text)
	h.lastErr = nil
	return nil
}

// Err returns the most recent history load or persistence error, if any.
func (h *History) Err() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr
}

// Items returns a copy of the loaded history entries.
func (h *History) Items() []string {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.items))
	copy(out, h.items)
	return out
}
