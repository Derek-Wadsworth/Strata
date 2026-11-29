package tracker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Derek-Wadsworth/Strata/internal/gitx"
)

func TestGitCommitAndCheckout(t *testing.T) {
	if err := gitx.Available(); err != nil {
		t.Skip(err)
	}
	tr := newTestTracker(t)
	dir := t.TempDir()
	r := &gitx.Runner{}
	if err := r.Init(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(dir, "config", "user.email", "strata@test.local"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(dir, "config", "user.name", "Strata Test"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Add(path); err != nil {
		t.Fatal(err)
	}
	root, err := tr.LinkGitRepo(path)
	if err != nil || filepath.Clean(root) != filepath.Clean(dir) {
		t.Fatalf("link root=%q err=%v", root, err)
	}

	// Initial git commit so we have a branch to work from.
	if err := r.Add(dir, "note.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(dir, "initial"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.SnapshotIfChanged(path); err != nil {
		t.Fatal(err)
	}

	res, err := tr.GitCommit(path, "from strata snapshots")
	if err != nil {
		t.Fatal(err)
	}
	if res.Files < 1 || res.OID == "" {
		t.Fatalf("%+v", res)
	}

	base, err := gitx.CurrentBranch(dir)
	if err != nil || base == "" {
		t.Fatalf("base branch=%q err=%v", base, err)
	}
	if err := tr.GitCreateBranch(path, "feature"); err != nil {
		t.Fatal(err)
	}
	st, err := tr.GitStatus(path)
	if err != nil || st.Branch != "feature" {
		t.Fatalf("status=%+v err=%v", st, err)
	}
	if err := tr.GitCheckout(path, base); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Committed "two" on base, branched feature from there, checkout base → still "two".
	if string(data) != "two\n" {
		t.Fatalf("content=%q", data)
	}
	hist, err := tr.History(path)
	if err != nil {
		t.Fatal(err)
	}
	// Checkout tags git-checkout snapshots when content changes; main↔feature same tree so may skip.
	_ = hist
}
