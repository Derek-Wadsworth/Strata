package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func requireGit(t *testing.T) {
	t.Helper()
	if err := Available(); err != nil {
		t.Skip("git not available:", err)
	}
}

func initRepo(t *testing.T) (string, *Runner) {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	r := &Runner{Timeout: defaultTimeout}
	if err := r.Init(dir); err != nil {
		t.Fatal(err)
	}
	// Identity for commits in temp repos.
	if _, err := r.Run(dir, "config", "user.email", "strata@test.local"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(dir, "config", "user.name", "Strata Test"); err != nil {
		t.Fatal(err)
	}
	return dir, r
}

func TestParseStatus(t *testing.T) {
	raw := `# branch.oid abcdef
# branch.head main
# branch.upstream origin/main
# branch.ab +2 -1
1 .M N... 100644 100644 100644 abc def notes.txt
? untracked.md
`
	st := ParseStatus(raw)
	if st.Branch != "main" || st.Ahead != 2 || st.Behind != 1 || st.Dirty != 2 {
		t.Fatalf("%+v", st)
	}
	if len(st.Files) != 2 || st.Files[0].Path != "notes.txt" {
		t.Fatalf("files=%+v", st.Files)
	}
}

func TestInitCommitBranchCheckout(t *testing.T) {
	dir, r := initRepo(t)
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(dir, "a.txt"); err != nil {
		t.Fatal(err)
	}
	oid, err := r.Commit(dir, "initial")
	if err != nil || oid == "" {
		t.Fatalf("commit: oid=%q err=%v", oid, err)
	}
	base, err := r.CurrentBranch(dir)
	if err != nil || base == "" {
		t.Fatalf("base branch=%q err=%v", base, err)
	}
	if err := r.CreateBranch(dir, "feature"); err != nil {
		t.Fatal(err)
	}
	br, err := r.CurrentBranch(dir)
	if err != nil || br != "feature" {
		t.Fatalf("branch=%q err=%v", br, err)
	}
	if err := os.WriteFile(path, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(dir, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Commit(dir, "on feature"); err != nil {
		t.Fatal(err)
	}
	if err := r.Checkout(dir, base); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if got != "one\n" && got != "one\r\n" {
		t.Fatalf("content after checkout = %q", data)
	}
	st, err := r.StatusOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Branch != base || st.Dirty != 0 {
		t.Fatalf("status=%+v want branch %s", st, base)
	}
	root, err := r.Root(path)
	if err != nil || root != dir {
		// On Windows Abs may differ by slash; compare cleaned.
		if filepath.Clean(root) != filepath.Clean(dir) {
			t.Fatalf("root=%q dir=%q err=%v", root, dir, err)
		}
	}
}

func TestRootNotRepo(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	_, err := Root(dir)
	if err != ErrNotRepo {
		// Some git versions word the error differently through Run().
		if err == nil {
			t.Fatal("expected not-a-repo error")
		}
	}
}

func TestAvailable(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		if err := Available(); err == nil {
			t.Fatal("Available should fail when git missing")
		}
		return
	}
	if err := Available(); err != nil {
		t.Fatal(err)
	}
}
