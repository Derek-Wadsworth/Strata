package hostserver

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Merges run against bare repositories with no working tree, using plumbing
// commands. merge-tree --write-tree needs git 2.38 or newer.

// gitResult is the outcome of one git invocation.
type gitResult struct {
	stdout string
	stderr string
	code   int
}

// runGit executes git in dir. A non-zero exit is returned in gitResult.code,
// not as an error; err is set only when git could not be started.
func runGit(dir string, args ...string) (gitResult, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := gitResult{stdout: strings.TrimSpace(out.String()), stderr: strings.TrimSpace(errBuf.String())}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.code = ee.ExitCode()
			return res, nil
		}
		return res, err
	}
	return res, nil
}

// mustGit runs git and turns a non-zero exit into an error.
func mustGit(dir string, args ...string) (string, error) {
	res, err := runGit(dir, args...)
	if err != nil {
		return "", err
	}
	if res.code != 0 {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), res.stderr)
	}
	return res.stdout, nil
}

// branchSHA returns the commit a branch points at, or "" if it does not exist.
func branchSHA(repo, branch string) (string, error) {
	res, err := runGit(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	if res.code != 0 {
		return "", nil
	}
	return res.stdout, nil
}

// isAncestor reports whether a is an ancestor of (or equal to) b.
func isAncestor(repo, a, b string) (bool, error) {
	res, err := runGit(repo, "merge-base", "--is-ancestor", a, b)
	if err != nil {
		return false, err
	}
	switch res.code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("merge-base --is-ancestor: %s", res.stderr)
	}
}

// mergeBase returns a best common ancestor of a and b.
func mergeBase(repo, a, b string) (string, error) {
	res, err := runGit(repo, "merge-base", a, b)
	if err != nil {
		return "", err
	}
	if res.code != 0 {
		return "", errNoCommonHistory
	}
	return res.stdout, nil
}

var errNoCommonHistory = errors.New("branches share no common history")

// mergeTree attempts a three-way merge of source into target in memory.
// It returns the resulting tree and whether the merge was clean.
func mergeTree(repo, target, source string) (tree string, clean bool, err error) {
	res, err := runGit(repo, "merge-tree", "--write-tree", target, source)
	if err != nil {
		return "", false, err
	}
	switch res.code {
	case 0:
		return firstLine(res.stdout), true, nil
	case 1:
		return firstLine(res.stdout), false, nil
	default:
		return "", false, fmt.Errorf("merge-tree: %s", res.stderr)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line)
}

// commitTree creates a merge commit with two parents.
func commitTree(repo, tree, parentA, parentB, message string) (string, error) {
	return mustGit(repo,
		"-c", "user.name=Strata Host",
		"-c", "user.email=host@strata.local",
		"commit-tree", tree,
		"-p", parentA,
		"-p", parentB,
		"-m", message,
	)
}

// updateBranch moves a branch from oldSHA to newSHA, failing if it moved meanwhile.
func updateBranch(repo, branch, newSHA, oldSHA string) error {
	_, err := mustGit(repo, "update-ref", "refs/heads/"+branch, newSHA, oldSHA)
	return err
}

// diffRange returns a unified diff for a git revision range.
func diffRange(repo, rangeSpec string) (string, error) {
	return mustGit(repo, "diff", "--no-color", "--no-ext-diff", rangeSpec)
}
