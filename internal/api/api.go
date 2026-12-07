package api

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Derek-Wadsworth/Strata/internal/appdata"
	"github.com/Derek-Wadsworth/Strata/internal/config"
	"github.com/Derek-Wadsworth/Strata/internal/credstore"
	"github.com/Derek-Wadsworth/Strata/internal/daemon"
	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/gitsync"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/graph"
	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/host/strata"
	"github.com/Derek-Wadsworth/Strata/internal/imagediff"
	"github.com/Derek-Wadsworth/Strata/internal/stats"
	"github.com/Derek-Wadsworth/Strata/internal/store"
	"github.com/Derek-Wadsworth/Strata/internal/tracker"
	"github.com/Derek-Wadsworth/Strata/internal/watcher"
)

// Client is the core Strata API used by the CLI and (later) the GUI.
// It owns the database connection; call Close when finished.
type Client struct {
	dataDir  string
	cfg      config.Config
	database *db.DB
	tracker  *tracker.Tracker
	syncer   *gitsync.Service
	account  *host.Account
	log      *slog.Logger
}

// Open loads config, opens the store/db, and returns a ready Client.
func Open(log *slog.Logger) (*Client, error) {
	if log == nil {
		log = slog.Default()
	}
	base, err := appdata.EnsureDir()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(appdata.ConfigPath(base))
	if err != nil {
		return nil, err
	}
	dataDir := base
	if cfg.DataDir != "" {
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
		dataDir = cfg.DataDir
	}
	database, err := db.Open(appdata.DBPath(dataDir))
	if err != nil {
		return nil, err
	}
	snapshots, err := store.New(dataDir)
	if err != nil {
		_ = database.Close()
		return nil, err
	}
	tr := tracker.New(database, snapshots, tracker.Options{
		Debounce:     cfg.Debounce(),
		MaxFileBytes: cfg.MaxFileBytes,
		Log:          log,
	})
	c := &Client{
		dataDir:  dataDir,
		cfg:      cfg,
		database: database,
		tracker:  tr,
		syncer: gitsync.New(database, gitsync.Options{
			Log:    log,
			Pause:  tr.PauseWatching,
			Resume: tr.ResumeWatching,
			AfterPull: func(root string) {
				_ = tr.TagGitCause(root, db.CauseGitPull)
			},
		}),
		account: host.NewAccount(credstore.NewKeyring(), defaultHostFactory),
		log:     log,
	}
	c.syncer.RegisterHandler(db.OutboxHostMRComment, c.replayHostMRComment)
	return c, nil
}

func defaultHostFactory(kind host.ProviderKind, baseURL string) (host.Provider, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("host base URL required")
	}
	switch kind {
	case host.KindStrata, "":
		return strata.New(baseURL), nil
	default:
		return nil, fmt.Errorf("unknown host provider %q", kind)
	}
}

// Close releases database resources.
func (c *Client) Close() error {
	if c.database == nil {
		return nil
	}
	err := c.database.Close()
	c.database = nil
	return err
}

// DataDir returns the active data directory.
func (c *Client) DataDir() string { return c.dataDir }

// LogPath returns the daemon log file path.
func (c *Client) LogPath() string { return appdata.LogPath(c.dataDir) }

// PidPath returns the daemon PID file path.
func (c *Client) PidPath() string { return daemon.PidPath(c.dataDir) }

// AbsPath resolves path to an absolute path.
func (c *Client) AbsPath(path string) (string, error) {
	return filepath.Abs(path)
}

// Add starts tracking a file and records version 1 (or the next version).
func (c *Client) Add(path string) (versionNum int, err error) {
	return c.tracker.Add(path)
}

// List returns active tracked files.
func (c *Client) List() ([]tracker.ListedFile, error) {
	return c.tracker.List()
}

// Remove stops tracking a file but keeps history.
func (c *Client) Remove(path string) error {
	return c.tracker.Remove(path)
}

// History lists versions for a file.
func (c *Client) History(path string) ([]tracker.HistoryEntry, error) {
	return c.tracker.History(path)
}

// Show returns the bytes of a 1-based version.
func (c *Client) Show(path string, versionNum int) ([]byte, error) {
	return c.tracker.Show(path, versionNum)
}

// Diff compares two versions (0,0 = previous vs latest).
func (c *Client) Diff(path string, fromVer, toVer int) (tracker.DiffResult, error) {
	return c.tracker.Diff(path, fromVer, toVer)
}

// RecordGitSnapshot records a version created by a Git operation (M18+).
func (c *Client) RecordGitSnapshot(path, cause, gitBranch, baseCommit string) (tracker.SnapshotResult, error) {
	return c.tracker.RecordGitSnapshot(path, cause, gitBranch, baseCommit)
}

// GitAvailable reports whether the git CLI is installed.
func (c *Client) GitAvailable() error {
	return c.tracker.GitAvailable()
}

// LinkGitRepo discovers and records the Git root for path.
func (c *Client) LinkGitRepo(path string) (string, error) {
	return c.tracker.LinkGitRepo(path)
}

// ListGitRepos returns linked repository roots.
func (c *Client) ListGitRepos() ([]db.GitRepo, error) {
	return c.tracker.ListGitRepos()
}

// GitStatus returns status for the repo containing path.
func (c *Client) GitStatus(path string) (gitx.Status, error) {
	return c.tracker.GitStatus(path)
}

// GitBranches lists local Git branches for the repo containing path.
func (c *Client) GitBranches(path string) ([]string, error) {
	return c.tracker.GitBranches(path)
}

// GitCheckout switches Git branch.
func (c *Client) GitCheckout(path, branch string) error {
	return c.tracker.GitCheckout(path, branch)
}

// GitCreateBranch creates and checks out a Git branch.
func (c *Client) GitCreateBranch(path, branch string) error {
	return c.tracker.GitCreateBranch(path, branch)
}

// GitCommit commits dirty Strata-tracked files in the repo containing path.
func (c *Client) GitCommit(path, message string) (tracker.GitCommitResult, error) {
	return c.tracker.GitCommit(path, message)
}

// GitCommitPaths stages and commits the given repo-relative paths.
func (c *Client) GitCommitPaths(path, message string, relPaths []string) (tracker.GitCommitResult, error) {
	return c.tracker.GitCommitPaths(path, message, relPaths)
}

// DiffWorkingTreeFile returns a structured working-tree diff for a file under a repo.
func (c *Client) DiffWorkingTreeFile(repoPath, relPath string) (tracker.DiffResult, error) {
	root, err := gitx.Root(repoPath)
	if err != nil {
		return tracker.DiffResult{}, err
	}
	res, err := gitx.DiffWorkingTree(root, relPath)
	if err != nil {
		return tracker.DiffResult{}, err
	}
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	kind := "text"
	if res.Binary {
		kind = "generic"
	}
	var sizeB int64
	if fi, err := os.Stat(abs); err == nil {
		sizeB = fi.Size()
	}
	return tracker.DiffResult{
		Path:    abs,
		FromVer: 0,
		ToVer:   0,
		Kind:    kind,
		Plugin:  "git-working-tree",
		Format:  filepath.Ext(relPath),
		SizeB:   sizeB,
		Diff:    res,
	}, nil
}

// OutboxItemInfo is a pending network action for the UI.
type OutboxItemInfo struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Payload   string `json:"payload"`
	CreatedAt string `json:"createdAt"`
	Attempts  int    `json:"attempts"`
	LastError string `json:"lastError"`
}

// ListOutbox returns pending outbox items oldest-first.
func (c *Client) ListOutbox() ([]OutboxItemInfo, error) {
	items, err := c.database.ListOutbox()
	if err != nil {
		return nil, err
	}
	out := make([]OutboxItemInfo, 0, len(items))
	for _, it := range items {
		out = append(out, OutboxItemInfo{
			ID:        it.ID,
			Kind:      it.Kind,
			Payload:   it.Payload,
			CreatedAt: it.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			Attempts:  it.Attempts,
			LastError: it.LastError,
		})
	}
	return out, nil
}

// CancelOutboxItem drops a pending outbox action.
func (c *Client) CancelOutboxItem(id int64) error {
	return c.database.DeleteOutbox(id)
}

// SnapshotSinceCommit is one auto-save since the current HEAD.
type SnapshotSinceCommit struct {
	Path      string `json:"path"`
	Version   int    `json:"version"`
	CreatedAt string `json:"createdAt"`
	Cause     string `json:"cause"`
	Title     string `json:"title"`
}

// ListSnapshotsSinceCommit returns recent save snapshots on HEAD for files under the repo.
func (c *Client) ListSnapshotsSinceCommit(repoPath string, limit int) ([]SnapshotSinceCommit, error) {
	if limit <= 0 {
		limit = 12
	}
	root, err := gitx.Root(repoPath)
	if err != nil {
		return nil, err
	}
	oid, err := gitx.HeadOID(root)
	if err != nil {
		return nil, err
	}
	files, err := c.tracker.List()
	if err != nil {
		return nil, err
	}
	rootClean := filepath.Clean(root)
	var out []SnapshotSinceCommit
	for _, f := range files {
		if !pathUnderRoot(f.Path, rootClean) {
			continue
		}
		hist, err := c.tracker.History(f.Path)
		if err != nil {
			continue
		}
		for i := len(hist) - 1; i >= 0; i-- {
			h := hist[i]
			if h.Cause != "" && h.Cause != db.CauseSave {
				continue
			}
			if oid != "" && h.BaseCommit != "" && h.BaseCommit != oid {
				continue
			}
			if oid != "" && h.BaseCommit == "" {
				continue
			}
			out = append(out, SnapshotSinceCommit{
				Path:      f.Path,
				Version:   h.Number,
				CreatedAt: h.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
				Cause:     h.Cause,
				Title:     h.Title,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func pathUnderRoot(path, root string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// SyncStatus returns connectivity / outbox indicator state.
func (c *Client) SyncStatus() (gitsync.Status, error) {
	return c.syncer.Status()
}

// GitFetch updates remote-tracking refs (does not touch the working tree).
func (c *Client) GitFetch(ctx context.Context, path string) error {
	return c.syncer.FetchNow(ctx, path)
}

// GitPushResult describes a push attempt.
type GitPushResult struct {
	Queued bool   `json:"queued"`
	Root   string `json:"root"`
}

// GitPush pushes to origin, queuing in the outbox when the network is down.
func (c *Client) GitPush(ctx context.Context, path string) (GitPushResult, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return GitPushResult{}, err
	}
	queued, err := c.syncer.Push(ctx, root, true)
	if err != nil {
		return GitPushResult{}, err
	}
	return GitPushResult{Queued: queued, Root: root}, nil
}

// GitPullResult describes a pull attempt.
type GitPullResult struct {
	Queued bool   `json:"queued"`
	Root   string `json:"root"`
	Mode   string `json:"mode"`
}

// GitPull integrates upstream (merge or rebase), queuing when offline.
func (c *Client) GitPull(ctx context.Context, path, mode string) (GitPullResult, error) {
	root, err := gitx.Root(path)
	if err != nil {
		return GitPullResult{}, err
	}
	pm := gitx.PullMerge
	if mode == string(gitx.PullRebase) {
		pm = gitx.PullRebase
	}
	queued, err := c.syncer.Pull(ctx, root, pm, true)
	if err != nil {
		return GitPullResult{}, err
	}
	return GitPullResult{Queued: queued, Root: root, Mode: string(pm)}, nil
}

// HostSignIn authenticates against a Strata host and stores the token in the OS keychain.
func (c *Client) HostSignIn(ctx context.Context, baseURL, username, password string) (host.Session, error) {
	return c.account.SignIn(ctx, host.KindStrata, baseURL, host.Credentials{
		Username: username,
		Password: password,
	})
}

// HostRegister creates an account on the host, then stores the session like HostSignIn.
func (c *Client) HostRegister(ctx context.Context, baseURL, username, password string) (host.Session, error) {
	p, err := c.account.New(host.KindStrata, baseURL)
	if err != nil {
		return host.Session{}, err
	}
	// Prefer the concrete Register when talking to a Strata host.
	type registrar interface {
		Register(context.Context, string, string, string) (string, host.User, error)
	}
	r, ok := p.(registrar)
	if !ok {
		return host.Session{}, host.ErrNotSupported
	}
	token, _, err := r.Register(ctx, username, password, username)
	if err != nil {
		return host.Session{}, err
	}
	return c.account.SignIn(ctx, host.KindStrata, baseURL, host.Credentials{Token: token})
}

// HostSignInToken stores an existing host token.
func (c *Client) HostSignInToken(ctx context.Context, baseURL, token string) (host.Session, error) {
	return c.account.SignIn(ctx, host.KindStrata, baseURL, host.Credentials{Token: token})
}

// HostSignOut clears the saved host session.
func (c *Client) HostSignOut() error {
	return c.account.SignOut()
}

// HostSession returns the current validated host session.
func (c *Client) HostSession(ctx context.Context) (host.Session, error) {
	return c.account.Current(ctx)
}

// HostListProjects lists projects for the signed-in user.
func (c *Client) HostListProjects(ctx context.Context) ([]host.Project, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return nil, err
	}
	return p.ListProjects(ctx, token)
}

// HostCreateProject creates a project on the signed-in host.
func (c *Client) HostCreateProject(ctx context.Context, name, description string) (host.Project, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return host.Project{}, err
	}
	return p.CreateProject(ctx, token, name, description)
}

// HostCloneProject clones a host project into destDir and links the Git repo.
func (c *Client) HostCloneProject(ctx context.Context, idOrSlug, destDir string) (string, error) {
	p, token, err := c.account.Provider()
	if err != nil {
		return "", err
	}
	proj, err := p.GetProject(ctx, token, idOrSlug)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(destDir) == "" {
		destDir = proj.Slug
	}
	abs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if err := gitx.Clone(proj.CloneURL, abs); err != nil {
		return "", err
	}
	if _, err := c.LinkGitRepo(abs); err != nil {
		return abs, err
	}
	return abs, nil
}


// Preview returns file-type metadata for a version.
func (c *Client) Preview(path string, versionNum int) (tracker.PreviewResult, error) {
	return c.tracker.Preview(path, versionNum)
}

// AnalyzeImageDiff compares two image versions (sensitivity 0–100).
func (c *Client) AnalyzeImageDiff(path string, fromVer, toVer, sensitivity int) (imagediff.Analysis, error) {
	return c.tracker.AnalyzeImageDiff(path, fromVer, toVer, sensitivity)
}

// Dashboard returns aggregate stats for the GUI.
func (c *Client) Dashboard() (stats.Dashboard, error) {
	return c.tracker.Dashboard()
}

// ListBranches returns branches for a tracked file.
func (c *Client) ListBranches(path string) ([]tracker.BranchInfo, error) {
	return c.tracker.ListBranches(path)
}

// CurrentBranch returns the checked-out branch for a file.
func (c *Client) CurrentBranch(path string) (string, error) {
	return c.tracker.CurrentBranch(path)
}

// CheckoutBranch switches the checked-out branch for a file.
func (c *Client) CheckoutBranch(path, name string) error {
	return c.tracker.CheckoutBranch(path, name)
}

// CreateBranch forks a branch from a version and checks it out.
func (c *Client) CreateBranch(path, name string, fromVersion int) (tracker.BranchInfo, error) {
	return c.tracker.CreateBranch(path, name, fromVersion)
}

// SetVersionTitle sets or clears a version display title.
func (c *Client) SetVersionTitle(path string, versionNum int, title string) error {
	return c.tracker.SetVersionTitle(path, versionNum, title)
}

// Graph returns active files and links between them.
func (c *Client) Graph() (graph.Graph, error) {
	return c.tracker.Graph()
}

// Link relates two tracked files.
func (c *Client) Link(pathA, pathB, note string) (graph.Edge, error) {
	return c.tracker.Link(pathA, pathB, note)
}

// Unlink removes a relationship between two tracked files.
func (c *Client) Unlink(pathA, pathB string) error {
	return c.tracker.Unlink(pathA, pathB)
}

// Neighbors returns files linked to path.
func (c *Client) Neighbors(path string) ([]graph.Node, error) {
	return c.tracker.Neighbors(path)
}

// Restore writes a version back to disk.
func (c *Client) Restore(path string, versionNum int) (tracker.RestoreResult, error) {
	return c.tracker.Restore(path, versionNum)
}

// Export writes a version to dest.
func (c *Client) Export(path string, versionNum int, dest string) error {
	return c.tracker.Export(path, versionNum, dest)
}

// CatchUp records versions for changes made while Strata was off.
func (c *Client) CatchUp() ([]tracker.SnapshotResult, error) {
	return c.tracker.CatchUp()
}

// Run watches tracked files until ctx is cancelled, and starts remote sync.
func (c *Client) Run(ctx context.Context, onVersion func(tracker.SnapshotResult)) error {
	go c.syncer.Run(ctx)
	return c.tracker.Run(ctx, onVersion)
}

// Subscribe receives live EventVersionCreated notifications.
func (c *Client) Subscribe(buffer int) (<-chan tracker.Event, func()) {
	return c.tracker.Subscribe(buffer)
}

// StartDaemon launches the background watcher process.
func (c *Client) StartDaemon() (daemon.Status, error) {
	return daemon.Start(c.dataDir)
}

// StopDaemon stops the background watcher process.
func (c *Client) StopDaemon() error {
	return daemon.Stop(c.dataDir)
}

// DaemonStatus reports whether the background watcher is running.
func (c *Client) DaemonStatus() (daemon.Status, error) {
	return daemon.ReadStatus(c.dataDir)
}

// WriteDaemonPID writes the current process PID (used by the daemon entrypoint).
func (c *Client) WriteDaemonPID(pid int) error {
	return daemon.WritePIDFile(c.dataDir, pid)
}

// WatchFile is a low-level save notifier (Milestone 1 helper).
func (c *Client) WatchFile(ctx context.Context, path string, onChange func(string)) error {
	return watcher.Watch(ctx, path, c.cfg.Debounce(), onChange)
}
