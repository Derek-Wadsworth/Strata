// Package host defines the forge/provider interface for team collaboration.
// Git handles push/pull; this layer covers identity, projects, and (later)
// merge requests, comments, pipelines, and members — shown only in Strata,
// not via a project web UI.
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
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description,omitempty"`
	CloneURL    string    `json:"cloneUrl"` // git remote URL (file://, https://, …)
	DefaultBranch string  `json:"defaultBranch"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Credentials are used to sign in (password or token).
type Credentials struct {
	Username string
	Password string // or personal access token when Username is empty / "token"
	Token    string // if set, skip password login and use directly
}

// Provider is one collaboration host. Implementations must not require a
// browser to view projects — Strata is the client.
type Provider interface {
	Kind() ProviderKind
	BaseURL() string

	// SignIn authenticates and returns a bearer token plus user.
	SignIn(ctx context.Context, creds Credentials) (token string, user User, err error)
	// WhoAmI validates the current token.
	WhoAmI(ctx context.Context, token string) (User, error)
	// ListProjects returns projects visible to the token holder.
	ListProjects(ctx context.Context, token string) ([]Project, error)
	// CreateProject creates a new empty project (bare Git repo on the host).
	CreateProject(ctx context.Context, token string, name, description string) (Project, error)
	// GetProject returns one project by id or slug.
	GetProject(ctx context.Context, token, idOrSlug string) (Project, error)
}

// Session is a signed-in connection to a Provider.
type Session struct {
	Kind    ProviderKind `json:"kind"`
	BaseURL string       `json:"baseUrl"`
	Token   string       `json:"-"` // never serialize to logs/files
	User    User         `json:"user"`
}
