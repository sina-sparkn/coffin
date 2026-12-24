// Package store persists ACP sessions in SQLite and prompt/shell history in JSONL.
package store

import (
	"bufio"
	"crypto/rand"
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
	// Pre-create DB file with 0600 permissions so transcripts are never world-readable.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	_ = os.Chmod(path, 0o600)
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
	if err := migrateMessages(tx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Enforce 0600 on SQLite sidecar files (WAL/SHM) if present.
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if _, statErr := os.Stat(p); statErr == nil {
			_ = os.Chmod(p, 0o600)
		}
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

// FindSessionByAgentID looks up the most recent session matching agent identity and session ID.
func (d *DB) FindSessionByAgentID(identity, agentSessionID string) (*Session, error) {
	if identity == "" || agentSessionID == "" {
		return nil, nil
	}
	rows, err := d.conn.Query(
		`SELECT id, agent, agent_identity, agent_session_id, title, protocol, prompt_count, meta_json, archived, created_at, last_used
		 FROM sessions WHERE agent_identity = ? AND agent_session_id = ? ORDER BY last_used DESC LIMIT 1`,
		identity, agentSessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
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
	return &s, rows.Err()
}

// ListSessions returns non-archived sessions sorted by recency.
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

// historyEntry matches Coffin's JSONL history format; ID is optional so legacy
// {"text","at"} records remain fully compatible.
type historyEntry struct {
	ID   string `json:"id,omitempty"`
	Text string `json:"text"`
	At   string `json:"at,omitempty"`
}

// History persists prompt/shell entries per project as JSONL.
type History struct {
	mu            sync.Mutex
	path          string
	items         []string
	lastErr       error
	uncertainID   string
	uncertainText string
	appendFn      func(path string, payload []byte) (wrote bool, err error)
}

func historyDirName(projectRoot string) (hashed, legacy string) {
	clean := filepath.Clean(projectRoot)
	legacy = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(clean)
	sum := sha256.Sum256([]byte(clean))
	hashed = legacy + "-" + hex.EncodeToString(sum[:4])
	return hashed, legacy
}

func readHistoryFile(path string) ([]historyEntry, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var entries []historyEntry
	malformed := 0
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var e historyEntry
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			malformed++
			continue
		}
		if e.Text != "" {
			entries = append(entries, e)
		}
	}
	scanErr := sc.Err()
	closeErr := f.Close()
	if scanErr != nil {
		return entries, malformed, scanErr
	}
	if closeErr != nil {
		return entries, malformed, closeErr
	}
	return entries, malformed, nil
}

func mergeHistoryEntries(legacy, current []historyEntry) []historyEntry {
	var out []historyEntry
	seen := make(map[string]bool, len(legacy)+len(current))
	add := func(e historyEntry) {
		key := e.ID
		if key == "" {
			key = e.At + "\x00" + e.Text
		}
		if e.At == "" && e.ID == "" {
			// Skip only consecutive duplicates when entries lack timestamps/IDs.
			if len(out) > 0 && out[len(out)-1].Text == e.Text {
				return
			}
		} else if seen[key] {
			return
		} else {
			seen[key] = true
		}
		if len(out) > 0 && out[len(out)-1].Text == e.Text && out[len(out)-1].ID == e.ID {
			return
		}
		out = append(out, e)
	}
	for _, e := range legacy {
		add(e)
	}
	for _, e := range current {
		add(e)
	}
	return out
}

func writeHistoryAtomic(path string, entries []historyEntry) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".coffin-hist-*")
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
	for _, e := range entries {
		b, err := json.Marshal(e)
		if err != nil {
			_ = tmp.Close()
			return err
		}
		line := append(b, '\n')
		n, err := tmp.Write(line)
		if err == nil && n != len(line) {
			err = io.ErrShortWrite
		}
		if err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeMarkerAtomic(path string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".coffin-marker-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, err = tmp.WriteString(time.Now().UTC().Format(time.RFC3339) + "\n")
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func newEntryID() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func fileContainsEntryID(path, id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	entries, _, err := readHistoryFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].ID == id {
			return true, nil
		}
	}
	return false, nil
}

func defaultAppendFile(path string, payload []byte) (wrote bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	err = withHistoryFileLock(path, func() error {
		f, openErr := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if openErr != nil {
			return openErr
		}
		n, writeErr := f.Write(payload)
		if writeErr == nil && n != len(payload) {
			writeErr = io.ErrShortWrite
		}
		if writeErr != nil {
			wrote = n > 0
			_ = f.Close()
			return writeErr
		}
		if closeErr := f.Close(); closeErr != nil {
			// Write completed before Close failed: caller must reconcile before retry.
			wrote = true
			return closeErr
		}
		wrote = true
		return nil
	})
	return wrote, err
}

func LoadHistory(projectRoot, kind string) *History {
	hashed, legacy := historyDirName(projectRoot)
	base := filepath.Join(StateDir(), "history")
	path := filepath.Join(base, hashed, kind+".jsonl")
	legacyPath := filepath.Join(base, legacy, kind+".jsonl")
	markerPath := path + ".legacy-migrated"

	h := &History{path: path, appendFn: defaultAppendFile}

	// Only lock when either the destination directory or legacy file exists,
	// avoiding creating empty state directories for unused projects.
	_, newStatErr := os.Stat(path)
	_, legacyStatErr := os.Stat(legacyPath)
	needLock := !errors.Is(newStatErr, os.ErrNotExist) || !errors.Is(legacyStatErr, os.ErrNotExist)

	loadFn := func() error {
		_, markerErr := os.Stat(markerPath)
		_, curStatErr := os.Stat(path)
		// Recover automatically if the destination file disappeared even when
		// a previous migration marker exists.
		needMigration := markerErr != nil || errors.Is(curStatErr, os.ErrNotExist)

		var legacyEntries []historyEntry
		legacyExists := false
		legacyMalformed := 0
		var legacyErr error
		if needMigration {
			if _, err := os.Stat(legacyPath); err == nil {
				legacyExists = true
				legacyEntries, legacyMalformed, legacyErr = readHistoryFile(legacyPath)
				if legacyErr != nil && !errors.Is(legacyErr, os.ErrNotExist) {
					h.lastErr = legacyErr
				}
			}
		}

		curEntries, curMalformed, curErr := readHistoryFile(path)
		curUnreadable := curErr != nil && !errors.Is(curErr, os.ErrNotExist)
		if curUnreadable && h.lastErr == nil {
			h.lastErr = curErr
		}

		var finalEntries []historyEntry
		totalMalformed := curMalformed
		if legacyExists {
			totalMalformed += legacyMalformed
			finalEntries = mergeHistoryEntries(legacyEntries, curEntries)
			// Never overwrite an unreadable existing destination file or migrate
			// from an unreadable legacy file, to prevent destroying saved data.
			switch {
			case curUnreadable:
				h.lastErr = fmt.Errorf("legacy history migration aborted (destination unreadable): %w", curErr)
			case legacyErr != nil && !errors.Is(legacyErr, os.ErrNotExist):
				h.lastErr = fmt.Errorf("legacy history migration aborted (legacy unreadable): %w", legacyErr)
			case len(finalEntries) > 0:
				if err := writeHistoryAtomic(path, finalEntries); err != nil {
					if h.lastErr == nil {
						h.lastErr = fmt.Errorf("legacy history migration failed: %w", err)
					}
				} else if err := writeMarkerAtomic(markerPath); err != nil && h.lastErr == nil {
					h.lastErr = fmt.Errorf("legacy history marker failed: %w", err)
				}
			case legacyMalformed == 0 && errors.Is(curErr, os.ErrNotExist):
				// Empty legacy file: mark migrated without creating an empty file.
				if err := os.MkdirAll(filepath.Dir(markerPath), 0o700); err == nil {
					_ = writeMarkerAtomic(markerPath)
				}
			}
		} else {
			finalEntries = curEntries
		}

		for _, e := range finalEntries {
			h.items = append(h.items, e.Text)
		}
		if h.lastErr == nil && totalMalformed > 0 {
			h.lastErr = fmt.Errorf("%d malformed history line(s) skipped", totalMalformed)
		}
		return nil
	}

	if needLock {
		if err := withHistoryFileLock(path, loadFn); err != nil && h.lastErr == nil {
			// Fall back to unlocked read if lock creation fails so history remains readable.
			h.lastErr = fmt.Errorf("history lock failed: %w", err)
			_ = loadFn()
		}
	} else {
		_ = loadFn()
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

	// If a previous write completed bytes before Close() failed, reconcile by
	// checking whether the entry ID already landed on disk before rewriting.
	entryID := newEntryID()
	if h.uncertainID != "" && h.uncertainText == text {
		found, err := fileContainsEntryID(h.path, h.uncertainID)
		if err != nil {
			h.lastErr = err
			return err
		}
		if found {
			h.items = append(h.items, text)
			h.uncertainID = ""
			h.uncertainText = ""
			h.lastErr = nil
			return nil
		}
		entryID = h.uncertainID
	}

	b, err := json.Marshal(historyEntry{
		ID:   entryID,
		Text: text,
		At:   time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		h.lastErr = err
		return err
	}
	payload := append(b, '\n')
	fn := h.appendFn
	if fn == nil {
		fn = defaultAppendFile
	}
	wrote, err := fn(h.path, payload)
	if err != nil {
		if wrote {
			h.uncertainID = entryID
			h.uncertainText = text
		}
		h.lastErr = err
		return err
	}
	// Only update in-memory history after the disk write & close succeed.
	h.items = append(h.items, text)
	h.uncertainID = ""
	h.uncertainText = ""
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
