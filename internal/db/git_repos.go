package db

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"time"
)

// GitRepo is a linked Git working tree root.
type GitRepo struct {
	ID       int64
	RootPath string
	LinkedAt time.Time
}

// UpsertGitRepo records a repository root path.
func (d *DB) UpsertGitRepo(root string, linkedAt time.Time) (int64, error) {
	root = filepath.Clean(root)
	res, err := d.sql.Exec(`
		INSERT INTO git_repos(root_path, linked_at)
		VALUES (?, ?)
		ON CONFLICT(root_path) DO UPDATE SET linked_at = excluded.linked_at
	`, root, linkedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, fmt.Errorf("upsert git repo: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil || id == 0 {
		var existing int64
		err = d.sql.QueryRow(`SELECT id FROM git_repos WHERE root_path = ?`, root).Scan(&existing)
		if err != nil {
			return 0, fmt.Errorf("lookup git repo: %w", err)
		}
		return existing, nil
	}
	return id, nil
}

// ListGitRepos returns linked repository roots.
func (d *DB) ListGitRepos() ([]GitRepo, error) {
	rows, err := d.sql.Query(`SELECT id, root_path, linked_at FROM git_repos ORDER BY linked_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list git repos: %w", err)
	}
	defer rows.Close()
	var out []GitRepo
	for rows.Next() {
		var (
			r        GitRepo
			linkedAt string
		)
		if err := rows.Scan(&r.ID, &r.RootPath, &linkedAt); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339Nano, linkedAt)
		if err != nil {
			t, err = time.Parse(time.RFC3339, linkedAt)
			if err != nil {
				return nil, fmt.Errorf("parse linked_at: %w", err)
			}
		}
		r.LinkedAt = t
		out = append(out, r)
	}
	return out, rows.Err()
}

// FindGitRepo returns a linked repo by exact root path.
func (d *DB) FindGitRepo(root string) (GitRepo, error) {
	root = filepath.Clean(root)
	row := d.sql.QueryRow(`SELECT id, root_path, linked_at FROM git_repos WHERE root_path = ?`, root)
	var (
		r        GitRepo
		linkedAt string
	)
	if err := row.Scan(&r.ID, &r.RootPath, &linkedAt); err != nil {
		if err == sql.ErrNoRows {
			return GitRepo{}, fmt.Errorf("git repo not linked: %s", root)
		}
		return GitRepo{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, linkedAt)
	if err != nil {
		t, err = time.Parse(time.RFC3339, linkedAt)
		if err != nil {
			return GitRepo{}, fmt.Errorf("parse linked_at: %w", err)
		}
	}
	r.LinkedAt = t
	return r, nil
}
