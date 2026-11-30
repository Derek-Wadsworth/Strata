package db

import (
	"database/sql"
	"fmt"
	"time"
)

// RemoteCacheEntry is a cached remote payload with age.
type RemoteCacheEntry struct {
	Key       string
	Body      string
	FetchedAt time.Time
}

// PutRemoteCache stores or replaces a cache entry.
func (d *DB) PutRemoteCache(key, body string, fetchedAt time.Time) error {
	_, err := d.sql.Exec(`
		INSERT INTO remote_cache(key, body, fetched_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET body = excluded.body, fetched_at = excluded.fetched_at`,
		key, body, fetchedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("put remote cache: %w", err)
	}
	return nil
}

// GetRemoteCache returns a cache entry if present.
func (d *DB) GetRemoteCache(key string) (RemoteCacheEntry, bool, error) {
	row := d.sql.QueryRow(`SELECT key, body, fetched_at FROM remote_cache WHERE key = ?`, key)
	var (
		e         RemoteCacheEntry
		fetchedAt string
	)
	if err := row.Scan(&e.Key, &e.Body, &fetchedAt); err != nil {
		if err == sql.ErrNoRows {
			return RemoteCacheEntry{}, false, nil
		}
		return RemoteCacheEntry{}, false, err
	}
	t, err := time.Parse(time.RFC3339Nano, fetchedAt)
	if err != nil {
		t, err = time.Parse(time.RFC3339, fetchedAt)
		if err != nil {
			return RemoteCacheEntry{}, false, fmt.Errorf("parse fetched_at: %w", err)
		}
	}
	e.FetchedAt = t
	return e, true, nil
}
