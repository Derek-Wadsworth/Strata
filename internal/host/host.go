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

// MRComment is one comment on a merge request.
type MRComment struct {
	ID        int64     `json:"id"`
	ClientID  string    `json:"clientId"` // idempotency key for offline retries
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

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
	MergeMergeRequest(ctx context.Context, token, project string, number int) (MergeRequest, error)
	ListMRComments(ctx context.Context, token, project string, number int) ([]MRComment, error)
	AddMRComment(ctx context.Context, token, project string, number int, clientID, body string) (MRComment, error)
}

// Session is a signed-in connection to a Provider.
type Session struct {
	Kind    ProviderKind `json:"kind"`
	BaseURL string       `json:"baseUrl"`
	Token   string       `json:"-"` // never serialize to logs/files
	User    User         `json:"user"`
}
