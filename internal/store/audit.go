package store

import (
	"context"
	"fmt"
	"time"
)

// AuditEntry is one action in the web UI.
type AuditEntry struct {
	TS     time.Time `json:"ts"`
	User   string    `json:"user"`
	Client string    `json:"client"` // IP address of the browser
	Action string    `json:"action"` // login, login_failed, logout, password_changed, ...
	Target string    `json:"target,omitempty"`
	Detail string    `json:"detail,omitempty"`
	OK     bool      `json:"ok"`
}

func (s *Store) migrateAudit(ctx context.Context) error {
	return s.conn.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.audit (
		ts     DateTime64(3, 'UTC'),
		user   String,
		client String,
		action LowCardinality(String),
		target String,
		detail String,
		ok     UInt8
	) ENGINE = MergeTree
	PARTITION BY toYYYYMM(ts)
	ORDER BY ts
	TTL toDateTime(ts) + INTERVAL 400 DAY`, s.db))
}

// InsertAudit stores one entry.
func (s *Store) InsertAudit(ctx context.Context, e AuditEntry) error {
	return s.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.audit (ts, user, client, action, target, detail, ok) VALUES (?, ?, ?, ?, ?, ?, ?)`, s.db),
		e.TS, e.User, e.Client, e.Action, e.Target, e.Detail, boolU8(e.OK))
}

// Audit lists entries in [from, to), newest first; action filters when set.
func (s *Store) Audit(ctx context.Context, from, to time.Time, action string, limit int) ([]AuditEntry, error) {
	q := fmt.Sprintf(`SELECT ts, user, client, action, target, detail, ok FROM %s.audit WHERE ts >= ? AND ts < ?`, s.db)
	args := []any{from, to}
	if action != "" {
		q += " AND action = ?"
		args = append(args, action)
	}
	q += fmt.Sprintf(" ORDER BY ts DESC LIMIT %d", limit)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var ok uint8
		if err := rows.Scan(&e.TS, &e.User, &e.Client, &e.Action, &e.Target, &e.Detail, &ok); err != nil {
			return nil, err
		}
		e.OK = ok == 1
		out = append(out, e)
	}
	return out, rows.Err()
}
