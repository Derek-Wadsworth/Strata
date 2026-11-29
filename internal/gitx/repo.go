package gitx

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Root returns the absolute toplevel of the Git repo containing path.
func Root(path string) (string, error) {
	return Default.Root(path)
}

// Root returns the absolute toplevel for path.
func (r *Runner) Root(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// Prefer starting from the directory.
	dir := abs
	if fi, err := lookStat(abs); err == nil && !fi.IsDir() {
		dir = filepath.Dir(abs)
	}
	out, err := r.Run(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(strings.ToLower(out+err.Error()), "not a git repository") {
			return "", ErrNotRepo
		}
		return "", err
	}
	root := filepath.Clean(out)
	return root, nil
}

// HeadOID returns the current HEAD commit hash (empty if no commits).
func HeadOID(dir string) (string, error) {
	return Default.HeadOID(dir)
}

func (r *Runner) HeadOID(dir string) (string, error) {
	out, err := r.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		if strings.Contains(out, "unknown revision") || strings.Contains(out, "needed a single revision") {
			return "", nil
		}
		return "", err
	}
	return out, nil
}

// CurrentBranch returns the current branch name, or empty when detached.
func CurrentBranch(dir string) (string, error) {
	return Default.CurrentBranch(dir)
}

func (r *Runner) CurrentBranch(dir string) (string, error) {
	out, err := r.Run(dir, "branch", "--show-current")
	if err != nil {
		return "", err
	}
	return out, nil
}

// ListBranches returns local branch names.
func ListBranches(dir string) ([]string, error) {
	return Default.ListBranches(dir)
}

func (r *Runner) ListBranches(dir string) ([]string, error) {
	out, err := r.Run(dir, "branch", "--format=%(refname:short)")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	lines := strings.Split(out, "\n")
	var branches []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			branches = append(branches, line)
		}
	}
	return branches, nil
}

// Checkout switches branches (or commits). Does not create.
func Checkout(dir, name string) error {
	return Default.Checkout(dir, name)
}

func (r *Runner) Checkout(dir, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("branch name required")
	}
	_, err := r.Run(dir, "checkout", name)
	return err
}

// CreateBranch creates and checks out a new branch from the current HEAD.
func CreateBranch(dir, name string) error {
	return Default.CreateBranch(dir, name)
}

func (r *Runner) CreateBranch(dir, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("branch name required")
	}
	_, err := r.Run(dir, "checkout", "-b", name)
	return err
}

// Init creates a new repository at dir.
func Init(dir string) error {
	return Default.Init(dir)
}

func (r *Runner) Init(dir string) error {
	_, err := r.Run(dir, "init")
	return err
}

// Clone clones url into dir.
func Clone(url, dir string) error {
	return Default.Clone(url, dir)
}

func (r *Runner) Clone(url, dir string) error {
	_, err := r.Run("", "clone", url, dir)
	return err
}

// Add stages paths (relative to dir or absolute).
func Add(dir string, paths ...string) error {
	return Default.Add(dir, paths...)
}

func (r *Runner) Add(dir string, paths ...string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no paths to add")
	}
	args := append([]string{"add", "--"}, paths...)
	_, err := r.Run(dir, args...)
	return err
}

// Commit creates a commit with message. Requires staged changes.
func Commit(dir, message string) (string, error) {
	return Default.Commit(dir, message)
}

func (r *Runner) Commit(dir, message string) (string, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return "", fmt.Errorf("commit message required")
	}
	if _, err := r.Run(dir, "commit", "-m", message); err != nil {
		return "", err
	}
	return r.HeadOID(dir)
}

// LogGraph returns a short graph log for display.
func LogGraph(dir string, n int) (string, error) {
	return Default.LogGraph(dir, n)
}

func (r *Runner) LogGraph(dir string, n int) (string, error) {
	if n <= 0 {
		n = 20
	}
	return r.Run(dir, "log", "--graph", "--oneline", "--decorate", fmt.Sprintf("-n%d", n), "--all")
}
