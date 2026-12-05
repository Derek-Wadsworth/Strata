package hostserver

import (
	"database/sql"
	"errors"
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
	// The runner and HTTP handlers share this DB; wait briefly on lock contention
	// instead of failing auth lookups as unauthorized.
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;`); err != nil {
		_ = db.Close()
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
CREATE TABLE IF NOT EXISTS project_members (
	project_id TEXT NOT NULL REFERENCES projects(id),
	user_id TEXT NOT NULL REFERENCES users(id),
	role TEXT NOT NULL DEFAULT 'member',
	PRIMARY KEY (project_id, user_id)
);
CREATE TABLE IF NOT EXISTS merge_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL REFERENCES projects(id),
	number INTEGER NOT NULL,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	source_branch TEXT NOT NULL,
	target_branch TEXT NOT NULL,
	author_id TEXT NOT NULL REFERENCES users(id),
	state TEXT NOT NULL DEFAULT 'open',
	merge_commit TEXT NOT NULL DEFAULT '',
	base_sha TEXT NOT NULL DEFAULT '',
	head_sha TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (project_id, number)
);
CREATE TABLE IF NOT EXISTS mr_comments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	mr_id INTEGER NOT NULL REFERENCES merge_requests(id),
	author_id TEXT NOT NULL REFERENCES users(id),
	client_id TEXT UNIQUE,
	body TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS workflow_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL REFERENCES projects(id),
	workflow TEXT NOT NULL,
	event TEXT NOT NULL,
	ref_name TEXT NOT NULL,
	commit_sha TEXT NOT NULL,
	status TEXT NOT NULL,
	required INTEGER NOT NULL DEFAULT 0,
	log TEXT NOT NULL DEFAULT '',
	started_at TEXT,
	finished_at TEXT,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_project ON workflow_runs(project_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_runs_commit ON workflow_runs(project_id, commit_sha, workflow);
CREATE TABLE IF NOT EXISTS activity_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL REFERENCES projects(id),
	kind TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL,
	ref TEXT NOT NULL DEFAULT '',
	commit_sha TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_activity_project ON activity_events(project_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_activity_created ON activity_events(id DESC);
`)
	if err != nil {
		return err
	}
	// Owners are always members; backfill for projects created before membership existed.
	_, err = s.db.Exec(`
INSERT OR IGNORE INTO project_members(project_id, user_id, role)
SELECT id, owner_id, 'owner' FROM projects`)
	return err
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ---- users and sessions ----

func (s *store) createUser(id, username, passwordHash, displayName string) (host.User, error) {
	_, err := s.db.Exec(`INSERT INTO users(id, username, password_hash, display_name, created_at) VALUES (?,?,?,?,?)`,
		id, username, passwordHash, displayName, now())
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

func (s *store) userIDByUsername(username string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", host.ErrNotFound
	}
	return id, err
}

func (s *store) createToken(token, userID string) error {
	_, err := s.db.Exec(`INSERT INTO tokens(token, user_id, created_at) VALUES (?,?,?)`, token, userID, now())
	return err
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

// ---- projects and membership ----

func (s *store) createProject(id, ownerID, name, slug, description string) (host.Project, error) {
	ts := now()
	tx, err := s.db.Begin()
	if err != nil {
		return host.Project{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO projects(id, owner_id, name, slug, description, default_branch, created_at, updated_at)
		VALUES (?,?,?,?,?,'main',?,?)`, id, ownerID, name, slug, description, ts, ts); err != nil {
		if isUnique(err) {
			return host.Project{}, host.ErrAlreadyExists
		}
		return host.Project{}, err
	}
	if _, err := tx.Exec(`INSERT INTO project_members(project_id, user_id, role) VALUES (?,?, 'owner')`, id, ownerID); err != nil {
		return host.Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return host.Project{}, err
	}
	return host.Project{
		ID:            id,
		Name:          name,
		Slug:          slug,
		Description:   description,
		DefaultBranch: "main",
		UpdatedAt:     parseTime(ts),
	}, nil
}

// projectBy finds a project by id or slug without checking membership.
func (s *store) projectBy(idOrSlug string) (host.Project, error) {
	var p host.Project
	var updated string
	err := s.db.QueryRow(`
		SELECT id, name, slug, description, default_branch, updated_at
		FROM projects WHERE id = ? OR slug = ?`, idOrSlug, idOrSlug).
		Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.DefaultBranch, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return host.Project{}, host.ErrNotFound
	}
	if err != nil {
		return host.Project{}, err
	}
	p.UpdatedAt = parseTime(updated)
	return p, nil
}

// memberRole returns "owner", "member", or "" when userID is not a member.
func (s *store) memberRole(projectID, userID string) (string, error) {
	var role string
	err := s.db.QueryRow(`SELECT role FROM project_members WHERE project_id = ? AND user_id = ?`,
		projectID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

func (s *store) addMember(projectID, userID string) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO project_members(project_id, user_id, role) VALUES (?,?, 'member')`,
		projectID, userID)
	return err
}

func (s *store) listProjects(userID string) ([]host.Project, error) {
	rows, err := s.db.Query(`
		SELECT p.id, p.name, p.slug, p.description, p.default_branch, p.updated_at
		FROM projects p
		JOIN project_members m ON m.project_id = p.id
		WHERE m.user_id = ?
		ORDER BY p.updated_at DESC`, userID)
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
		p.UpdatedAt = parseTime(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- merge requests ----

// mrRecord is a merge request plus the internal fields the server needs.
type mrRecord struct {
	id      int64
	mr      host.MergeRequest
	baseSHA string
	headSHA string
}

const mrColumns = `mr.id, mr.number, mr.title, mr.description, mr.source_branch, mr.target_branch,
	mr.state, u.username, mr.merge_commit, mr.base_sha, mr.head_sha, mr.created_at, mr.updated_at`

func scanMR(scan func(dest ...any) error) (mrRecord, error) {
	var r mrRecord
	var created, updated string
	err := scan(&r.id, &r.mr.Number, &r.mr.Title, &r.mr.Description, &r.mr.SourceBranch, &r.mr.TargetBranch,
		&r.mr.State, &r.mr.Author, &r.mr.MergeCommit, &r.baseSHA, &r.headSHA, &created, &updated)
	if err != nil {
		return mrRecord{}, err
	}
	r.mr.CreatedAt = parseTime(created)
	r.mr.UpdatedAt = parseTime(updated)
	return r, nil
}

func (s *store) createMR(projectID, authorID string, in host.MRInput) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var number int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(number), 0) + 1 FROM merge_requests WHERE project_id = ?`,
		projectID).Scan(&number); err != nil {
		return 0, err
	}
	ts := now()
	if _, err := tx.Exec(`
		INSERT INTO merge_requests(project_id, number, title, description, source_branch, target_branch,
			author_id, state, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?, 'open', ?, ?)`,
		projectID, number, in.Title, in.Description, in.Source, in.Target, authorID, ts, ts); err != nil {
		return 0, err
	}
	return number, tx.Commit()
}

func (s *store) listMRs(projectID string) ([]mrRecord, error) {
	rows, err := s.db.Query(`
		SELECT `+mrColumns+`
		FROM merge_requests mr JOIN users u ON u.id = mr.author_id
		WHERE mr.project_id = ? ORDER BY mr.number DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mrRecord
	for rows.Next() {
		r, err := scanMR(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) getMR(projectID string, number int) (mrRecord, error) {
	row := s.db.QueryRow(`
		SELECT `+mrColumns+`
		FROM merge_requests mr JOIN users u ON u.id = mr.author_id
		WHERE mr.project_id = ? AND mr.number = ?`, projectID, number)
	r, err := scanMR(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return mrRecord{}, host.ErrNotFound
	}
	return r, err
}

func (s *store) markMerged(id int64, mergeCommit, baseSHA, headSHA string) error {
	_, err := s.db.Exec(`
		UPDATE merge_requests
		SET state = 'merged', merge_commit = ?, base_sha = ?, head_sha = ?, updated_at = ?
		WHERE id = ?`, mergeCommit, baseSHA, headSHA, now(), id)
	return err
}

// ---- comments ----

// addComment stores a comment. A repeated clientID returns the original comment
// with created=false so callers can skip duplicate activity events.
func (s *store) addComment(mrID int64, authorID, clientID, body string) (host.MRComment, bool, error) {
	if clientID != "" {
		existing, err := s.commentByClientID(clientID)
		if err == nil {
			return existing, false, nil
		}
		if !errors.Is(err, host.ErrNotFound) {
			return host.MRComment{}, false, err
		}
	}
	ts := now()
	var cid any
	if clientID != "" {
		cid = clientID
	}
	res, err := s.db.Exec(`
		INSERT INTO mr_comments(mr_id, author_id, client_id, body, created_at) VALUES (?,?,?,?,?)`,
		mrID, authorID, cid, body, ts)
	if err != nil {
		return host.MRComment{}, false, err
	}
	id, _ := res.LastInsertId()
	var username string
	if err := s.db.QueryRow(`SELECT username FROM users WHERE id = ?`, authorID).Scan(&username); err != nil {
		return host.MRComment{}, false, err
	}
	return host.MRComment{
		ID:        id,
		ClientID:  clientID,
		Author:    username,
		Body:      body,
		CreatedAt: parseTime(ts),
	}, true, nil
}

func (s *store) commentByClientID(clientID string) (host.MRComment, error) {
	var c host.MRComment
	var created, clientCol string
	err := s.db.QueryRow(`
		SELECT c.id, COALESCE(c.client_id, ''), u.username, c.body, c.created_at
		FROM mr_comments c JOIN users u ON u.id = c.author_id
		WHERE c.client_id = ?`, clientID).Scan(&c.ID, &clientCol, &c.Author, &c.Body, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return host.MRComment{}, host.ErrNotFound
	}
	if err != nil {
		return host.MRComment{}, err
	}
	c.ClientID = clientCol
	c.CreatedAt = parseTime(created)
	return c, nil
}

func (s *store) listComments(mrID int64) ([]host.MRComment, error) {
	rows, err := s.db.Query(`
		SELECT c.id, COALESCE(c.client_id, ''), u.username, c.body, c.created_at
		FROM mr_comments c JOIN users u ON u.id = c.author_id
		WHERE c.mr_id = ? ORDER BY c.id ASC`, mrID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []host.MRComment
	for rows.Next() {
		var c host.MRComment
		var created string
		if err := rows.Scan(&c.ID, &c.ClientID, &c.Author, &c.Body, &created); err != nil {
			return nil, err
		}
		c.CreatedAt = parseTime(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- workflow runs ----

func (s *store) createRun(projectID, workflow, event, ref, commit string, required bool) (host.WorkflowRun, error) {
	ts := now()
	req := 0
	if required {
		req = 1
	}
	res, err := s.db.Exec(`
		INSERT INTO workflow_runs(project_id, workflow, event, ref_name, commit_sha, status, required, created_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		projectID, workflow, event, ref, commit, host.RunQueued, req, ts)
	if err != nil {
		return host.WorkflowRun{}, err
	}
	id, _ := res.LastInsertId()
	return host.WorkflowRun{
		ID: id, Workflow: workflow, Event: event, Ref: ref, CommitSHA: commit,
		Status: host.RunQueued, Required: required, CreatedAt: parseTime(ts),
	}, nil
}

func scanRun(scan func(dest ...any) error) (host.WorkflowRun, error) {
	var r host.WorkflowRun
	var req int
	var started, finished, created sql.NullString
	err := scan(&r.ID, &r.Workflow, &r.Event, &r.Ref, &r.CommitSHA, &r.Status, &req,
		&started, &finished, &created)
	if err != nil {
		return host.WorkflowRun{}, err
	}
	r.Required = req != 0
	if started.Valid {
		r.StartedAt = parseTime(started.String)
	}
	if finished.Valid {
		r.FinishedAt = parseTime(finished.String)
	}
	if created.Valid {
		r.CreatedAt = parseTime(created.String)
	}
	return r, nil
}

const runColumns = `id, workflow, event, ref_name, commit_sha, status, required, started_at, finished_at, created_at`

func (s *store) listRuns(projectID, commitSHA string, limit int) ([]host.WorkflowRun, error) {
	if limit <= 0 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if commitSHA != "" {
		rows, err = s.db.Query(`
			SELECT `+runColumns+` FROM workflow_runs
			WHERE project_id = ? AND commit_sha = ?
			ORDER BY id DESC LIMIT ?`, projectID, commitSHA, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT `+runColumns+` FROM workflow_runs
			WHERE project_id = ?
			ORDER BY id DESC LIMIT ?`, projectID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []host.WorkflowRun
	for rows.Next() {
		r, err := scanRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) getRun(projectID string, id int64) (host.WorkflowRun, error) {
	row := s.db.QueryRow(`SELECT `+runColumns+` FROM workflow_runs WHERE project_id = ? AND id = ?`, projectID, id)
	r, err := scanRun(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return host.WorkflowRun{}, host.ErrNotFound
	}
	return r, err
}

func (s *store) getRunLog(projectID string, id int64) (string, error) {
	var log string
	err := s.db.QueryRow(`SELECT log FROM workflow_runs WHERE project_id = ? AND id = ?`, projectID, id).Scan(&log)
	if errors.Is(err, sql.ErrNoRows) {
		return "", host.ErrNotFound
	}
	return log, err
}

func (s *store) markRunRunning(id int64) error {
	_, err := s.db.Exec(`UPDATE workflow_runs SET status = ?, started_at = ?, log = '' WHERE id = ?`,
		host.RunRunning, now(), id)
	return err
}

func (s *store) appendRunLog(id int64, chunk string) error {
	_, err := s.db.Exec(`UPDATE workflow_runs SET log = log || ? WHERE id = ?`, chunk, id)
	return err
}

func (s *store) finishRun(id int64, status, finalChunk string) error {
	_, err := s.db.Exec(`UPDATE workflow_runs SET status = ?, log = log || ?, finished_at = ? WHERE id = ?`,
		status, finalChunk, now(), id)
	return err
}

// latestRequiredRuns returns the newest run per required workflow name on a commit.
func (s *store) latestRequiredRuns(projectID, commitSHA string) (map[string]host.WorkflowRun, error) {
	rows, err := s.db.Query(`
		SELECT `+runColumns+` FROM workflow_runs
		WHERE project_id = ? AND commit_sha = ? AND required = 1
		ORDER BY id DESC`, projectID, commitSHA)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]host.WorkflowRun{}
	for rows.Next() {
		r, err := scanRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		if _, seen := out[r.Workflow]; !seen {
			out[r.Workflow] = r
		}
	}
	return out, rows.Err()
}

// addActivity appends one feed event for a project.
func (s *store) addActivity(projectID, kind, actor, summary, ref, commitSHA string) error {
	_, err := s.db.Exec(`
		INSERT INTO activity_events(project_id, kind, actor, summary, ref, commit_sha, created_at)
		VALUES (?,?,?,?,?,?,?)`,
		projectID, kind, actor, summary, ref, commitSHA, now())
	return err
}

// listActivity returns recent events. projectID empty = all projects in projectIDs.
func (s *store) listActivity(projectIDs []string, limit int) ([]host.ActivityEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if len(projectIDs) == 0 {
		return []host.ActivityEvent{}, nil
	}
	placeholders := make([]string, len(projectIDs))
	args := make([]any, 0, len(projectIDs)+1)
	for i, id := range projectIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, limit)
	q := `
		SELECT a.id, p.slug, a.kind, a.actor, a.summary, a.ref, a.commit_sha, a.created_at
		FROM activity_events a
		JOIN projects p ON p.id = a.project_id
		WHERE a.project_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY a.id DESC
		LIMIT ?`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []host.ActivityEvent
	for rows.Next() {
		var e host.ActivityEvent
		var created string
		if err := rows.Scan(&e.ID, &e.Project, &e.Kind, &e.Actor, &e.Summary, &e.Ref, &e.CommitSHA, &created); err != nil {
			return nil, err
		}
		e.CreatedAt = parseTime(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

// memberProjectIDs returns every project the user belongs to.
func (s *store) memberProjectIDs(userID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT project_id FROM project_members WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// listQueuedRunIDs returns queued run ids oldest-first.
func (s *store) listQueuedRunIDs() ([]int64, error) {
	rows, err := s.db.Query(`SELECT id FROM workflow_runs WHERE status = ? ORDER BY id ASC`, host.RunQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *store) runByID(id int64) (projectID string, run host.WorkflowRun, err error) {
	var req int
	var started, finished, created sql.NullString
	err = s.db.QueryRow(`
		SELECT project_id, `+runColumns+` FROM workflow_runs WHERE id = ?`, id).
		Scan(&projectID, &run.ID, &run.Workflow, &run.Event, &run.Ref, &run.CommitSHA, &run.Status, &req,
			&started, &finished, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return "", host.WorkflowRun{}, host.ErrNotFound
	}
	if err != nil {
		return "", host.WorkflowRun{}, err
	}
	run.Required = req != 0
	if started.Valid {
		run.StartedAt = parseTime(started.String)
	}
	if finished.Valid {
		run.FinishedAt = parseTime(finished.String)
	}
	if created.Valid {
		run.CreatedAt = parseTime(created.String)
	}
	return projectID, run, nil
}

func isUnique(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE") || strings.Contains(msg, "unique")
}
