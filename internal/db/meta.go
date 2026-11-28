package db

import "strings"

// Snapshot cause values for versions.cause.
const (
	CauseSave        = "save"
	CauseRestore     = "restore"
	CauseGitCheckout = "git-checkout"
	CauseGitPull     = "git-pull"
	CauseGitMerge    = "git-merge"
)

// VersionMeta is optional Git / provenance metadata for a snapshot.
// Branch and BaseCommit stay empty for files outside a Git repository.
type VersionMeta struct {
	Branch     string // Git branch name when known
	BaseCommit string // Git HEAD commit when the snapshot was taken
	Cause      string // save | restore | git-checkout | git-pull | git-merge
}

// Normalize fills defaults for insert.
func (m VersionMeta) Normalize() VersionMeta {
	if m.Cause == "" {
		m.Cause = CauseSave
	}
	m.Branch = strings.TrimSpace(m.Branch)
	m.BaseCommit = strings.TrimSpace(m.BaseCommit)
	return m
}

// IsGitCause reports whether the snapshot was produced by a Git operation.
func IsGitCause(cause string) bool {
	return strings.HasPrefix(cause, "git-")
}
