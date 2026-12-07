package tracker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
)

// PauseWatching suppresses automatic snapshots (for Git rewrites).
func (t *Tracker) PauseWatching() {
	t.watchPause.Add(1)
}

// ResumeWatching re-enables automatic snapshots after PauseWatching.
func (t *Tracker) ResumeWatching() {
	for {
		v := t.watchPause.Load()
		if v <= 0 {
			t.watchPause.Store(0)
			return
		}
		if t.watchPause.CompareAndSwap(v, v-1) {
			return
		}
	}
}

func (t *Tracker) watchingPaused() bool {
	return t.watchPause.Load() > 0
}

// GitAvailable reports whether the git CLI is installed.
func (t *Tracker) GitAvailable() error {
	return gitx.Available()
}

// LinkGitRepo discovers the Git root for path and records it in SQLite.
func (t *Tracker) LinkGitRepo(path string) (string, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return "", err
	}
	if _, err := t.db.UpsertGitRepo(root, time.Now()); err != nil {
		return "", err
	}
	return root, nil
}

// ListGitRepos returns linked repository roots.
func (t *Tracker) ListGitRepos() ([]db.GitRepo, error) {
	return t.db.ListGitRepos()
}

// GitStatus returns porcelain status for the repo containing path.
func (t *Tracker) GitStatus(path string) (gitx.Status, error) {
	return gitx.StatusOf(path)
}

// GitBranches lists local branches for the repo containing path.
func (t *Tracker) GitBranches(path string) ([]string, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return nil, err
	}
	return gitx.ListBranches(root)
}

// GitCheckout switches Git branch and tags tracked-file snapshots as git-checkout.
func (t *Tracker) GitCheckout(path, branch string) error {
	root, err := gitx.Root(path)
	if err != nil {
		return err
	}
	t.PauseWatching()
	defer t.ResumeWatching()
	if err := gitx.Checkout(root, branch); err != nil {
		return err
	}
	return t.tagTrackedUnderRoot(root, db.CauseGitCheckout)
}

// GitCreateBranch creates and checks out a Git branch.
func (t *Tracker) GitCreateBranch(path, branch string) error {
	root, err := gitx.Root(path)
	if err != nil {
		return err
	}
	t.PauseWatching()
	defer t.ResumeWatching()
	if err := gitx.CreateBranch(root, branch); err != nil {
		return err
	}
	return t.tagTrackedUnderRoot(root, db.CauseGitCheckout)
}

// GitCommitResult describes a commit created from the working tree.
type GitCommitResult struct {
	Root    string `json:"root"`
	OID     string `json:"oid"`
	Branch  string `json:"branch"`
	Message string `json:"message"`
	Files   int    `json:"files"`
}

// TagGitCause records snapshots for tracked files under path's repo root.
func (t *Tracker) TagGitCause(path, cause string) error {
	root, err := gitx.Root(path)
	if err != nil {
		return err
	}
	return t.tagTrackedUnderRoot(root, cause)
}

// GitCommitPaths stages the given repo-relative paths and commits them.
func (t *Tracker) GitCommitPaths(path, message string, relPaths []string) (GitCommitResult, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return GitCommitResult{}, err
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return GitCommitResult{}, fmt.Errorf("commit message required")
	}
	var toAdd []string
	seen := map[string]bool{}
	for _, p := range relPaths {
		p = filepath.ToSlash(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		toAdd = append(toAdd, p)
	}
	if len(toAdd) == 0 {
		return GitCommitResult{}, fmt.Errorf("no files selected to commit")
	}
	t.PauseWatching()
	defer t.ResumeWatching()
	if err := gitx.Add(root, toAdd...); err != nil {
		return GitCommitResult{}, err
	}
	oid, err := gitx.Commit(root, message)
	if err != nil {
		return GitCommitResult{}, err
	}
	branch, _ := gitx.CurrentBranch(root)
	return GitCommitResult{
		Root:    root,
		OID:     oid,
		Branch:  branch,
		Message: message,
		Files:   len(toAdd),
	}, nil
}

// GitCommit stages Strata-tracked dirty files under the repo and commits them.
func (t *Tracker) GitCommit(path, message string) (GitCommitResult, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return GitCommitResult{}, err
	}
	st, err := gitx.StatusOf(root)
	if err != nil {
		return GitCommitResult{}, err
	}
	tracked, err := t.trackedUnderRoot(root)
	if err != nil {
		return GitCommitResult{}, err
	}
	dirty := map[string]bool{}
	for _, f := range st.Files {
		dirty[filepath.Clean(filepath.Join(root, f.Path))] = true
		dirty[filepath.ToSlash(filepath.Join(root, f.Path))] = true
	}
	var toAdd []string
	for _, abs := range tracked {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		absClean := filepath.Clean(abs)
		if dirty[absClean] || dirty[filepath.ToSlash(absClean)] || dirty[abs] {
			toAdd = append(toAdd, rel)
			continue
		}
		// Also stage if file exists and differs from HEAD even when status missed it.
		if _, err := os.Stat(abs); err == nil {
			if _, ok := dirty[absClean]; ok {
				toAdd = append(toAdd, rel)
			}
		}
	}
	// Fallback: if status listed tracked paths with different slash forms, match by suffix.
	if len(toAdd) == 0 {
		for _, f := range st.Files {
			full := filepath.Clean(filepath.Join(root, f.Path))
			for _, abs := range tracked {
				if filepath.Clean(abs) == full {
					toAdd = append(toAdd, filepath.ToSlash(f.Path))
					break
				}
			}
		}
	}
	if len(toAdd) == 0 {
		return GitCommitResult{}, fmt.Errorf("no dirty Strata-tracked files to commit")
	}

	t.PauseWatching()
	defer t.ResumeWatching()
	if err := gitx.Add(root, toAdd...); err != nil {
		return GitCommitResult{}, err
	}
	oid, err := gitx.Commit(root, message)
	if err != nil {
		return GitCommitResult{}, err
	}
	branch, _ := gitx.CurrentBranch(root)
	return GitCommitResult{
		Root:    root,
		OID:     oid,
		Branch:  branch,
		Message: strings.TrimSpace(message),
		Files:   len(toAdd),
	}, nil
}

// metaForUserSave already clears main; enhance to attach HEAD when inside a repo.
func (t *Tracker) enrichMetaWithGit(path string, meta db.VersionMeta) db.VersionMeta {
	root, err := gitx.Root(path)
	if err != nil {
		return meta
	}
	if meta.Branch == "" {
		if br, err := gitx.CurrentBranch(root); err == nil {
			meta.Branch = br
		}
	}
	if meta.BaseCommit == "" {
		if oid, err := gitx.HeadOID(root); err == nil {
			meta.BaseCommit = oid
		}
	}
	return meta
}

func (t *Tracker) tagTrackedUnderRoot(root, cause string) error {
	files, err := t.trackedUnderRoot(root)
	if err != nil {
		return err
	}
	branch, _ := gitx.CurrentBranch(root)
	oid, _ := gitx.HeadOID(root)
	for _, abs := range files {
		if _, err := t.RecordGitSnapshot(abs, cause, branch, oid); err != nil {
			// Skip missing / oversized quietly.
			continue
		}
	}
	return nil
}

func (t *Tracker) trackedUnderRoot(root string) ([]string, error) {
	files, err := t.db.ListActiveFiles()
	if err != nil {
		return nil, err
	}
	root = filepath.Clean(root)
	var out []string
	for _, f := range files {
		p := filepath.Clean(f.Path)
		rel, err := filepath.Rel(root, p)
		if err != nil {
			continue
		}
		if strings.HasPrefix(rel, "..") {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}
