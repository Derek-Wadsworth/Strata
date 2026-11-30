package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFetchPushPullAheadBehind(t *testing.T) {
	requireGit(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	r := &Runner{Timeout: defaultTimeout}
	if _, err := r.Run("", "init", "--bare", bare); err != nil {
		t.Fatal(err)
	}

	local, lr := initRepo(t)
	path := filepath.Join(local, "f.txt")
	if err := os.WriteFile(path, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := lr.Add(local, "f.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Commit(local, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := lr.Run(local, "remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}
	if err := lr.Push(local); err != nil {
		t.Fatal(err)
	}

	clone := filepath.Join(t.TempDir(), "clone")
	if err := r.Clone(bare, clone); err != nil {
		t.Fatal(err)
	}
	_, _ = r.Run(clone, "config", "user.email", "strata@test.local")
	_, _ = r.Run(clone, "config", "user.name", "Strata Test")

	// Local ahead of remote after another commit.
	if err := os.WriteFile(path, []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = lr.Add(local, "f.txt")
	_, _ = lr.Commit(local, "two")
	ahead, behind, err := lr.AheadBehind(local)
	if err != nil {
		t.Fatal(err)
	}
	if ahead < 1 || behind != 0 {
		t.Fatalf("ahead=%d behind=%d", ahead, behind)
	}
	if err := lr.Push(local); err != nil {
		t.Fatal(err)
	}
	if err := r.Fetch(clone); err != nil {
		t.Fatal(err)
	}
	ahead, behind, err = r.AheadBehind(clone)
	if err != nil {
		t.Fatal(err)
	}
	if ahead != 0 || behind < 1 {
		t.Fatalf("clone ahead=%d behind=%d", ahead, behind)
	}
	if err := r.Pull(clone, PullMerge); err != nil {
		t.Fatal(err)
	}
	ahead, behind, err = r.AheadBehind(clone)
	if err != nil {
		t.Fatal(err)
	}
	if ahead != 0 || behind != 0 {
		t.Fatalf("after pull ahead=%d behind=%d", ahead, behind)
	}
}
