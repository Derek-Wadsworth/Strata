package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Derek-Wadsworth/Strata/internal/diff"
)

// DiffWorkingTree compares HEAD:relPath to the working-tree file at relPath.
// Untracked / new files diff against an empty old side.
func DiffWorkingTree(root, relPath string) (diff.Result, error) {
	return Default.DiffWorkingTree(root, relPath)
}

// DiffWorkingTree compares HEAD content to the working tree for one path.
func (r *Runner) DiffWorkingTree(root, relPath string) (diff.Result, error) {
	relPath = filepath.ToSlash(strings.TrimSpace(relPath))
	if relPath == "" {
		return diff.Result{}, fmt.Errorf("path required")
	}
	abs := filepath.Join(root, filepath.FromSlash(relPath))

	var oldData []byte
	if blob, err := r.RunBytes(root, "cat-file", "-p", "HEAD:"+relPath); err == nil {
		oldData = blob
	}

	newData, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			newData = nil
		} else {
			return diff.Result{}, err
		}
	}
	return diff.Compare(oldData, newData), nil
}
