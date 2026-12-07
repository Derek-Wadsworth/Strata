package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/api"
	"github.com/Derek-Wadsworth/Strata/internal/diff"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/graph"
	"github.com/Derek-Wadsworth/Strata/internal/host"
	"github.com/Derek-Wadsworth/Strata/internal/imagediff"
	"github.com/Derek-Wadsworth/Strata/internal/media"
	"github.com/Derek-Wadsworth/Strata/internal/stats"
	"github.com/Derek-Wadsworth/Strata/internal/tracker"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails backend bound to the frontend.
type App struct {
	ctx    context.Context
	client *api.Client
	cancel context.CancelFunc
	unsub  func()
}

func NewApp() *App {
	return &App{}
}

// startup is called when the app starts.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	client, err := api.Open(nil)
	if err != nil {
		runtime.LogError(ctx, "open api: "+err.Error())
		return
	}
	a.client = client

	runCtx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel

	events, unsub := client.Subscribe(64)
	a.unsub = unsub
	go func() {
		for ev := range events {
			if ev.Type == tracker.EventVersionCreated {
				runtime.EventsEmit(a.ctx, "version:created", map[string]any{
					"path":       ev.Path,
					"versionNum": ev.VersionNum,
				})
			}
		}
	}()

	go func() {
		if _, err := client.CatchUp(); err != nil {
			runtime.LogError(a.ctx, "catch-up: "+err.Error())
		}
		_ = client.Run(runCtx, nil)
	}()
}

// shutdown cleans up resources.
func (a *App) shutdown(ctx context.Context) {
	if a.cancel != nil {
		a.cancel()
	}
	if a.unsub != nil {
		a.unsub()
	}
	if a.client != nil {
		_ = a.client.Close()
	}
}

// FileInfo is a tracked file for the sidebar.
type FileInfo struct {
	Path         string `json:"path"`
	VersionCount int    `json:"versionCount"`
	Missing      bool   `json:"missing"`
	AddedAt      string `json:"addedAt"`
}

// VersionInfo is one row in the version timeline.
type VersionInfo struct {
	Number       int    `json:"number"`
	CreatedAt    string `json:"createdAt"`
	Size         int64  `json:"size"`
	LinesAdded   *int   `json:"linesAdded"`
	LinesRemoved *int   `json:"linesRemoved"`
	Branch       string `json:"branch"`
	BaseCommit   string `json:"baseCommit"`
	Cause        string `json:"cause"`
	Title        string `json:"title"`
}

// BranchInfo is a named branch for a tracked file.
type BranchInfo struct {
	Name        string `json:"name"`
	FromVersion int    `json:"fromVersion"`
	CreatedAt   string `json:"createdAt"`
	Current     bool   `json:"current"`
}

// RestoreInfo is returned after a restore.
type RestoreInfo struct {
	Path             string `json:"path"`
	RestoredVersion  int    `json:"restoredVersion"`
	CreatedSafetyNet bool   `json:"createdSafetyNet"`
	SafetyVersionNum int    `json:"safetyVersionNum"`
}

// ListFiles returns active tracked files.
func (a *App) ListFiles() ([]FileInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	files, err := a.client.List()
	if err != nil {
		return nil, err
	}
	out := make([]FileInfo, 0, len(files))
	for _, f := range files {
		out = append(out, FileInfo{
			Path:         f.Path,
			VersionCount: f.VersionCount,
			Missing:      f.Missing,
			AddedAt:      f.AddedAt.Local().Format(time.RFC3339),
		})
	}
	return out, nil
}

// AddFile opens a native file picker and starts tracking the chosen file.
func (a *App) AddFile() (FileInfo, error) {
	if a.client == nil {
		return FileInfo{}, fmt.Errorf("app not ready")
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Track a file with Strata",
	})
	if err != nil {
		return FileInfo{}, err
	}
	if path == "" {
		return FileInfo{}, fmt.Errorf("cancelled")
	}
	n, err := a.client.Add(path)
	if err != nil {
		return FileInfo{}, err
	}
	abs, _ := a.client.AbsPath(path)
	return FileInfo{Path: abs, VersionCount: n, Missing: false}, nil
}

// RemoveFile stops tracking a file (history kept).
func (a *App) RemoveFile(path string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.Remove(path)
}

// History returns the version timeline for a file.
func (a *App) History(path string) ([]VersionInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	entries, err := a.client.History(path)
	if err != nil {
		return nil, err
	}
	out := make([]VersionInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, VersionInfo{
			Number:       e.Number,
			CreatedAt:    e.CreatedAt.Local().Format(time.RFC3339),
			Size:         e.Size,
			LinesAdded:   e.LinesAdded,
			LinesRemoved: e.LinesRemoved,
			Branch:       e.Branch,
			BaseCommit:   e.BaseCommit,
			Cause:        e.Cause,
			Title:        e.Title,
		})
	}
	return out, nil
}

// ListBranches returns branches for a file.
func (a *App) ListBranches(path string) ([]BranchInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	branches, err := a.client.ListBranches(path)
	if err != nil {
		return nil, err
	}
	out := make([]BranchInfo, 0, len(branches))
	for _, b := range branches {
		out = append(out, BranchInfo{
			Name:        b.Name,
			FromVersion: b.FromVersion,
			CreatedAt:   b.CreatedAt.Local().Format(time.RFC3339),
			Current:     b.Current,
		})
	}
	return out, nil
}

// CurrentBranch returns the checked-out branch name.
func (a *App) CurrentBranch(path string) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	return a.client.CurrentBranch(path)
}

// CheckoutBranch switches the checked-out branch.
func (a *App) CheckoutBranch(path, name string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.CheckoutBranch(path, name)
}

// CreateBranch forks a branch from a version and checks it out.
func (a *App) CreateBranch(path, name string, fromVersion int) (BranchInfo, error) {
	if a.client == nil {
		return BranchInfo{}, fmt.Errorf("app not ready")
	}
	b, err := a.client.CreateBranch(path, name, fromVersion)
	if err != nil {
		return BranchInfo{}, err
	}
	return BranchInfo{
		Name:        b.Name,
		FromVersion: b.FromVersion,
		CreatedAt:   b.CreatedAt.Local().Format(time.RFC3339),
		Current:     b.Current,
	}, nil
}

// SetVersionTitle sets or clears a version's display title.
func (a *App) SetVersionTitle(path string, version int, title string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.SetVersionTitle(path, version, title)
}

// ShowVersion returns a version's content as text.
func (a *App) ShowVersion(path string, version int) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	data, err := a.client.Show(path, version)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// GetVersionMedia returns a version as base64 for previews (images).
func (a *App) GetVersionMedia(path string, version int) (MediaInfo, error) {
	if a.client == nil {
		return MediaInfo{}, fmt.Errorf("app not ready")
	}
	data, err := a.client.Show(path, version)
	if err != nil {
		return MediaInfo{}, err
	}
	mime := media.MIME(path, data)
	isImage := media.IsImagePath(path) || media.IsImageData(data)
	return MediaInfo{
		Path:    path,
		Version: version,
		Mime:    mime,
		Base64:  base64.StdEncoding.EncodeToString(data),
		Size:    int64(len(data)),
		IsImage: isImage,
	}, nil
}

// RestoreVersion restores a version to disk (with safety snapshot when needed).
func (a *App) RestoreVersion(path string, version int) (RestoreInfo, error) {
	if a.client == nil {
		return RestoreInfo{}, fmt.Errorf("app not ready")
	}
	res, err := a.client.Restore(path, version)
	if err != nil {
		return RestoreInfo{}, err
	}
	return RestoreInfo{
		Path:             res.Path,
		RestoredVersion:  res.RestoredVersion,
		CreatedSafetyNet: res.CreatedSafetyNet,
		SafetyVersionNum: res.SafetyVersionNum,
	}, nil
}

// DiffLineInfo is one line in a GUI diff view.
type DiffLineInfo struct {
	Op    string `json:"op"` // equal | add | remove
	Text  string `json:"text"`
	OldNo int    `json:"oldNo"`
	NewNo int    `json:"newNo"`
}

// DiffInfo is a structured diff for the frontend.
type DiffInfo struct {
	Path         string         `json:"path"`
	FromVer      int            `json:"fromVer"`
	ToVer        int            `json:"toVer"`
	Kind         string         `json:"kind"` // text | image | generic
	Plugin       string         `json:"plugin"`
	Format       string         `json:"format"`
	SizeFrom     int64          `json:"sizeFrom"`
	SizeTo       int64          `json:"sizeTo"`
	Binary       bool           `json:"binary"`
	IsImage      bool           `json:"isImage"`
	LinesAdded   int            `json:"linesAdded"`
	LinesRemoved int            `json:"linesRemoved"`
	Lines        []DiffLineInfo `json:"lines"`
}

// PreviewInfo is metadata for Content view on non-text files.
type PreviewInfo struct {
	Path       string `json:"path"`
	Version    int    `json:"version"`
	Hash       string `json:"hash"`
	CreatedAt  string `json:"createdAt"`
	Kind       string `json:"kind"`
	Plugin     string `json:"plugin"`
	Format     string `json:"format"`
	Size       int64  `json:"size"`
	TextSample string `json:"textSample"`
	IsImage    bool   `json:"isImage"`
}

// MediaInfo is a version payload for previews (images, etc.).
type MediaInfo struct {
	Path    string `json:"path"`
	Version int    `json:"version"`
	Mime    string `json:"mime"`
	Base64  string `json:"base64"`
	Size    int64  `json:"size"`
	IsImage bool   `json:"isImage"`
}

// DiffVersions compares two versions of a file.
// If fromVer is 0, compares toVer against the previous version (toVer-1).
func (a *App) DiffVersions(path string, fromVer, toVer int) (DiffInfo, error) {
	if a.client == nil {
		return DiffInfo{}, fmt.Errorf("app not ready")
	}
	if toVer < 1 {
		return DiffInfo{}, fmt.Errorf("to version must be >= 1")
	}
	if fromVer == 0 {
		if toVer == 1 {
			return DiffInfo{Path: path, FromVer: 0, ToVer: 1, Lines: []DiffLineInfo{}}, nil
		}
		fromVer = toVer - 1
	}
	res, err := a.client.Diff(path, fromVer, toVer)
	if err != nil {
		return DiffInfo{}, err
	}
	out := DiffInfo{
		Path:         res.Path,
		FromVer:      res.FromVer,
		ToVer:        res.ToVer,
		Kind:         res.Kind,
		Plugin:       res.Plugin,
		Format:       res.Format,
		SizeFrom:     res.SizeA,
		SizeTo:       res.SizeB,
		Binary:       res.Diff.Binary || res.Kind != "text",
		IsImage:      res.Kind == "image" || media.IsImagePath(path),
		LinesAdded:   res.Diff.LinesAdded,
		LinesRemoved: res.Diff.LinesRemoved,
		Lines:        make([]DiffLineInfo, 0),
	}
	for _, hunk := range res.Diff.Hunks {
		for _, line := range hunk.Lines {
			out.Lines = append(out.Lines, DiffLineInfo{
				Op:    opName(line.Op),
				Text:  line.Text,
				OldNo: line.OldNo,
				NewNo: line.NewNo,
			})
		}
	}
	return out, nil
}

// AnalyzeImageDiff runs pixel analysis for two image versions (sensitivity 0–100).
func (a *App) AnalyzeImageDiff(path string, fromVer, toVer, sensitivity int) (imagediff.Analysis, error) {
	if a.client == nil {
		return imagediff.Analysis{}, fmt.Errorf("app not ready")
	}
	if fromVer < 1 || toVer < 1 {
		return imagediff.Analysis{}, fmt.Errorf("both versions must be >= 1")
	}
	return a.client.AnalyzeImageDiff(path, fromVer, toVer, sensitivity)
}

// PreviewVersion returns file-type metadata for Content view / generic files.
func (a *App) PreviewVersion(path string, version int) (PreviewInfo, error) {
	if a.client == nil {
		return PreviewInfo{}, fmt.Errorf("app not ready")
	}
	res, err := a.client.Preview(path, version)
	if err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{
		Path:       res.Path,
		Version:    res.Version,
		Hash:       res.Hash,
		CreatedAt:  res.CreatedAt.Format(time.RFC3339),
		Kind:       res.Kind,
		Plugin:     res.Plugin,
		Format:     res.Format,
		Size:       res.Size,
		TextSample: res.TextSample,
		IsImage:    res.Kind == "image",
	}, nil
}

func opName(op diff.Op) string {
	switch op {
	case diff.OpAdd:
		return "add"
	case diff.OpRemove:
		return "remove"
	default:
		return "equal"
	}
}

// GetDashboard returns aggregate editing statistics.
func (a *App) GetDashboard() (stats.Dashboard, error) {
	if a.client == nil {
		return stats.Dashboard{}, fmt.Errorf("app not ready")
	}
	return a.client.Dashboard()
}

// GetGraph returns tracked files and the links between them.
func (a *App) GetGraph() (graph.Graph, error) {
	if a.client == nil {
		return graph.Graph{}, fmt.Errorf("app not ready")
	}
	return a.client.Graph()
}

// LinkFiles relates two tracked files. note may be empty.
func (a *App) LinkFiles(pathA, pathB, note string) (graph.Edge, error) {
	if a.client == nil {
		return graph.Edge{}, fmt.Errorf("app not ready")
	}
	return a.client.Link(pathA, pathB, note)
}

// UnlinkFiles removes a relationship between two tracked files.
func (a *App) UnlinkFiles(pathA, pathB string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.Unlink(pathA, pathB)
}

// GitStatusInfo is repo status for the GUI strip.
type GitStatusInfo struct {
	Available bool           `json:"available"`
	Linked    bool           `json:"linked"`
	Root      string         `json:"root"`
	Branch    string         `json:"branch"`
	OID       string         `json:"oid"`
	Ahead     int            `json:"ahead"`
	Behind    int            `json:"behind"`
	Dirty     int            `json:"dirty"`
	Detached  bool           `json:"detached"`
	Error     string         `json:"error"`
	Files     []gitx.FileChange `json:"files"`
}

// GetGitStatus returns Git status for the repo containing path (empty path = no selection).
func (a *App) GetGitStatus(path string) (GitStatusInfo, error) {
	if a.client == nil {
		return GitStatusInfo{}, fmt.Errorf("app not ready")
	}
	info := GitStatusInfo{Available: true}
	if err := a.client.GitAvailable(); err != nil {
		info.Available = false
		info.Error = err.Error()
		return info, nil
	}
	if strings.TrimSpace(path) == "" {
		return info, nil
	}
	st, err := a.client.GitStatus(path)
	if err != nil {
		info.Error = err.Error()
		return info, nil
	}
	info.Linked = true
	info.Root = st.Root
	info.Branch = st.Branch
	info.OID = st.OID
	info.Ahead = st.Ahead
	info.Behind = st.Behind
	info.Dirty = st.Dirty
	info.Detached = st.Detached
	info.Files = st.Files
	return info, nil
}

// LinkGitRepo discovers and stores the Git root for path.
func (a *App) LinkGitRepo(path string) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	return a.client.LinkGitRepo(path)
}

// ListGitBranches returns local Git branch names for path's repo.
func (a *App) ListGitBranches(path string) ([]string, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	return a.client.GitBranches(path)
}

// GitCheckoutBranch switches the Git branch for path's repo.
func (a *App) GitCheckoutBranch(path, branch string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.GitCheckout(path, branch)
}

// GitCreateBranch creates and checks out a Git branch.
func (a *App) GitCreateBranch(path, branch string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.GitCreateBranch(path, branch)
}

// GitCommitFiles commits dirty Strata-tracked files ("turn snapshots into a commit").
func (a *App) GitCommitFiles(path, message string) (tracker.GitCommitResult, error) {
	if a.client == nil {
		return tracker.GitCommitResult{}, fmt.Errorf("app not ready")
	}
	return a.client.GitCommit(path, message)
}

// GitCommitSelected stages and commits the given repo-relative paths.
func (a *App) GitCommitSelected(path, message string, relPaths []string) (tracker.GitCommitResult, error) {
	if a.client == nil {
		return tracker.GitCommitResult{}, fmt.Errorf("app not ready")
	}
	return a.client.GitCommitPaths(path, message, relPaths)
}

// DiffWorkingTree compares one file's working tree against HEAD.
func (a *App) DiffWorkingTree(repoPath, relPath string) (DiffInfo, error) {
	if a.client == nil {
		return DiffInfo{}, fmt.Errorf("app not ready")
	}
	res, err := a.client.DiffWorkingTreeFile(repoPath, relPath)
	if err != nil {
		return DiffInfo{}, err
	}
	out := DiffInfo{
		Path:         res.Path,
		FromVer:      0,
		ToVer:        0,
		Kind:         res.Kind,
		Plugin:       res.Plugin,
		Format:       res.Format,
		SizeFrom:     res.SizeA,
		SizeTo:       res.SizeB,
		Binary:       res.Diff.Binary || res.Kind != "text",
		IsImage:      media.IsImagePath(relPath),
		LinesAdded:   res.Diff.LinesAdded,
		LinesRemoved: res.Diff.LinesRemoved,
		Lines:        make([]DiffLineInfo, 0),
	}
	for _, hunk := range res.Diff.Hunks {
		for _, line := range hunk.Lines {
			out.Lines = append(out.Lines, DiffLineInfo{
				Op:    opName(line.Op),
				Text:  line.Text,
				OldNo: line.OldNo,
				NewNo: line.NewNo,
			})
		}
	}
	return out, nil
}

// GitRepoInfo is a linked repository for the switcher.
type GitRepoInfo struct {
	ID       int64  `json:"id"`
	RootPath string `json:"rootPath"`
	Label    string `json:"label"`
}

// ListGitRepos returns linked Git roots for the repository switcher.
func (a *App) ListGitRepos() ([]GitRepoInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	repos, err := a.client.ListGitRepos()
	if err != nil {
		return nil, err
	}
	out := make([]GitRepoInfo, 0, len(repos))
	for _, r := range repos {
		label := filepath.Base(r.RootPath)
		parent := filepath.Base(filepath.Dir(r.RootPath))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			label = parent + " / " + label
		}
		out = append(out, GitRepoInfo{ID: r.ID, RootPath: r.RootPath, Label: label})
	}
	return out, nil
}

// OutboxItemInfo is a pending network action.
type OutboxItemInfo struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Payload   string `json:"payload"`
	CreatedAt string `json:"createdAt"`
	Attempts  int    `json:"attempts"`
	LastError string `json:"lastError"`
}

// ListOutbox returns queued offline actions.
func (a *App) ListOutbox() ([]OutboxItemInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	items, err := a.client.ListOutbox()
	if err != nil {
		return nil, err
	}
	out := make([]OutboxItemInfo, 0, len(items))
	for _, it := range items {
		out = append(out, OutboxItemInfo{
			ID: it.ID, Kind: it.Kind, Payload: it.Payload,
			CreatedAt: it.CreatedAt, Attempts: it.Attempts, LastError: it.LastError,
		})
	}
	return out, nil
}

// CancelOutboxItem removes a queued action.
func (a *App) CancelOutboxItem(id int64) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.CancelOutboxItem(id)
}

// SnapshotSinceCommitInfo is a save since the current HEAD.
type SnapshotSinceCommitInfo struct {
	Path      string `json:"path"`
	Version   int    `json:"version"`
	CreatedAt string `json:"createdAt"`
	Cause     string `json:"cause"`
	Title     string `json:"title"`
}

// ListSnapshotsSinceCommit returns recent auto-saves on the current HEAD.
func (a *App) ListSnapshotsSinceCommit(repoPath string, limit int) ([]SnapshotSinceCommitInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	items, err := a.client.ListSnapshotsSinceCommit(repoPath, limit)
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotSinceCommitInfo, 0, len(items))
	for _, it := range items {
		out = append(out, SnapshotSinceCommitInfo{
			Path: it.Path, Version: it.Version, CreatedAt: it.CreatedAt,
			Cause: it.Cause, Title: it.Title,
		})
	}
	return out, nil
}

// SyncStatusInfo is the offline / last-synced indicator for the GUI.
type SyncStatusInfo struct {
	Online      bool   `json:"online"`
	LastSynced  string `json:"lastSynced"`
	OutboxCount int    `json:"outboxCount"`
	Message     string `json:"message"`
	LastError   string `json:"lastError"`
}

// GetSyncStatus returns connectivity and outbox state.
func (a *App) GetSyncStatus() (SyncStatusInfo, error) {
	if a.client == nil {
		return SyncStatusInfo{}, fmt.Errorf("app not ready")
	}
	st, err := a.client.SyncStatus()
	if err != nil {
		return SyncStatusInfo{}, err
	}
	info := SyncStatusInfo{
		Online:      st.Online,
		OutboxCount: st.OutboxCount,
		Message:     st.Message,
		LastError:   st.LastError,
	}
	if !st.LastSyncedAt.IsZero() {
		info.LastSynced = st.LastSyncedAt.Format(time.RFC3339)
	}
	return info, nil
}

// GitFetchRemote updates remote-tracking refs for path's repo (or all if empty).
func (a *App) GitFetchRemote(path string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.client.GitFetch(ctx, path)
}

// GitPushRemote pushes to origin; queues in the outbox when offline.
func (a *App) GitPushRemote(path string) (api.GitPushResult, error) {
	if a.client == nil {
		return api.GitPushResult{}, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.client.GitPush(ctx, path)
}

// GitPullRemote pulls with merge or rebase; queues when offline.
func (a *App) GitPullRemote(path, mode string) (api.GitPullResult, error) {
	if a.client == nil {
		return api.GitPullResult{}, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.client.GitPull(ctx, path, mode)
}

// HostAccountInfo is the signed-in host user for the GUI.
type HostAccountInfo struct {
	SignedIn    bool   `json:"signedIn"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	BaseURL     string `json:"baseUrl"`
	Error       string `json:"error"`
}

// GetHostAccount returns the current host session (if any).
func (a *App) GetHostAccount() (HostAccountInfo, error) {
	if a.client == nil {
		return HostAccountInfo{}, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	sess, err := a.client.HostSession(ctx)
	if err != nil {
		return HostAccountInfo{SignedIn: false, Error: err.Error()}, nil
	}
	return HostAccountInfo{
		SignedIn:    true,
		Username:    sess.User.Username,
		DisplayName: sess.User.DisplayName,
		BaseURL:     sess.BaseURL,
	}, nil
}

// HostSignIn signs in to a Strata host and stores the token in the OS keychain.
func (a *App) HostSignIn(baseURL, username, password string) (HostAccountInfo, error) {
	if a.client == nil {
		return HostAccountInfo{}, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	sess, err := a.client.HostSignIn(ctx, baseURL, username, password)
	if err != nil {
		return HostAccountInfo{}, err
	}
	return HostAccountInfo{
		SignedIn:    true,
		Username:    sess.User.Username,
		DisplayName: sess.User.DisplayName,
		BaseURL:     sess.BaseURL,
	}, nil
}

// HostRegister creates a host account and stores the session.
func (a *App) HostRegister(baseURL, username, password string) (HostAccountInfo, error) {
	if a.client == nil {
		return HostAccountInfo{}, fmt.Errorf("app not ready")
	}
	sess, err := a.client.HostRegister(a.hostCtx(), baseURL, username, password)
	if err != nil {
		return HostAccountInfo{}, err
	}
	return HostAccountInfo{
		SignedIn:    true,
		Username:    sess.User.Username,
		DisplayName: sess.User.DisplayName,
		BaseURL:     sess.BaseURL,
	}, nil
}

// HostSignOut clears the saved host session.
func (a *App) HostSignOut() error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.HostSignOut()
}

// HostProjectInfo is one hosted project for the GUI.
type HostProjectInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Description   string `json:"description"`
	CloneURL      string `json:"cloneUrl"`
	DefaultBranch string `json:"defaultBranch"`
}

// ListHostProjects returns projects for the signed-in host user.
func (a *App) ListHostProjects() ([]HostProjectInfo, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	list, err := a.client.HostListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]HostProjectInfo, 0, len(list))
	for _, p := range list {
		out = append(out, HostProjectInfo{
			ID:            p.ID,
			Name:          p.Name,
			Slug:          p.Slug,
			Description:   p.Description,
			CloneURL:      p.CloneURL,
			DefaultBranch: p.DefaultBranch,
		})
	}
	return out, nil
}

// HostCreateProject creates a project on the signed-in host.
func (a *App) HostCreateProject(name, description string) (HostProjectInfo, error) {
	if a.client == nil {
		return HostProjectInfo{}, fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	p, err := a.client.HostCreateProject(ctx, name, description)
	if err != nil {
		return HostProjectInfo{}, err
	}
	return HostProjectInfo{
		ID: p.ID, Name: p.Name, Slug: p.Slug, Description: p.Description,
		CloneURL: p.CloneURL, DefaultBranch: p.DefaultBranch,
	}, nil
}

// HostCloneProject clones a host project into destDir.
func (a *App) HostCloneProject(idOrSlug, destDir string) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.client.HostCloneProject(ctx, idOrSlug, destDir)
}

// hostCtx returns the app context, or a background context before startup.
func (a *App) hostCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// AddHostMember adds a user to a hosted project (owner only).
func (a *App) AddHostMember(slug, username string) error {
	if a.client == nil {
		return fmt.Errorf("app not ready")
	}
	return a.client.HostAddMember(a.hostCtx(), slug, username)
}

// ListHostMergeRequests returns merge requests for a project. Cached is true when offline.
func (a *App) ListHostMergeRequests(slug string) (api.HostMRList, error) {
	if a.client == nil {
		return api.HostMRList{}, fmt.Errorf("app not ready")
	}
	return a.client.HostListMRs(a.hostCtx(), slug)
}

// CreateHostMergeRequest opens a merge request from source into target.
func (a *App) CreateHostMergeRequest(slug, source, target, title, description string) (host.MergeRequest, error) {
	if a.client == nil {
		return host.MergeRequest{}, fmt.Errorf("app not ready")
	}
	return a.client.HostCreateMR(a.hostCtx(), slug, host.MRInput{
		Source: source, Target: target, Title: title, Description: description,
	})
}

// GetHostMergeRequest returns one merge request.
func (a *App) GetHostMergeRequest(slug string, number int) (host.MergeRequest, error) {
	if a.client == nil {
		return host.MergeRequest{}, fmt.Errorf("app not ready")
	}
	return a.client.HostGetMR(a.hostCtx(), slug, number)
}

// GetHostMergeRequestDiff returns the unified diff a merge request introduces.
func (a *App) GetHostMergeRequestDiff(slug string, number int) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	return a.client.HostMRDiff(a.hostCtx(), slug, number)
}

// MergeHostMergeRequest merges a merge request into its target branch.
// When squash is true, the host lands one new commit on the target instead of a merge commit.
func (a *App) MergeHostMergeRequest(slug string, number int, squash bool) (host.MergeRequest, error) {
	if a.client == nil {
		return host.MergeRequest{}, fmt.Errorf("app not ready")
	}
	return a.client.HostMergeMR(a.hostCtx(), slug, number, squash)
}

// GetHostMergeRequestConflicts lists the conflicts blocking a merge request.
func (a *App) GetHostMergeRequestConflicts(slug string, number int) (host.ConflictReport, error) {
	if a.client == nil {
		return host.ConflictReport{}, fmt.Errorf("app not ready")
	}
	return a.client.HostMRConflicts(a.hostCtx(), slug, number)
}

// ResolveHostMergeRequest sends conflict resolutions chosen in the app. The input
// must carry the source and target heads from GetHostMergeRequestConflicts.
func (a *App) ResolveHostMergeRequest(slug string, number int, input host.ResolveInput) (host.MergeRequest, error) {
	if a.client == nil {
		return host.MergeRequest{}, fmt.Errorf("app not ready")
	}
	return a.client.HostResolveMR(a.hostCtx(), slug, number, input)
}

// ListHostActivity returns recent host activity. project may be empty for all projects.
func (a *App) ListHostActivity(project string, limit int) ([]host.ActivityEvent, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	return a.client.HostListActivity(a.hostCtx(), project, limit)
}

// ListHostWorkflowRuns lists CI runs for a project. commitSHA may be empty.
func (a *App) ListHostWorkflowRuns(slug, commitSHA string) ([]host.WorkflowRun, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	return a.client.HostListRuns(a.hostCtx(), slug, commitSHA)
}

// GetHostWorkflowRun returns one CI run.
func (a *App) GetHostWorkflowRun(slug string, id int64) (host.WorkflowRun, error) {
	if a.client == nil {
		return host.WorkflowRun{}, fmt.Errorf("app not ready")
	}
	return a.client.HostGetRun(a.hostCtx(), slug, id)
}

// GetHostWorkflowRunLog returns the plain-text log for a CI run.
func (a *App) GetHostWorkflowRunLog(slug string, id int64) (string, error) {
	if a.client == nil {
		return "", fmt.Errorf("app not ready")
	}
	return a.client.HostRunLog(a.hostCtx(), slug, id)
}

// RerunHostWorkflow queues another run of the same workflow on the same commit.
func (a *App) RerunHostWorkflow(slug string, id int64) (host.WorkflowRun, error) {
	if a.client == nil {
		return host.WorkflowRun{}, fmt.Errorf("app not ready")
	}
	return a.client.HostRerun(a.hostCtx(), slug, id)
}

// ListHostMRComments returns comments on a merge request.
func (a *App) ListHostMRComments(slug string, number int) ([]host.MRComment, error) {
	if a.client == nil {
		return nil, fmt.Errorf("app not ready")
	}
	return a.client.HostListMRComments(a.hostCtx(), slug, number)
}

// AddHostMRComment posts a comment, or queues it offline (Queued = true).
func (a *App) AddHostMRComment(slug string, number int, body string) (api.HostCommentResult, error) {
	if a.client == nil {
		return api.HostCommentResult{}, fmt.Errorf("app not ready")
	}
	return a.client.HostAddMRComment(a.hostCtx(), slug, number, body)
}

// Ensure host package is linked for bindings.
var _ = host.KindStrata
