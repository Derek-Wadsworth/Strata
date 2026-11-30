package hostserver

import (
	"database/sql"
	"strings"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/host"
	_ "modernc.org/sqlite"
)

type store struct {
	db *sql.DB
}

func openStore(path string) (*store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	s := &store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) close() error {
	return s.db.Close()
}

func (s *store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	display_name TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens (
	token TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id),
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	owner_id TEXT NOT NULL REFERENCES users(id),
	name TEXT NOT NULL,
	slug TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	default_branch TEXT NOT NULL DEFAULT 'main',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`)
	return err
}

func (s *store) createUser(username, passwordHash, displayName string) (host.User, error) {
	id, err := randomToken()
	if err != nil {
		return host.User{}, err
	}
	id = id[:16]
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.Exec(`INSERT INTO users(id, username, password_hash, display_name, created_at) VALUES (?,?,?,?,?)`,
		id, username, passwordHash, displayName, now)
	if err != nil {
		if isUnique(err) {
			return host.User{}, host.ErrAlreadyExists
		}
		return host.User{}, err
	}
	return host.User{ID: id, Username: username, DisplayName: displayName}, nil
}

func (s *store) userByUsername(username string) (host.User, string, error) {
	var u host.User
	var hash string
	err := s.db.QueryRow(`SELECT id, username, display_name, password_hash FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.DisplayName, &hash)
	if err != nil {
		return host.User{}, "", err
	}
	return u, hash, nil
}

func (s *store) createToken(userID string) (string, error) {
	tok, err := randomToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.Exec(`INSERT INTO tokens(token, user_id, created_at) VALUES (?,?,?)`, tok, userID, now)
	return tok, err
}

func (s *store) userByToken(token string) (host.User, error) {
	var u host.User
	err := s.db.QueryRow(`
		SELECT u.id, u.username, u.display_name
		FROM tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token = ?`, token).Scan(&u.ID, &u.Username, &u.DisplayName)
	if err != nil {
		return host.User{}, host.ErrUnauthorized
	}
	return u, nil
}

func (s *store) createProject(ownerID, name, slug, description string) (host.Project, error) {
	id, err := randomToken()
	if err != nil {
		return host.Project{}, err
	}
	id = id[:16]
	now := time.Now().UTC()
	_, err = s.db.Exec(`
		INSERT INTO projects(id, owner_id, name, slug, description, default_branch, created_at, updated_at)
		VALUES (?,?,?,?,?,'main',?,?)`,
		id, ownerID, name, slug, description, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if isUnique(err) {
			return host.Project{}, host.ErrAlreadyExists
		}
		return host.Project{}, err
	}
	return host.Project{
		ID:            id,
		Name:          name,
		Slug:          slug,
		Description:   description,
		DefaultBranch: "main",
		UpdatedAt:     now,
	}, nil
}

func (s *store) listProjects(ownerID string) ([]host.Project, error) {
	rows, err := s.db.Query(`
		SELECT id, name, slug, description, default_branch, updated_at
		FROM projects WHERE owner_id = ? ORDER BY updated_at DESC`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []host.Project
	for rows.Next() {
		var p host.Project
		var updated string
		if err := rows.Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.DefaultBranch, &updated); err != nil {
			return nil, err
		}
		p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *store) getProject(ownerID, idOrSlug string) (host.Project, error) {
	var p host.Project
	var updated string
	err := s.db.QueryRow(`
		SELECT id, name, slug, description, default_branch, updated_at
		FROM projects WHERE owner_id = ? AND (id = ? OR slug = ?)`,
		ownerID, idOrSlug, idOrSlug).
		Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.DefaultBranch, &updated)
	if err != nil {
		return host.Project{}, host.ErrNotFound
	}
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return p, nil
}

func isUnique(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE") || strings.Contains(msg, "unique")
}
