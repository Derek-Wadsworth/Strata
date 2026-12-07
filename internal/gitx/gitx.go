// Package gitx wraps the git command-line program for local repository operations.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const defaultTimeout = 60 * time.Second

// ErrNotInstalled means the git binary was not found on PATH.
var ErrNotInstalled = errors.New("git is not installed or not on PATH")

// ErrNotRepo means the path is not inside a Git working tree.
var ErrNotRepo = errors.New("not a git repository")

// Runner executes git in a working directory.
type Runner struct {
	Timeout time.Duration
	GitPath string // empty = "git" from PATH
}

// Default is the shared runner.
var Default = &Runner{}

func (r *Runner) bin() string {
	if r != nil && r.GitPath != "" {
		return r.GitPath
	}
	return "git"
}

func (r *Runner) timeout() time.Duration {
	if r != nil && r.Timeout > 0 {
		return r.Timeout
	}
	return defaultTimeout
}

// Available reports whether git can be executed.
func Available() error {
	return Default.Available()
}

// Available reports whether this runner's git binary works.
func (r *Runner) Available() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin(), "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrNotInstalled
		}
		return fmt.Errorf("%w: %v\n%s", ErrNotInstalled, err, out)
	}
	return nil
}

// Run executes git args in dir and returns trimmed combined stdout/stderr.
func Run(dir string, args ...string) (string, error) {
	return Default.Run(dir, args...)
}

// Run executes git args in dir.
func (r *Runner) Run(dir string, args ...string) (string, error) {
	out, err := r.RunBytes(dir, args...)
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		return trimmed, err
	}
	return trimmed, nil
}

// RunBytes executes git args in dir and returns raw stdout (stderr merged on error).
func (r *Runner) RunBytes(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin(), args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		out := strings.TrimSpace(stdout.String() + stderr.String())
		if errors.Is(err, exec.ErrNotFound) {
			return stdout.Bytes(), ErrNotInstalled
		}
		if ctx.Err() == context.DeadlineExceeded {
			return stdout.Bytes(), fmt.Errorf("git %v: timed out after %s", args, r.timeout())
		}
		if out == "" {
			return stdout.Bytes(), fmt.Errorf("git %v: %w", args, err)
		}
		return stdout.Bytes(), fmt.Errorf("git %v: %w\n%s", args, err, out)
	}
	return stdout.Bytes(), nil
}
