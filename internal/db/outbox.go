package db

import (
	"database/sql"
	"fmt"
	"time"
)

// Outbox kinds (extend later for MR/comments).
const (
	OutboxPush          = "git-push"
	OutboxPull          = "git-pull"
	OutboxHostMRComment = "host-mr-comment"
)

// OutboxItem is a queued network action.
type OutboxItem struct {
	ID        int64
	Kind      string
	Payload   string // JSON
	CreatedAt time.Time
	Attempts  int
	LastError string
}

// EnqueueOutbox appends a retryable network action.
func (d *DB) EnqueueOutbox(kind, payload string, createdAt time.Time) (int64, error) {
	res, err := d.sql.Exec(`
		INSERT INTO outbox(kind, payload, created_at, attempts, last_error)
		VALUES (?, ?, ?, 0, NULL)`,
		kind, payload, createdAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return 0, fmt.Errorf("enqueue outbox: %w", err)
	}
	return res.LastInsertId()
}

// ListOutbox returns pending items oldest-first.
func (d *DB) ListOutbox() ([]OutboxItem, error) {
	rows, err := d.sql.Query(`
		SELECT id, kind, payload, created_at, attempts, last_error
		FROM outbox
		ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list outbox: %w", err)
	}
	defer rows.Close()
	var out []OutboxItem
	for rows.Next() {
		item, err := scanOutbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// CountOutbox returns how many actions are waiting.
func (d *DB) CountOutbox() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count outbox: %w", err)
	}
	return n, nil
}

// MarkOutboxAttempt records a failed attempt.
func (d *DB) MarkOutboxAttempt(id int64, lastError string) error {
	_, err := d.sql.Exec(`
		UPDATE outbox SET attempts = attempts + 1, last_error = ?
		WHERE id = ?`, lastError, id)
	if err != nil {
		return fmt.Errorf("mark outbox attempt: %w", err)
	}
	return nil
}

// DeleteOutbox removes a successfully replayed item.
func (d *DB) DeleteOutbox(id int64) error {
	_, err := d.sql.Exec(`DELETE FROM outbox WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete outbox: %w", err)
	}
	return nil
}

func scanOutbox(row rowScanner) (OutboxItem, error) {
	var (
		item      OutboxItem
		createdAt string
		lastErr   sql.NullString
	)
	if err := row.Scan(&item.ID, &item.Kind, &item.Payload, &createdAt, &item.Attempts, &lastErr); err != nil {
		return OutboxItem{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		t, err = time.Parse(time.RFC3339, createdAt)
		if err != nil {
			return OutboxItem{}, fmt.Errorf("parse outbox created_at: %w", err)
		}
	}
	item.CreatedAt = t
	if lastErr.Valid {
		item.LastError = lastErr.String
	}
	return item, nil
}
