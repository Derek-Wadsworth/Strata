package gitx

import (
	"fmt"
	"strconv"
	"strings"
)

// Fetch updates remote-tracking refs without touching the working tree.
func Fetch(dir string) error {
	return Default.Fetch(dir)
}

func (r *Runner) Fetch(dir string) error {
	_, err := r.Run(dir, "fetch", "--prune", "--quiet")
	return err
}

// PushStrategy is how push behaves (future: force-with-lease, etc.).
type PushStrategy string

const (
	PushDefault PushStrategy = ""
)

// Push sends the current branch to its upstream (or origin/<branch>).
func Push(dir string) error {
	return Default.Push(dir)
}

func (r *Runner) Push(dir string) error {
	branch, err := r.CurrentBranch(dir)
	if err != nil {
		return err
	}
	if branch == "" {
		return fmt.Errorf("detached HEAD: cannot push")
	}
	// Prefer configured upstream; fall back to origin/<branch>.
	if _, err := r.Run(dir, "push", "-u", "origin", "HEAD"); err != nil {
		return err
	}
	return nil
}

// PullMode chooses merge or rebase when integrating remote commits.
type PullMode string

const (
	PullMerge  PullMode = "merge"
	PullRebase PullMode = "rebase"
)

// Pull integrates upstream into the current branch.
func Pull(dir string, mode PullMode) error {
	return Default.Pull(dir, mode)
}

func (r *Runner) Pull(dir string, mode PullMode) error {
	args := []string{"pull", "--ff"}
	switch mode {
	case PullRebase:
		args = []string{"pull", "--rebase", "--ff"}
	case PullMerge, "":
		args = []string{"pull", "--no-rebase", "--ff"}
	default:
		return fmt.Errorf("unknown pull mode %q", mode)
	}
	_, err := r.Run(dir, args...)
	return err
}

// AheadBehind counts commits left/right of local...upstream.
// Uses the current branch's upstream when set, else origin/<branch>.
func AheadBehind(dir string) (ahead, behind int, err error) {
	return Default.AheadBehind(dir)
}

func (r *Runner) AheadBehind(dir string) (ahead, behind int, err error) {
	branch, err := r.CurrentBranch(dir)
	if err != nil {
		return 0, 0, err
	}
	if branch == "" {
		return 0, 0, nil
	}
	upstream := ""
	if out, err := r.Run(dir, "rev-parse", "--abbrev-ref", "@{upstream}"); err == nil && out != "" {
		upstream = out
	} else {
		upstream = "origin/" + branch
		// Ensure the ref exists.
		if _, err := r.Run(dir, "rev-parse", "--verify", upstream); err != nil {
			return 0, 0, nil
		}
	}
	out, err := r.Run(dir, "rev-list", "--left-right", "--count", branch+"..."+upstream)
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(out)
	if len(fields) < 2 {
		return 0, 0, fmt.Errorf("unexpected rev-list output %q", out)
	}
	ahead, _ = strconv.Atoi(fields[0])
	behind, _ = strconv.Atoi(fields[1])
	return ahead, behind, nil
}
