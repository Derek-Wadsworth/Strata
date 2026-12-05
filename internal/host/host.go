// Package host defines the forge/provider interface for team collaboration.
// Git handles push/pull; this layer covers identity, projects, merge requests,
// and comments — shown only in Strata, not via a project web UI.
package host

import (
	"context"
	"errors"
	"time"
)

// Sentinel errors.
var (
	ErrNotSignedIn   = errors.New("not signed in to a Strata host")
	ErrUnauthorized  = errors.New("host unauthorized")
	ErrNotFound      = errors.New("host resource not found")
	ErrNotSupported  = errors.New("host operation not supported")
	ErrAlreadyExists = errors.New("already exists")
	ErrForbidden     = errors.New("you do not have permission for this action")
	ErrMergeConflict = errors.New("merge conflict: resolve it in your branch, then try again")
	ErrMRClosed      = errors.New("merge request is not open")
	ErrConflictStale = errors.New("the branches changed since these conflicts were loaded; reload them and try again")
)

// ProviderKind identifies a host implementation.
type ProviderKind string

const (
	KindStrata ProviderKind = "strata" // Strata-owned API-only host
)

// User is the signed-in account on a host.
type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email,omitempty"`
}

// Project is a hosted repository the user can open in Strata.
type Project struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Slug          string    `json:"slug"`
	Description   string    `json:"description,omitempty"`
	CloneURL      string    `json:"cloneUrl"` // git remote URL (file://, https://, …)
	DefaultBranch string    `json:"defaultBranch"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// MergeRequest proposes merging SourceBranch into TargetBranch on the host.
type MergeRequest struct {
	Number       int       `json:"number"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	SourceBranch string    `json:"sourceBranch"`
	TargetBranch string    `json:"targetBranch"`
	State        string    `json:"state"` // open | merged | closed
	Author       string    `json:"author"`
	Mergeable    bool      `json:"mergeable"` // open MRs only: clean merge right now
	MergeCommit  string    `json:"mergeCommit"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// MRInput is the data needed to open a merge request.
type MRInput struct {
	Source      string
	Target      string
	Title       string
	Description string
}

// MergeOptions controls how a merge request is landed on the target branch.
type MergeOptions struct {
	Squash bool // one commit on the target with the merged tree; no merge commit
}

// MRComment is one comment on a merge request.
type MRComment struct {
	ID        int64     `json:"id"`
	ClientID  string    `json:"clientId"` // idempotency key for offline retries
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

// Conflict file kinds.
const (
	ConflictText  = "text"  // resolve hunk by hunk
	ConflictWhole = "whole" // resolve by keeping one side's whole file (binary, or deleted on one side)
)

// ConflictReport lists what blocks a merge request from merging cleanly.
// Source and Target are the branch heads it was computed from; send them back
// when resolving so a stale resolution is rejected.
type ConflictReport struct {
	Source string         `json:"source"`
	Target string         `json:"target"`
	Clean  bool           `json:"clean"`
	Files  []ConflictFile `json:"files"`
}

// ConflictFile is one conflicted path.
type ConflictFile struct {
	Path          string         `json:"path"`
	Kind          string         `json:"kind"`             // ConflictText or ConflictWhole
	Reason        string         `json:"reason,omitempty"` // whole files: binary | delete-vs-modify | other
	TargetHasFile bool           `json:"targetHasFile"`
	SourceHasFile bool           `json:"sourceHasFile"`
	Hunks         []ConflictHunk `json:"hunks"`
}

// ConflictHunk is one conflicting region of a text file. Each side is the
// lines that side has there, joined by newlines (empty when that side removed them).
type ConflictHunk struct {
	Index  int    `json:"index"`
	Target string `json:"target"`
	Source string `json:"source"`
}

// ResolveInput resolves every conflicted file of a merge request.
type ResolveInput struct {
	Source string           `json:"source"`
	Target string           `json:"target"`
	Files  []FileResolution `json:"files"`
}

// FileResolution resolves one file. Text files give one HunkChoice per hunk, in
// order. Whole-file conflicts give Side ("target" or "source"); a side without
// the file means the file is deleted.
type FileResolution struct {
	Path  string       `json:"path"`
	Side  string       `json:"side,omitempty"`
	Hunks []HunkChoice `json:"hunks,omitempty"`
}

// HunkChoice picks how to resolve one hunk: target, source, both, or custom (with Text).
type HunkChoice struct {
	Choice string `json:"choice"`
	Text   string `json:"text,omitempty"`
}

// Workflow run statuses.
const (
	RunQueued  = "queued"
	RunRunning = "running"
	RunPassed  = "passed"
	RunFailed  = "failed"
)

// Activity event kinds (shown in the Team feed).
const (
	ActivityPush         = "push"
	ActivityMROpened     = "mr_opened"
	ActivityMRCommented  = "mr_commented"
	ActivityMRMerged     = "mr_merged"
	ActivityCheckPassed  = "check_passed"
	ActivityCheckFailed  = "check_failed"
)

// ActivityEvent is one row in the project activity feed.
type ActivityEvent struct {
	ID        int64     `json:"id"`
	Project   string    `json:"project"` // slug
	Kind      string    `json:"kind"`
	Actor     string    `json:"actor"`
	Summary   string    `json:"summary"`
	Ref       string    `json:"ref,omitempty"`       // branch, !N, run id, …
	CommitSHA string    `json:"commitSha,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// WorkflowRun is one execution of a .strata/workflows file on a commit.
type WorkflowRun struct {
	ID         int64     `json:"id"`
	Workflow   string    `json:"workflow"`
	Event      string    `json:"event"` // push | merge_request
	Ref        string    `json:"ref"`   // branch name
	CommitSHA  string    `json:"commitSha"`
	Status     string    `json:"status"` // queued | running | passed | failed
	Required   bool      `json:"required"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// ErrChecksFailed means a required workflow has not passed on the source commit.
var ErrChecksFailed = errors.New("required checks have not passed on this commit")

// Credentials are used to sign in (password or token).
type Credentials struct {
	Username string
	Password string
	Token    string // if set, skip password login and use directly
}

// Provider is one collaboration host. Implementations must not require a
// browser to view projects — Strata is the client.
type Provider interface {
	Kind() ProviderKind
	BaseURL() string

	// Identity and sessions.
	SignIn(ctx context.Context, creds Credentials) (token string, user User, err error)
	WhoAmI(ctx context.Context, token string) (User, error)

	// Projects and membership.
	ListProjects(ctx context.Context, token string) ([]Project, error)
	CreateProject(ctx context.Context, token string, name, description string) (Project, error)
	GetProject(ctx context.Context, token, idOrSlug string) (Project, error)
	AddMember(ctx context.Context, token, project, username string) error

	// Merge requests and comments.
	ListMergeRequests(ctx context.Context, token, project string) ([]MergeRequest, error)
	CreateMergeRequest(ctx context.Context, token, project string, in MRInput) (MergeRequest, error)
	GetMergeRequest(ctx context.Context, token, project string, number int) (MergeRequest, error)
	MergeRequestDiff(ctx context.Context, token, project string, number int) (string, error)
	MergeMergeRequest(ctx context.Context, token, project string, number int, opts MergeOptions) (MergeRequest, error)
	MergeRequestConflicts(ctx context.Context, token, project string, number int) (ConflictReport, error)
	ResolveMergeRequest(ctx context.Context, token, project string, number int, in ResolveInput) (MergeRequest, error)
	ListMRComments(ctx context.Context, token, project string, number int) ([]MRComment, error)
	AddMRComment(ctx context.Context, token, project string, number int, clientID, body string) (MRComment, error)

	// Workflow runs (Strata-owned actions / CI).
	ListWorkflowRuns(ctx context.Context, token, project string, commitSHA string) ([]WorkflowRun, error)
	GetWorkflowRun(ctx context.Context, token, project string, id int64) (WorkflowRun, error)
	WorkflowRunLog(ctx context.Context, token, project string, id int64) (string, error)
	RerunWorkflow(ctx context.Context, token, project string, id int64) (WorkflowRun, error)

	// Activity feed across the caller's projects (project filter optional).
	ListActivity(ctx context.Context, token, project string, limit int) ([]ActivityEvent, error)
}

// Session is a signed-in connection to a Provider.
type Session struct {
	Kind    ProviderKind `json:"kind"`
	BaseURL string       `json:"baseUrl"`
	Token   string       `json:"-"` // never serialize to logs/files
	User    User         `json:"user"`
}
