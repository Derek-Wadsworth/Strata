package hostserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/host/strata"
)

func postResolve(t *testing.T, url, token string, in host.ResolveInput) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return doJSON(t, http.MethodPost, url, token, string(body))
}

func getReport(t *testing.T, url, token string) host.ConflictReport {
	t.Helper()
	code, body := doJSON(t, http.MethodGet, url, token, "")
	if code != http.StatusOK {
		t.Fatalf("conflicts: status %d: %s", code, body)
	}
	var rep host.ConflictReport
	if err := json.Unmarshal(body, &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

func openMR(t *testing.T, mrsURL, token, source, target string) host.MergeRequest {
	t.Helper()
	code, body := doJSON(t, http.MethodPost, mrsURL, token,
		`{"source":"`+source+`","target":"`+target+`","title":"conflict test"}`)
	if code != http.StatusCreated {
		t.Fatalf("create MR: status %d: %s", code, body)
	}
	var mr host.MergeRequest
	if err := json.Unmarshal(body, &mr); err != nil {
		t.Fatal(err)
	}
	return mr
}

func TestResolveTextConflictThenMerge(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "Conflict Text")
	mrs := base + "/v1/projects/conflict-text/mrs"

	ws := newWorkspace(t, proj.CloneURL)
	root := commitBranch(t, ws, "main", "", "one\ntwo\nthree\n")
	commitBranch(t, ws, "feature", root, "one\nFEAT\nthree\n")
	commitBranch(t, ws, "main", root, "one\nMAIN\nthree\n")

	mr := openMR(t, mrs, ada, "feature", "main")
	if mr.Mergeable {
		t.Fatal("conflicting MR should not be mergeable")
	}
	conflictsURL := mrs + "/1/conflicts"
	resolveURL := mrs + "/1/resolve"

	rep := getReport(t, conflictsURL, ada)
	if rep.Clean || len(rep.Files) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	f := rep.Files[0]
	if f.Path != "app.txt" || f.Kind != host.ConflictText || len(f.Hunks) != 1 {
		t.Fatalf("file = %+v", f)
	}
	if f.Hunks[0].Target != "MAIN" || f.Hunks[0].Source != "FEAT" {
		t.Fatalf("hunk = %+v", f.Hunks[0])
	}

	custom := []host.HunkChoice{{Choice: "custom", Text: "MAIN and FEAT"}}
	good := host.ResolveInput{
		Source: rep.Source, Target: rep.Target,
		Files: []host.FileResolution{{Path: "app.txt", Hunks: custom}},
	}

	// A stale resolution is rejected.
	stale := good
	stale.Source = strings.Repeat("0", 40)
	if code, body := postResolve(t, resolveURL, ada, stale); code != http.StatusConflict || !strings.Contains(string(body), "stale_conflicts") {
		t.Fatalf("stale: status %d: %s", code, body)
	}
	// Malformed resolutions are rejected without touching the branch.
	for name, in := range map[string]host.ResolveInput{
		"no files": {Source: rep.Source, Target: rep.Target},
		"no hunk choices": {Source: rep.Source, Target: rep.Target,
			Files: []host.FileResolution{{Path: "app.txt"}}},
		"unknown choice": {Source: rep.Source, Target: rep.Target,
			Files: []host.FileResolution{{Path: "app.txt", Hunks: []host.HunkChoice{{Choice: "yours"}}}}},
		"wrong path": {Source: rep.Source, Target: rep.Target,
			Files: []host.FileResolution{{Path: "other.txt", Hunks: custom}}},
	} {
		if code, body := postResolve(t, resolveURL, ada, in); code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status %d: %s", name, code, body)
		}
	}
	gitIn(t, ws, "fetch", "origin")
	if got := gitIn(t, ws, "rev-parse", "origin/feature"); got != rep.Source {
		t.Fatalf("feature moved by a rejected resolution: %s != %s", got, rep.Source)
	}

	// The client maps a stale resolution onto the sentinel error.
	client := strata.New(base)
	if _, err := client.ResolveMergeRequest(context.Background(), ada, "conflict-text", 1, stale); !errors.Is(err, host.ErrConflictStale) {
		t.Fatalf("client stale error = %v, want ErrConflictStale", err)
	}

	// A valid resolution lands on the source branch and makes the MR mergeable.
	code, body := postResolve(t, resolveURL, ada, good)
	if code != http.StatusOK {
		t.Fatalf("resolve: status %d: %s", code, body)
	}
	var resolved host.MergeRequest
	if err := json.Unmarshal(body, &resolved); err != nil {
		t.Fatal(err)
	}
	if resolved.State != "open" || !resolved.Mergeable {
		t.Fatalf("after resolve: %+v", resolved)
	}
	gitIn(t, ws, "fetch", "origin")
	if got := gitIn(t, ws, "show", "origin/feature:app.txt"); got != "one\nMAIN and FEAT\nthree" {
		t.Fatalf("resolved file = %q", got)
	}
	parents := strings.Fields(gitIn(t, ws, "rev-list", "--parents", "-n", "1", "origin/feature"))
	if len(parents) != 3 || parents[1] != rep.Source || parents[2] != rep.Target {
		t.Fatalf("resolution commit parents = %v, want [commit source target]", parents)
	}

	// Nothing is left to resolve.
	if rep2 := getReport(t, conflictsURL, ada); !rep2.Clean || len(rep2.Files) != 0 {
		t.Fatalf("report after resolve = %+v", rep2)
	}
	if code, body := postResolve(t, resolveURL, ada, good); code != http.StatusConflict {
		t.Fatalf("resolve when clean: status %d: %s", code, body)
	}

	// The merge now goes through as a fast-forward.
	code, body = doJSON(t, http.MethodPost, mrs+"/1/merge", ada, `{}`)
	if code != http.StatusOK {
		t.Fatalf("merge: status %d: %s", code, body)
	}
	gitIn(t, ws, "fetch", "origin")
	if got := gitIn(t, ws, "show", "origin/main:app.txt"); got != "one\nMAIN and FEAT\nthree" {
		t.Fatalf("main after merge = %q", got)
	}

	// A merged MR has no conflicts to show.
	if code, _ := doJSON(t, http.MethodGet, conflictsURL, ada, ""); code != http.StatusConflict {
		t.Fatalf("conflicts on merged MR: status %d, want 409", code)
	}
}

func TestResolveWholeFileConflicts(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "Conflict Files")
	mrs := base + "/v1/projects/conflict-files/mrs"

	ws := newWorkspace(t, proj.CloneURL)
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ws, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bin.dat", []byte{0, 1, 2, 3})
	write("d.txt", []byte("original\n"))
	gitIn(t, ws, "add", "-A")
	gitIn(t, ws, "commit", "-m", "base")
	root := gitIn(t, ws, "rev-parse", "HEAD")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/main")

	// feature changes the binary and deletes d.txt.
	gitIn(t, ws, "checkout", "-B", "feature", root)
	write("bin.dat", []byte{9, 9, 9, 9})
	gitIn(t, ws, "rm", "-q", "d.txt")
	gitIn(t, ws, "commit", "-a", "-m", "feature")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/feature")

	// main changes the binary differently and edits d.txt.
	gitIn(t, ws, "checkout", "-B", "main", root)
	write("bin.dat", []byte{7, 7, 7, 7})
	write("d.txt", []byte("edited on main\n"))
	gitIn(t, ws, "commit", "-a", "-m", "main")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/main")

	openMR(t, mrs, ada, "feature", "main")
	rep := getReport(t, mrs+"/1/conflicts", ada)
	if len(rep.Files) != 2 {
		t.Fatalf("files = %+v", rep.Files)
	}
	byPath := map[string]host.ConflictFile{}
	for _, f := range rep.Files {
		byPath[f.Path] = f
	}
	bin, del := byPath["bin.dat"], byPath["d.txt"]
	if bin.Kind != host.ConflictWhole || bin.Reason != "binary" || !bin.TargetHasFile || !bin.SourceHasFile {
		t.Fatalf("bin.dat = %+v", bin)
	}
	if del.Kind != host.ConflictWhole || del.Reason != "delete-vs-modify" || !del.TargetHasFile || del.SourceHasFile {
		t.Fatalf("d.txt = %+v", del)
	}

	// Whole files need a side.
	noSide := host.ResolveInput{Source: rep.Source, Target: rep.Target, Files: []host.FileResolution{
		{Path: "bin.dat"}, {Path: "d.txt", Side: "source"},
	}}
	if code, body := postResolve(t, mrs+"/1/resolve", ada, noSide); code != http.StatusUnprocessableEntity {
		t.Fatalf("missing side: status %d: %s", code, body)
	}

	// Keep main's binary; take feature's deletion of d.txt.
	in := host.ResolveInput{Source: rep.Source, Target: rep.Target, Files: []host.FileResolution{
		{Path: "bin.dat", Side: "target"}, {Path: "d.txt", Side: "source"},
	}}
	if code, body := postResolve(t, mrs+"/1/resolve", ada, in); code != http.StatusOK {
		t.Fatalf("resolve: status %d: %s", code, body)
	}
	if code, body := doJSON(t, http.MethodPost, mrs+"/1/merge", ada, `{}`); code != http.StatusOK {
		t.Fatalf("merge: status %d: %s", code, body)
	}

	gitIn(t, ws, "fetch", "origin")
	if got, want := gitIn(t, ws, "rev-parse", "origin/main:bin.dat"), gitIn(t, ws, "rev-parse", rep.Target+":bin.dat"); got != want {
		t.Fatalf("bin.dat on main = %s, want main's original %s", got, want)
	}
	names := gitIn(t, ws, "ls-tree", "--name-only", "origin/main")
	if strings.Contains(names, "d.txt") || !strings.Contains(names, "bin.dat") {
		t.Fatalf("tree after resolve: %q", names)
	}
}
