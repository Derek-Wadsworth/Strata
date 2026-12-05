package hostserver

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/workflow"
)

// runner executes queued workflow runs one at a time.
type runner struct {
	server *Server
	wake   chan struct{}
	stop   chan struct{}
	wg     sync.WaitGroup
}

func newRunner(s *Server) *runner {
	return &runner{
		server: s,
		wake:   make(chan struct{}, 1),
		stop:   make(chan struct{}),
	}
}

func (r *runner) start() {
	r.wg.Add(2)
	go r.loop()
	go r.spoolLoop()
}

func (r *runner) shutdown() {
	close(r.stop)
	r.wg.Wait()
}

func (r *runner) kick() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runner) loop() {
	defer r.wg.Done()
	for {
		r.drain()
		select {
		case <-r.stop:
			return
		case <-r.wake:
		case <-time.After(2 * time.Second):
		}
	}
}

func (r *runner) drain() {
	ids, err := r.server.db.listQueuedRunIDs()
	if err != nil || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		select {
		case <-r.stop:
			return
		default:
		}
		r.execute(id)
	}
}

func (r *runner) spoolLoop() {
	defer r.wg.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		r.server.drainSpool()
		select {
		case <-r.stop:
			return
		case <-ticker.C:
		}
	}
}

func (r *runner) execute(id int64) {
	projectID, run, err := r.server.db.runByID(id)
	if err != nil || run.Status != host.RunQueued {
		return
	}
	p, err := r.server.db.projectBy(projectID)
	if err != nil {
		_ = r.server.db.finishRun(id, host.RunFailed, "project missing\n")
		return
	}
	if err := r.server.db.markRunRunning(id); err != nil {
		return
	}

	repo := r.server.repoPath(p.Slug)
	wfs, err := loadWorkflows(repo, run.CommitSHA)
	if err != nil {
		_ = r.server.db.finishRun(id, host.RunFailed, "load workflows: "+err.Error()+"\n")
		return
	}
	var wf *workflow.Workflow
	for i := range wfs {
		if wfs[i].Name == run.Workflow {
			wf = &wfs[i]
			break
		}
	}
	if wf == nil {
		_ = r.server.db.finishRun(id, host.RunFailed, "workflow "+run.Workflow+" not found at "+run.CommitSHA+"\n")
		return
	}

	workdir, cleanup, err := checkoutWorktree(repo, run.CommitSHA)
	if err != nil {
		_ = r.server.db.finishRun(id, host.RunFailed, "checkout: "+err.Error()+"\n")
		return
	}
	defer cleanup()

	var log bytes.Buffer
	fmt.Fprintf(&log, "==> %s on %s (%s)\n", run.Workflow, run.Ref, shortSHA(run.CommitSHA))
	_ = r.server.db.appendRunLog(id, log.String())
	log.Reset()

	ok := true
	for _, jobName := range wf.OrderedJobs() {
		job := wf.Jobs[jobName]
		header := fmt.Sprintf("\n==> job %s\n", jobName)
		log.WriteString(header)
		_ = r.server.db.appendRunLog(id, header)
		for i, step := range job.Steps {
			label := step.Name
			if label == "" {
				label = fmt.Sprintf("step %d", i+1)
			}
			stepHeader := fmt.Sprintf("$ %s\n", step.Run)
			if step.Name != "" {
				stepHeader = fmt.Sprintf("--- %s\n$ %s\n", label, step.Run)
			}
			_ = r.server.db.appendRunLog(id, stepHeader)
			out, err := runShell(workdir, step.Run)
			_ = r.server.db.appendRunLog(id, out)
			if err != nil {
				msg := fmt.Sprintf("\nstep failed: %v\n", err)
				_ = r.server.db.appendRunLog(id, msg)
				ok = false
				break
			}
		}
		if !ok {
			break
		}
	}
	status := host.RunPassed
	kind := host.ActivityCheckPassed
	tail := "\n==> passed\n"
	if !ok {
		status = host.RunFailed
		kind = host.ActivityCheckFailed
		tail = "\n==> failed\n"
	}
	_ = r.server.db.finishRun(id, status, tail)
	r.server.recordActivity(projectID, kind, "",
		fmt.Sprintf("%s %s on %s", run.Workflow, status, run.Ref),
		fmt.Sprintf("#%d", id), run.CommitSHA)
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

// loadWorkflows reads every .yml/.yaml under .strata/workflows at commit.
func loadWorkflows(repo, commit string) ([]workflow.Workflow, error) {
	out, err := mustExec(repo, nil, nil, "ls-tree", "-r", "--name-only", commit, "--", workflow.Dir)
	if err != nil {
		// Missing directory is not an error — the commit simply has no workflows.
		if strings.Contains(err.Error(), "Not a valid object") {
			return nil, err
		}
		return nil, nil
	}
	var wfs []workflow.Workflow
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if !strings.HasSuffix(lower, ".yml") && !strings.HasSuffix(lower, ".yaml") {
			continue
		}
		data, err := mustExec(repo, nil, nil, "show", commit+":"+line)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", line, err)
		}
		wf, err := workflow.Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", line, err)
		}
		wf.Path = line
		wfs = append(wfs, wf)
	}
	return wfs, nil
}

// checkoutWorktree materializes commit into a temp directory.
func checkoutWorktree(repo, commit string) (dir string, cleanup func(), err error) {
	dir, err = os.MkdirTemp("", "strata-run-")
	if err != nil {
		return "", nil, err
	}
	if _, err := mustExec(repo, nil, nil, "worktree", "add", "--detach", dir, commit); err != nil {
		_ = os.RemoveAll(dir)
		// Fallback when worktree fails: shared clone and checkout.
		dir, err = os.MkdirTemp("", "strata-run-")
		if err != nil {
			return "", nil, err
		}
		if _, err := mustExec("", nil, nil, "clone", "--shared", "--no-checkout", repo, dir); err != nil {
			_ = os.RemoveAll(dir)
			return "", nil, err
		}
		if _, err := mustExec(dir, nil, nil, "checkout", "--force", commit); err != nil {
			_ = os.RemoveAll(dir)
			return "", nil, err
		}
		return dir, func() { _ = os.RemoveAll(dir) }, nil
	}
	return dir, func() {
		_, _ = mustExec(repo, nil, nil, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
	}, nil
}

func runShell(dir, script string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", script)
	} else {
		cmd = exec.Command("sh", "-c", script)
	}
	cmd.Dir = dir
	cmd.Env = os.Environ()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if len(out) > 512<<10 {
		out = out[:512<<10] + "\n… log truncated …\n"
	}
	return out, err
}

// enqueueEvent creates queued runs for workflows matching the event at commit.
func (s *Server) enqueueEvent(projectID, event, branch, commit string) ([]host.WorkflowRun, error) {
	if commit == "" || commit == strings.Repeat("0", 40) {
		return nil, nil
	}
	p, err := s.db.projectBy(projectID)
	if err != nil {
		return nil, err
	}
	repo := s.repoPath(p.Slug)
	wfs, err := loadWorkflows(repo, commit)
	if err != nil {
		return nil, err
	}
	var created []host.WorkflowRun
	for _, wf := range wfs {
		if !wf.Matches(event, branch) {
			continue
		}
		run, err := s.db.createRun(projectID, wf.Name, event, branch, commit, wf.Required)
		if err != nil {
			return created, err
		}
		created = append(created, run)
	}
	if len(created) > 0 && s.runner != nil {
		s.runner.kick()
	}
	return created, nil
}

// requiredChecksOK reports whether every required merge_request workflow at
// commit has a passed run. Missing workflows with required+merge_request block merge.
func (s *Server) requiredChecksOK(projectID, commit string) (bool, string, error) {
	p, err := s.db.projectBy(projectID)
	if err != nil {
		return false, "", err
	}
	wfs, err := loadWorkflows(s.repoPath(p.Slug), commit)
	if err != nil {
		return false, "", err
	}
	latest, err := s.db.latestRequiredRuns(projectID, commit)
	if err != nil {
		return false, "", err
	}
	var missing []string
	for _, wf := range wfs {
		if !wf.Required || !wf.On.MergeRequest {
			continue
		}
		run, ok := latest[wf.Name]
		if !ok || run.Status != host.RunPassed {
			status := "missing"
			if ok {
				status = run.Status
			}
			missing = append(missing, fmt.Sprintf("%s (%s)", wf.Name, status))
		}
	}
	if len(missing) == 0 {
		return true, "", nil
	}
	return false, "required checks have not passed: " + strings.Join(missing, ", "), nil
}

// ensureHooks installs post-receive hooks for every bare repo under DataDir.
func (s *Server) ensureHooks() {
	repos := filepath.Join(s.opts.DataDir, "repos")
	entries, err := os.ReadDir(repos)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".git") {
			continue
		}
		slug := strings.TrimSuffix(name, ".git")
		_ = installPostReceiveHook(filepath.Join(repos, name), s.spoolDir(), slug)
	}
}

func (s *Server) spoolDir() string {
	return filepath.Join(s.opts.DataDir, "spool")
}
