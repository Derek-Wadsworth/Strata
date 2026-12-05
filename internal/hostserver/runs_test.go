package hostserver

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

func writeWorkflow(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, ".strata", "workflows")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func waitRun(t *testing.T, base, token, slug string, id int64) host.WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		code, body := doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/runs/"+formatID(id), token, "")
		if code != http.StatusOK {
			t.Fatalf("get run: status %d: %s", code, body)
		}
		var run host.WorkflowRun
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		if run.Status == host.RunPassed || run.Status == host.RunFailed {
			return run
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return host.WorkflowRun{}
}

func formatID(n int64) string {
	return strconv.FormatInt(n, 10)
}

func TestWorkflowPushAndRequiredChecks(t *testing.T) {
	base := startHost(t)
	ada := register(t, base, "ada")
	proj := createProject(t, base, ada, "CI App")
	slug := "ci-app"
	ws := newWorkspace(t, proj.CloneURL)

	writeWorkflow(t, ws, "ci.yml", `
name: ci
on:
  push:
  merge_request:
required: true
jobs:
  check:
    steps:
      - run: echo hello-from-ci
`)
	if err := os.WriteFile(filepath.Join(ws, "ok.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, ws, "add", "-A")
	gitIn(t, ws, "commit", "-m", "add ci")
	mainSHA := gitIn(t, ws, "rev-parse", "HEAD")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/main")

	// Wait for the post-receive spool to create a run.
	var runID int64
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, body := doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/runs?commit="+mainSHA, ada, "")
		if code != http.StatusOK {
			t.Fatalf("list runs: %d %s", code, body)
		}
		var out struct {
			Runs []host.WorkflowRun `json:"runs"`
		}
		_ = json.Unmarshal(body, &out)
		if len(out.Runs) > 0 {
			runID = out.Runs[0].ID
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if runID == 0 {
		t.Fatal("expected a push-triggered run")
	}
	run := waitRun(t, base, ada, slug, runID)
	if run.Status != host.RunPassed || run.Workflow != "ci" {
		t.Fatalf("run = %+v", run)
	}
	code, logBody := doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/runs/"+formatID(runID)+"/log", ada, "")
	if code != http.StatusOK || !strings.Contains(string(logBody), "hello-from-ci") {
		t.Fatalf("log: status %d body %q", code, logBody)
	}

	// Feature branch with a failing required workflow.
	gitIn(t, ws, "checkout", "-B", "feature", mainSHA)
	writeWorkflow(t, ws, "ci.yml", `
name: ci
on:
  push:
  merge_request:
required: true
jobs:
  check:
    steps:
      - run: exit 1
`)
	gitIn(t, ws, "add", "-A")
	gitIn(t, ws, "commit", "-m", "break ci")
	featSHA := gitIn(t, ws, "rev-parse", "HEAD")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/feature")

	code, body := doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs", ada,
		`{"source":"feature","target":"main","title":"failing"}`)
	if code != http.StatusCreated {
		t.Fatalf("create MR: %d %s", code, body)
	}

	// Wait for the MR-triggered failing run.
	var failID int64
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, body = doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/runs?commit="+featSHA, ada, "")
		var out struct {
			Runs []host.WorkflowRun `json:"runs"`
		}
		_ = json.Unmarshal(body, &out)
		for _, r := range out.Runs {
			if r.Event == "merge_request" {
				failID = r.ID
				break
			}
		}
		if failID != 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if failID == 0 {
		t.Fatal("expected merge_request run")
	}
	failed := waitRun(t, base, ada, slug, failID)
	if failed.Status != host.RunFailed {
		t.Fatalf("expected failed, got %+v", failed)
	}

	code, body = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs/1/merge", ada, `{}`)
	if code != http.StatusConflict || !strings.Contains(string(body), "checks_failed") {
		t.Fatalf("merge should be blocked: %d %s", code, body)
	}

	// Fix the workflow, push, wait for pass, then merge.
	writeWorkflow(t, ws, "ci.yml", `
name: ci
on:
  push:
  merge_request:
required: true
jobs:
  check:
    steps:
      - run: echo fixed
`)
	gitIn(t, ws, "add", "-A")
	gitIn(t, ws, "commit", "-m", "fix ci")
	featSHA = gitIn(t, ws, "rev-parse", "HEAD")
	gitIn(t, ws, "push", "origin", "HEAD:refs/heads/feature")

	var passID int64
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, body = doJSON(t, http.MethodGet, base+"/v1/projects/"+slug+"/runs?commit="+featSHA, ada, "")
		var out struct {
			Runs []host.WorkflowRun `json:"runs"`
		}
		_ = json.Unmarshal(body, &out)
		for _, r := range out.Runs {
			if r.Event == "merge_request" {
				passID = r.ID
				break
			}
		}
		if passID != 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if passID == 0 {
		t.Fatal("expected new merge_request run after fix")
	}
	passed := waitRun(t, base, ada, slug, passID)
	if passed.Status != host.RunPassed {
		t.Fatalf("expected passed, got %+v", passed)
	}

	code, body = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/mrs/1/merge", ada, `{}`)
	if code != http.StatusOK {
		t.Fatalf("merge after pass: %d %s", code, body)
	}

	// Rerun creates a new queued/finished run for the same commit.
	code, body = doJSON(t, http.MethodPost, base+"/v1/projects/"+slug+"/runs/"+formatID(passID)+"/rerun", ada, `{}`)
	if code != http.StatusCreated {
		t.Fatalf("rerun: %d %s", code, body)
	}
	var rerun host.WorkflowRun
	_ = json.Unmarshal(body, &rerun)
	finished := waitRun(t, base, ada, slug, rerun.ID)
	if finished.Status != host.RunPassed || finished.CommitSHA != featSHA {
		t.Fatalf("rerun = %+v", finished)
	}
}
