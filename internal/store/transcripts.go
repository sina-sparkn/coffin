package store

import (
	"database/sql"
	"strings"
	"time"
)

// Message represents a persisted conversation block in SQLite.
type Message struct {
	ID        int64
	SessionID int64
	BlockID   uint64
	Role      string // "user", "agent", "thought", "tool", "shell", "system", "error"
	Content   string
	MetaJSON  string
	CreatedAt string
}

// MessageSearchResult pairs a matched message with its owning session metadata.
type MessageSearchResult struct {
	Message
	SessionTitle string
	Agent        string
}

func migrateMessages(tx *sql.Tx) error {
	const schema = `
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id INTEGER NOT NULL,
	block_id INTEGER NOT NULL DEFAULT 0,
	role TEXT NOT NULL,
	content TEXT NOT NULL,
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, id);`
	_, err := tx.Exec(schema)
	return err
}

// SaveMessage inserts or updates a conversation message belonging to sessionID.
// When blockID > 0 and an entry already exists for (session_id, block_id), its
// content and meta_json are updated in place.
func (d *DB) SaveMessage(sessionID int64, blockID uint64, role, content, metaJSON string) error {
	if d == nil || d.conn == nil || sessionID == 0 {
		return nil
	}
	if metaJSON == "" {
		metaJSON = "{}"
	}
	if blockID > 0 {
		res, err := d.conn.Exec(
			`UPDATE messages SET role = ?, content = ?, meta_json = ? WHERE session_id = ? AND block_id = ?`,
			role, content, metaJSON, sessionID, int64(blockID),
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.conn.Exec(
		`INSERT INTO messages (session_id, block_id, role, content, meta_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		sessionID, int64(blockID), role, content, metaJSON, now,
	)
	return err
}

// LoadMessages returns the most recent limit conversation messages for sessionID
// in chronological order.
func (d *DB) LoadMessages(sessionID int64, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 2000
	}
	rows, err := d.conn.Query(
		`SELECT id, session_id, block_id, role, content, meta_json, created_at
		 FROM (
		   SELECT id, session_id, block_id, role, content, meta_json, created_at
		   FROM messages WHERE session_id = ? ORDER BY id DESC LIMIT ?
		 )
		 ORDER BY id ASC`,
		sessionID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var bid int64
		if err := rows.Scan(&m.ID, &m.SessionID, &bid, &m.Role, &m.Content, &m.MetaJSON, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.BlockID = uint64(bid)
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteMessages deletes all saved transcript messages for a single session.
func (d *DB) DeleteMessages(sessionID int64) error {
	if d == nil || d.conn == nil || sessionID == 0 {
		return nil
	}
	_, err := d.conn.Exec(`DELETE FROM messages WHERE session_id = ?`, sessionID)
	return err
}

// DeleteAllMessages deletes all saved transcript messages across all sessions.
func (d *DB) DeleteAllMessages() error {
	if d == nil || d.conn == nil {
		return nil
	}
	_, err := d.conn.Exec(`DELETE FROM messages`)
	return err
}

// CountMessages counts saved transcript messages (for sessionID when > 0, else all).
func (d *DB) CountMessages(sessionID int64) (int, error) {
	if d == nil || d.conn == nil {
		return 0, nil
	}
	var count int
	var err error
	if sessionID > 0 {
		err = d.conn.QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id = ?`, sessionID).Scan(&count)
	} else {
		err = d.conn.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&count)
	}
	return count, err
}

// SearchMessages performs case-insensitive search across all saved transcripts.
func (d *DB) SearchMessages(query string, limit int) ([]MessageSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 40
	}
	like := "%" + strings.ToLower(q) + "%"
	rows, err := d.conn.Query(
		`SELECT m.id, m.session_id, m.block_id, m.role, m.content, m.meta_json, m.created_at, s.title, s.agent
		 FROM messages m
		 JOIN sessions s ON s.id = m.session_id
		 WHERE LOWER(m.content) LIKE ?
		 ORDER BY m.id DESC LIMIT ?`,
		like, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageSearchResult
	for rows.Next() {
		var r MessageSearchResult
		var bid int64
		if err := rows.Scan(&r.ID, &r.SessionID, &bid, &r.Role, &r.Content, &r.MetaJSON, &r.CreatedAt, &r.SessionTitle, &r.Agent); err != nil {
			return nil, err
		}
		r.BlockID = uint64(bid)
		out = append(out, r)
	}
	return out, rows.Err()
}
