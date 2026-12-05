package hostserver

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// gitRaw is the outcome of one git invocation with untrimmed output.
type gitRaw struct {
	stdout []byte
	stderr string
	code   int
}

// execGit executes git in dir with extra environment variables and optional
// stdin. Output is not trimmed, so blob contents are returned byte for byte.
// A non-zero exit is reported in gitRaw.code, not as an error; err is set only
// when git could not be started.
func execGit(dir string, env []string, stdin []byte, args ...string) (gitRaw, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := gitRaw{stdout: out.Bytes(), stderr: strings.TrimSpace(errBuf.String())}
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

// mustExec runs execGit and turns a non-zero exit into an error.
func mustExec(dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	res, err := execGit(dir, env, stdin, args...)
	if err != nil {
		return nil, err
	}
	if res.code != 0 {
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), res.stderr)
	}
	return res.stdout, nil
}

// runGit executes git in dir. A non-zero exit is returned in gitResult.code,
// not as an error; err is set only when git could not be started.
func runGit(dir string, args ...string) (gitResult, error) {
	raw, err := execGit(dir, nil, nil, args...)
	return gitResult{
		stdout: strings.TrimSpace(string(raw.stdout)),
		stderr: raw.stderr,
		code:   raw.code,
	}, err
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
	return commitTreeParents(repo, tree, message, parentA, parentB)
}

// commitTreeOne creates a single-parent commit (used for squash merges).
func commitTreeOne(repo, tree, parent, message string) (string, error) {
	return commitTreeParents(repo, tree, message, parent)
}

func commitTreeParents(repo, tree, message string, parents ...string) (string, error) {
	args := []string{
		"-c", "user.name=Strata Host",
		"-c", "user.email=host@strata.local",
		"commit-tree", tree,
	}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	args = append(args, "-m", message)
	return mustGit(repo, args...)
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

// mergeTreeConflicts merges source into target in memory. It returns the merged
// tree and the paths that conflict (none when the merge is clean). In the merged
// tree, text conflicts contain conflict markers.
func mergeTreeConflicts(repo, target, source string) (tree string, paths []string, err error) {
	res, err := execGit(repo, nil, nil, "merge-tree", "--write-tree", "--name-only", "-z", target, source)
	if err != nil {
		return "", nil, err
	}
	if res.code != 0 && res.code != 1 {
		return "", nil, fmt.Errorf("merge-tree: %s", res.stderr)
	}
	// With -z the output is NUL-separated: the tree, each conflicted path, then
	// an empty entry before the informational messages.
	parts := strings.Split(string(res.stdout), "\x00")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return "", nil, fmt.Errorf("merge-tree: unexpected output")
	}
	tree = strings.TrimSpace(parts[0])
	for _, p := range parts[1:] {
		if p == "" {
			break
		}
		paths = append(paths, p)
	}
	return tree, paths, nil
}

// treeEntry is a file's mode and blob in a tree.
type treeEntry struct {
	mode string
	sha  string
}

// lookupPath finds a file in a commit or tree. ok is false when the path is absent.
func lookupPath(repo, treeish, path string) (entry treeEntry, ok bool, err error) {
	out, err := mustExec(repo, nil, nil, "ls-tree", "-z", treeish, "--", path)
	if err != nil {
		return treeEntry{}, false, err
	}
	record, _, _ := strings.Cut(string(out), "\x00")
	if record == "" {
		return treeEntry{}, false, nil
	}
	meta, _, _ := strings.Cut(record, "\t")
	fields := strings.Fields(meta) // mode type sha
	if len(fields) != 3 {
		return treeEntry{}, false, fmt.Errorf("ls-tree: unexpected output %q", record)
	}
	if fields[1] != "blob" {
		return treeEntry{}, false, fmt.Errorf("%s is not a regular file in %s", path, treeish)
	}
	return treeEntry{mode: fields[0], sha: fields[2]}, true, nil
}

// readBlob returns a blob's exact bytes.
func readBlob(repo, sha string) ([]byte, error) {
	return mustExec(repo, nil, nil, "cat-file", "blob", sha)
}

// hashObject stores data as a blob and returns its SHA.
func hashObject(repo string, data []byte) (string, error) {
	if data == nil {
		data = []byte{} // an empty file still needs stdin attached
	}
	out, err := mustExec(repo, nil, data, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// indexUpdate changes one path in a tree: set it to mode/sha, or remove it.
type indexUpdate struct {
	path   string
	mode   string
	sha    string
	remove bool
}

const nullSHA = "0000000000000000000000000000000000000000"

// buildTree starts from baseTree, applies updates, and writes the result as a
// new tree. It uses a throwaway index file, so it works in a bare repository.
func buildTree(repo, baseTree string, updates []indexUpdate) (string, error) {
	tmp, err := os.MkdirTemp("", "strata-resolve-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}

	if _, err := mustExec(repo, env, nil, "read-tree", baseTree); err != nil {
		return "", err
	}
	var info bytes.Buffer
	for _, u := range updates {
		if strings.ContainsAny(u.path, "\n\x00") {
			return "", fmt.Errorf("unsupported path %q", u.path)
		}
		if u.remove {
			fmt.Fprintf(&info, "0 %s\t%s\n", nullSHA, u.path)
		} else {
			fmt.Fprintf(&info, "%s %s\t%s\n", u.mode, u.sha, u.path)
		}
	}
	if info.Len() > 0 {
		if _, err := mustExec(repo, env, info.Bytes(), "update-index", "--index-info"); err != nil {
			return "", err
		}
	}
	out, err := mustExec(repo, env, nil, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
