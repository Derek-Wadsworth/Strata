package hostserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/host/strata"
)

// startHost runs a real host on a random port and returns its base URL.
func startHost(t *testing.T) string {
	t.Helper()
	if err := gitx.Available(); err != nil {
		t.Skip(err)
	}
	srv, err := New(Options{Addr: "127.0.0.1:0", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	select {
	case <-srv.Ready():
	case err := <-errCh:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("host not ready")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return srv.BaseURL()
}

func doJSON(t *testing.T, method, url, token, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func register(t *testing.T, base, username string) string {
	t.Helper()
	code, body := doJSON(t, http.MethodPost, base+"/v1/auth/register", "",
		`{"username":"`+username+`","password":"pw"}`)
	if code != http.StatusCreated {
		t.Fatalf("register %s: status %d: %s", username, code, body)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Token == "" {
		t.Fatalf("register %s: no token: %s", username, body)
	}
	return out.Token
}

func createProject(t *testing.T, base, token, name string) host.Project {
	t.Helper()
	code, body := doJSON(t, http.MethodPost, base+"/v1/projects", token, `{"name":"`+name+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("create project: status %d: %s", code, body)
	}
	var p host.Project
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// gitIn runs git in dir and fails the test on error.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	r := &gitx.Runner{Timeout: 60 * time.Second}
	out, err := r.Run(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// newWorkspace makes a local working repo that pushes to the host's bare repo.
func newWorkspace(t *testing.T, cloneURL string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init")
	gitIn(t, dir, "config", "user.email", "tester@test.local")
	gitIn(t, dir, "config", "user.name", "Tester")
	gitIn(t, dir, "remote", "add", "origin", cloneURL)
	return dir
}

// commitBranch writes app.txt on a new branch (from base, or the current
// commit when base is empty), commits, pushes it, and returns the commit SHA.
func commitBranch(t *testing.T, dir, name, base, content string) string {
	t.Helper()
	if base != "" {
		gitIn(t, dir, "checkout", "-B", name, base)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "app.txt")
	gitIn(t, dir, "commit", "-m", "change on "+name)
	sha := gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "push", "origin", "HEAD:refs/heads/"+name)
	return sha
}

func TestMergeRequestFlow(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	bob := register(t, base, "bob")
	proj := createProject(t, base, ada, "Demo App")
	mrURL := base + "/v1/projects/demo-app/mrs"

	ws := newWorkspace(t, proj.CloneURL)
	mainSHA := commitBranch(t, ws, "main", "", "line one\nline two\n")
	featureSHA := commitBranch(t, ws, "feature", mainSHA, "line one\nline two changed\n")

	// Source branch must exist on the host.
	if code, _ := doJSON(t, http.MethodPost, mrURL, ada,
		`{"source":"nope","target":"main","title":"x"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("missing branch: status %d", code)
	}

	code, body := doJSON(t, http.MethodPost, mrURL, ada,
		`{"source":"feature","target":"main","title":"Change two"}`)
	if code != http.StatusCreated {
		t.Fatalf("create MR: status %d: %s", code, body)
	}
	var mr host.MergeRequest
	_ = json.Unmarshal(body, &mr)
	if mr.Number != 1 || mr.State != "open" || !mr.Mergeable || mr.Author != "ada" {
		t.Fatalf("unexpected MR: %+v", mr)
	}

	// Non-members cannot see the project or its merge requests.
	if code, _ := doJSON(t, http.MethodGet, mrURL, bob, ""); code != http.StatusNotFound {
		t.Fatalf("bob before join: status %d, want 404", code)
	}
	code, body = doJSON(t, http.MethodGet, base+"/v1/projects", bob, "")
	if code != http.StatusOK || strings.Contains(string(body), "demo-app") {
		t.Fatalf("bob project list leaked: %s", body)
	}

	// Only the owner can add members.
	register(t, base, "carol")
	if code, body := doJSON(t, http.MethodPost, base+"/v1/projects/demo-app/members", ada,
		`{"username":"bob"}`); code != http.StatusOK {
		t.Fatalf("owner add member: status %d: %s", code, body)
	}
	if code, _ := doJSON(t, http.MethodPost, base+"/v1/projects/demo-app/members", bob,
		`{"username":"carol"}`); code != http.StatusForbidden {
		t.Fatalf("non-owner member add: status %d, want 403", code)
	}
	if code, _ := doJSON(t, http.MethodGet, mrURL, bob, ""); code != http.StatusOK {
		t.Fatalf("bob after join: status %d", code)
	}

	// Comments: a retried comment with the same clientId must not duplicate.
	commentURL := mrURL + "/1/comments"
	payload := `{"clientId":"c-1","body":"Looks good"}`
	_, first := doJSON(t, http.MethodPost, commentURL, bob, payload)
	_, second := doJSON(t, http.MethodPost, commentURL, bob, payload)
	var c1, c2 host.MRComment
	_ = json.Unmarshal(first, &c1)
	_ = json.Unmarshal(second, &c2)
	if c1.ID == 0 || c1.ID != c2.ID {
		t.Fatalf("retry duplicated comment: %+v vs %+v", c1, c2)
	}
	_, list := doJSON(t, http.MethodGet, commentURL, ada, "")
	if strings.Count(string(list), "Looks good") != 1 {
		t.Fatalf("comment list: %s", list)
	}

	// Diff shows what the MR introduces.
	_, diff := doJSON(t, http.MethodGet, mrURL+"/1/diff", bob, "")
	if !strings.Contains(string(diff), "+line two changed") {
		t.Fatalf("diff missing change: %s", diff)
	}

	// Merge: main is an ancestor of feature, so this fast-forwards.
	code, body = doJSON(t, http.MethodPost, mrURL+"/1/merge", ada, "{}")
	if code != http.StatusOK {
		t.Fatalf("merge: status %d: %s", code, body)
	}
	var merged host.MergeRequest
	_ = json.Unmarshal(body, &merged)
	if merged.State != "merged" || merged.MergeCommit != featureSHA {
		t.Fatalf("merged MR: %+v (want commit %s)", merged, featureSHA)
	}
	bare := proj.CloneURL
	if got := gitIn(t, bare, "rev-parse", "refs/heads/main"); got != featureSHA {
		t.Fatalf("main = %s, want fast-forward to %s", got, featureSHA)
	}

	// Retrying the merge is harmless, and the diff still shows the original change.
	if code, _ := doJSON(t, http.MethodPost, mrURL+"/1/merge", bob, "{}"); code != http.StatusOK {
		t.Fatalf("idempotent merge: status %d", code)
	}
	_, diff = doJSON(t, http.MethodGet, mrURL+"/1/diff", bob, "")
	if !strings.Contains(string(diff), "+line two changed") {
		t.Fatalf("diff after merge: %s", diff)
	}
}

func TestMergeConflictLeavesTargetUntouched(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "Conflict App")
	mrURL := base + "/v1/projects/conflict-app/mrs"

	ws := newWorkspace(t, proj.CloneURL)
	baseSHA := commitBranch(t, ws, "main", "", "one\n")
	c1 := commitBranch(t, ws, "c1", baseSHA, "alpha\n")
	c2 := commitBranch(t, ws, "c2", baseSHA, "beta\n")

	// c1 lands first (fast-forward).
	if code, body := doJSON(t, http.MethodPost, mrURL, ada,
		`{"source":"c1","target":"main","title":"alpha"}`); code != http.StatusCreated {
		t.Fatalf("create c1 MR: %d %s", code, body)
	}
	if code, body := doJSON(t, http.MethodPost, mrURL+"/1/merge", ada, "{}"); code != http.StatusOK {
		t.Fatalf("merge c1: %d %s", code, body)
	}

	// c2 touched the same line, so it conflicts with the new main.
	if code, body := doJSON(t, http.MethodPost, mrURL, ada,
		`{"source":"c2","target":"main","title":"beta"}`); code != http.StatusCreated {
		t.Fatalf("create c2 MR: %d %s", code, body)
	}
	_, body := doJSON(t, http.MethodGet, mrURL+"/2", ada, "")
	var mr host.MergeRequest
	_ = json.Unmarshal(body, &mr)
	if mr.Mergeable {
		t.Fatalf("c2 should not be mergeable: %+v", mr)
	}

	code, body := doJSON(t, http.MethodPost, mrURL+"/2/merge", ada, "{}")
	if code != http.StatusConflict || !strings.Contains(string(body), `"code":"merge_conflict"`) {
		t.Fatalf("conflict merge: status %d body %s", code, body)
	}
	if got := gitIn(t, proj.CloneURL, "rev-parse", "refs/heads/main"); got != c1 {
		t.Fatalf("main moved on conflict: %s, want %s (c2=%s base=%s)", got, c1, c2, baseSHA)
	}
}

// Ensure the Strata client maps host errors onto sentinels.
func TestClientMapsConflictSentinel(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "Sentinel App")
	ws := newWorkspace(t, proj.CloneURL)
	baseSHA := commitBranch(t, ws, "main", "", "one\n")
	commitBranch(t, ws, "x", baseSHA, "alpha\n")
	commitBranch(t, ws, "y", baseSHA, "beta\n")

	client := strata.New(base)
	ctx := context.Background()
	if _, err := client.CreateMergeRequest(ctx, ada, "sentinel-app", host.MRInput{
		Source: "x", Target: "main", Title: "x",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.MergeMergeRequest(ctx, ada, "sentinel-app", 1, host.MergeOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CreateMergeRequest(ctx, ada, "sentinel-app", host.MRInput{
		Source: "y", Target: "main", Title: "y",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.MergeMergeRequest(ctx, ada, "sentinel-app", 2, host.MergeOptions{}); err != host.ErrMergeConflict {
		t.Fatalf("err = %v, want ErrMergeConflict", err)
	}
}

func TestSquashMerge(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "Squash App")
	mrs := base + "/v1/projects/squash-app/mrs"

	ws := newWorkspace(t, proj.CloneURL)
	mainSHA := commitBranch(t, ws, "main", "", "base\n")
	// Two commits on feature so a squash is visibly different from a fast-forward.
	gitIn(t, ws, "checkout", "-B", "feature", mainSHA)
	if err := os.WriteFile(filepath.Join(ws, "app.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, ws, "add", "app.txt")
	gitIn(t, ws, "commit", "-m", "one")
	if err := os.WriteFile(filepath.Join(ws, "app.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, ws, "add", "app.txt")
	gitIn(t, ws, "commit", "-m", "two")
	featSHA := gitIn(t, ws, "rev-parse", "HEAD")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/feature")

	code, body := doJSON(t, http.MethodPost, mrs, ada,
		`{"source":"feature","target":"main","title":"Add lines","description":"two commits"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}

	code, body = doJSON(t, http.MethodPost, mrs+"/1/merge", ada, `{"squash":true}`)
	if code != http.StatusOK {
		t.Fatalf("squash merge: %d %s", code, body)
	}
	var merged host.MergeRequest
	_ = json.Unmarshal(body, &merged)
	if merged.State != "merged" || merged.MergeCommit == "" || merged.MergeCommit == featSHA {
		t.Fatalf("squash should create a new commit, got %+v (feature=%s)", merged, featSHA)
	}

	bare := proj.CloneURL
	if got := gitIn(t, bare, "rev-parse", "refs/heads/main"); got != merged.MergeCommit {
		t.Fatalf("main = %s, want squash commit %s", got, merged.MergeCommit)
	}
	parents := strings.Fields(gitIn(t, bare, "rev-list", "--parents", "-n", "1", "refs/heads/main"))
	if len(parents) != 2 || parents[1] != mainSHA {
		t.Fatalf("squash parents = %v, want [commit %s]", parents, mainSHA)
	}
	if got := gitIn(t, bare, "show", "refs/heads/main:app.txt"); got != "one\ntwo" {
		t.Fatalf("tree after squash = %q", got)
	}
	msg := gitIn(t, bare, "log", "-1", "--format=%B", "refs/heads/main")
	if !strings.Contains(msg, "Add lines (!1)") || !strings.Contains(msg, "two commits") {
		t.Fatalf("squash message = %q", msg)
	}

	// Squash of a conflicting MR is refused and leaves main untouched.
	gitIn(t, ws, "fetch", "origin")
	root := merged.MergeCommit
	left := commitBranch(t, ws, "left", root, "left\n")
	right := commitBranch(t, ws, "right", root, "right\n")
	_ = left
	if code, body := doJSON(t, http.MethodPost, mrs, ada,
		`{"source":"right","target":"left","title":"Clash"}`); code != http.StatusCreated {
		t.Fatalf("create clash MR: %d %s", code, body)
	}
	// Point the MR at branches that diverge; merge into left from right.
	// Reset host left/right are already pushed by commitBranch.
	code, body = doJSON(t, http.MethodPost, mrs+"/2/merge", ada, `{"squash":true}`)
	if code != http.StatusConflict || !strings.Contains(string(body), "merge_conflict") {
		t.Fatalf("squash conflict: %d %s", code, body)
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/left"); got != left {
		t.Fatalf("left moved on squash conflict: %s want %s (right=%s)", got, left, right)
	}
}
