package tracker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/diff"
	"github.com/Derek-Wadsworth/Strata/internal/filetype"
	"github.com/Derek-Wadsworth/Strata/internal/imagediff"
	"github.com/Derek-Wadsworth/Strata/internal/stats"
	"github.com/Derek-Wadsworth/Strata/internal/store"
	"github.com/Derek-Wadsworth/Strata/internal/watcher"
)

// Sentinel errors for snapshot handling.
var (
	ErrMissing  = errors.New("tracked file is missing")
	ErrTooLarge = errors.New("file exceeds configured size limit")
)

// Options configures tracker behavior.
type Options struct {
	Debounce     time.Duration
	MaxFileBytes int64 // 0 means no limit
	Log          *slog.Logger
}

// Tracker ties the database, snapshot store, and file watcher together.
type Tracker struct {
	db           *db.DB
	store        *store.Store
	debounce     time.Duration
	maxFileBytes int64
	log          *slog.Logger
	imgCache     *imagediff.Cache
	watchPause   atomic.Int32

	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// New creates a Tracker. The caller owns db lifetime (Close).
func New(database *db.DB, snapshots *store.Store, opts Options) *Tracker {
	if opts.Debounce <= 0 {
		opts.Debounce = watcher.DefaultDebounce
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Tracker{
		db:           database,
		store:        snapshots,
		debounce:     opts.Debounce,
		maxFileBytes: opts.MaxFileBytes,
		log:          opts.Log,
		imgCache:     imagediff.NewCache(64),
		subs:         make(map[chan Event]struct{}),
	}
}

// ListedFile is a tracked file with a version count for display.
type ListedFile struct {
	Path         string
	VersionCount int
	AddedAt      time.Time
	Missing      bool
}

// Add registers path, snapshots it immediately as a new version, and returns
// the version number (1-based count for that file).
func (t *Tracker) Add(path string) (versionNum int, err error) {
	abs, err := absExistingFile(path)
	if err != nil {
		return 0, err
	}

	info, err := os.Stat(abs)
	if err != nil {
		return 0, fmt.Errorf("stat file: %w", err)
	}
	if err := t.checkSize(info.Size()); err != nil {
		return 0, err
	}

	fileID, err := t.db.UpsertActiveFile(abs, time.Now())
	if err != nil {
		return 0, err
	}

	hash, err := t.store.Save(abs)
	if err != nil {
		return 0, fmt.Errorf("snapshot: %w", err)
	}

	added, removed := t.lineStatsAgainstLatest(fileID, hash)
	meta, err := t.metaForUserSave(fileID, abs)
	if err != nil {
		return 0, err
	}
	if _, err := t.db.InsertVersion(fileID, hash, info.Size(), time.Now(), added, removed, meta); err != nil {
		return 0, err
	}

	n, err := t.db.CountVersions(fileID)
	if err != nil {
		return 0, err
	}
	t.emitVersionCreated(abs, n)
	return n, nil
}

// List returns active tracked files.
func (t *Tracker) List() ([]ListedFile, error) {
	files, err := t.db.ListActiveFiles()
	if err != nil {
		return nil, err
	}
	out := make([]ListedFile, 0, len(files))
	for _, f := range files {
		n, err := t.db.CountVersions(f.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, ListedFile{
			Path:         f.Path,
			VersionCount: n,
			AddedAt:      f.AddedAt,
			Missing:      f.Missing,
		})
	}
	return out, nil
}

// Remove stops tracking path but keeps its version history.
func (t *Tracker) Remove(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	return t.db.DeactivateFile(abs)
}

// SnapshotResult describes what happened after a save.
type SnapshotResult struct {
	Path       string
	Hash       string
	VersionNum int
	Skipped    bool
	TooLarge   bool
	Missing    bool
}

// SnapshotIfChanged stores a new version when content differs from the latest.
func (t *Tracker) SnapshotIfChanged(path string) (SnapshotResult, error) {
	return t.snapshotIfChangedWithCause(path, db.CauseSave)
}

func (t *Tracker) snapshotIfChangedWithCause(path, cause string) (SnapshotResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("resolve path: %w", err)
	}
	if t.watchingPaused() && cause == db.CauseSave {
		n := 0
		if f, err := t.db.GetActiveFileByPath(abs); err == nil {
			n, _ = t.db.CountVersions(f.ID)
		}
		return SnapshotResult{Path: abs, VersionNum: n, Skipped: true}, nil
	}

	f, err := t.db.GetActiveFileByPath(abs)
	if err != nil {
		return SnapshotResult{}, err
	}

	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			_ = t.db.SetMissing(abs, true)
			return SnapshotResult{Path: abs, Missing: true, Skipped: true}, fmt.Errorf("%w: %s", ErrMissing, abs)
		}
		return SnapshotResult{}, fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return SnapshotResult{}, fmt.Errorf("path is a directory: %s", abs)
	}
	if err := t.checkSize(info.Size()); err != nil {
		t.log.Warn("skipping oversized file", "path", abs, "size", info.Size(), "limit", t.maxFileBytes)
		return SnapshotResult{Path: abs, TooLarge: true, Skipped: true}, err
	}

	hash, err := t.store.Save(abs)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot: %w", err)
	}

	if f.Missing {
		_ = t.db.SetMissing(abs, false)
	}

	latest, ok, err := t.db.LatestVersion(f.ID)
	if err != nil {
		return SnapshotResult{}, err
	}
	if ok && latest.Hash == hash {
		n, err := t.db.CountVersions(f.ID)
		if err != nil {
			return SnapshotResult{}, err
		}
		return SnapshotResult{Path: abs, Hash: hash, VersionNum: n, Skipped: true}, nil
	}

	var added, removed *int
	if ok {
		added, removed = t.lineStats(latest.Hash, hash)
	}
	meta, err := t.metaForUserSave(f.ID, abs)
	if err != nil {
		return SnapshotResult{}, err
	}
	if cause != "" {
		meta.Cause = cause
	}
	if _, err := t.db.InsertVersion(f.ID, hash, info.Size(), time.Now(), added, removed, meta); err != nil {
		return SnapshotResult{}, err
	}
	n, err := t.db.CountVersions(f.ID)
	if err != nil {
		return SnapshotResult{}, err
	}
	res := SnapshotResult{Path: abs, Hash: hash, VersionNum: n, Skipped: false}
	t.emitVersionCreated(abs, n)
	return res, nil
}

// CatchUp compares each active file to its latest version and records changes
// that happened while Strata was not running.
func (t *Tracker) CatchUp() ([]SnapshotResult, error) {
	files, err := t.db.ListActiveFiles()
	if err != nil {
		return nil, err
	}
	var out []SnapshotResult
	for _, f := range files {
		res, err := t.SnapshotIfChanged(f.Path)
		if err != nil {
			if errors.Is(err, ErrMissing) || errors.Is(err, ErrTooLarge) {
				t.log.Info("catch-up skipped", "path", f.Path, "err", err)
				out = append(out, res)
				continue
			}
			return out, err
		}
		if !res.Skipped {
			t.log.Info("catch-up recorded version", "path", res.Path, "version", res.VersionNum)
		}
		out = append(out, res)
	}
	return out, nil
}

// Run watches all active files until ctx is cancelled.
// onVersion is called when a new version is recorded (not when skipped).
func (t *Tracker) Run(ctx context.Context, onVersion func(SnapshotResult)) error {
	files, err := t.db.ListActiveFiles()
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no tracked files; use: strata add <file>")
	}
	if onVersion == nil {
		onVersion = func(SnapshotResult) {}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	for _, f := range files {
		wg.Add(1)
		go func(path string) {
			defer wg.Done()
			// Parent dir may be missing; retry is out of scope — mark missing and exit this watch.
			if _, err := os.Stat(filepath.Dir(path)); err != nil {
				t.log.Warn("parent directory unavailable", "path", path, "err", err)
				_ = t.db.SetMissing(path, true)
				return
			}
			err := watcher.Watch(ctx, path, t.debounce, func(changed string) {
				res, err := t.SnapshotIfChanged(changed)
				if err != nil {
					if errors.Is(err, ErrMissing) || errors.Is(err, ErrTooLarge) {
						return
					}
					t.log.Error("snapshot failed", "path", changed, "err", err)
					return
				}
				if !res.Skipped {
					onVersion(res)
				}
			})
			if err != nil && ctx.Err() == nil {
				t.log.Warn("watcher stopped", "path", path, "err", err)
				_ = t.db.SetMissing(path, true)
			}
		}(f.Path)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-ctx.Done():
		<-done
		return nil
	case <-done:
		return nil
	}
}

func (t *Tracker) checkSize(size int64) error {
	if t.maxFileBytes > 0 && size > t.maxFileBytes {
		return fmt.Errorf("%w (%d > %d)", ErrTooLarge, size, t.maxFileBytes)
	}
	return nil
}

// HistoryEntry is one version in a file's timeline.
type HistoryEntry struct {
	Number       int
	CreatedAt    time.Time
	Size         int64
	Hash         string
	LinesAdded   *int
	LinesRemoved *int
	Branch       string
	BaseCommit   string
	Cause        string
	Title        string
}

// History lists versions for path, oldest first as version 1, 2, ...
func (t *Tracker) History(path string) ([]HistoryEntry, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return nil, err
	}
	versions, err := t.db.ListVersions(f.ID)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryEntry, 0, len(versions))
	for i, v := range versions {
		out = append(out, HistoryEntry{
			Number:       i + 1,
			CreatedAt:    v.CreatedAt,
			Size:         v.Size,
			Hash:         v.Hash,
			LinesAdded:   v.LinesAdded,
			LinesRemoved: v.LinesRemoved,
			Branch:       v.Branch,
			BaseCommit:   v.BaseCommit,
			Cause:        v.Cause,
			Title:        v.Title,
		})
	}
	return out, nil
}

// metaForUserSave builds metadata for an ordinary edit snapshot.
// When path is inside a Git repo, branch/base_commit come from Git.
// Otherwise branch stays empty (linear history), unless a legacy Strata
// branch other than "main" is checked out in the UI.
func (t *Tracker) metaForUserSave(fileID int64, path string) (db.VersionMeta, error) {
	branch, err := t.db.CurrentBranch(fileID)
	if err != nil {
		return db.VersionMeta{}, err
	}
	if branch == "main" {
		branch = ""
	}
	meta := db.VersionMeta{Branch: branch, Cause: db.CauseSave}
	return t.enrichMetaWithGit(path, meta), nil
}

// RecordGitSnapshot stores a version produced by a Git operation (checkout/pull/merge).
// These are excluded from "your work" stats. Used by Milestone 18+.
func (t *Tracker) RecordGitSnapshot(path string, cause, gitBranch, baseCommit string) (SnapshotResult, error) {
	switch cause {
	case db.CauseGitCheckout, db.CauseGitPull, db.CauseGitMerge:
	default:
		return SnapshotResult{}, fmt.Errorf("invalid git cause %q", cause)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("resolve path: %w", err)
	}
	f, err := t.db.GetActiveFileByPath(abs)
	if err != nil {
		return SnapshotResult{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("stat file: %w", err)
	}
	hash, err := t.store.Save(abs)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot: %w", err)
	}
	latest, ok, err := t.db.LatestVersion(f.ID)
	if err != nil {
		return SnapshotResult{}, err
	}
	if ok && latest.Hash == hash {
		n, err := t.db.CountVersions(f.ID)
		if err != nil {
			return SnapshotResult{}, err
		}
		return SnapshotResult{Path: abs, Hash: hash, VersionNum: n, Skipped: true}, nil
	}
	var added, removed *int
	if ok {
		added, removed = t.lineStats(latest.Hash, hash)
	}
	meta := db.VersionMeta{
		Branch:     gitBranch,
		BaseCommit: baseCommit,
		Cause:      cause,
	}
	if _, err := t.db.InsertVersion(f.ID, hash, info.Size(), time.Now(), added, removed, meta); err != nil {
		return SnapshotResult{}, err
	}
	n, err := t.db.CountVersions(f.ID)
	if err != nil {
		return SnapshotResult{}, err
	}
	t.emitVersionCreated(abs, n)
	return SnapshotResult{Path: abs, Hash: hash, VersionNum: n}, nil
}

// BranchInfo is a named branch for a tracked file.
type BranchInfo struct {
	Name        string
	FromVersion int
	CreatedAt   time.Time
	Current     bool
}

// ListBranches returns branches for path with the current branch marked.
func (t *Tracker) ListBranches(path string) ([]BranchInfo, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return nil, err
	}
	branches, err := t.db.ListBranches(f.ID)
	if err != nil {
		return nil, err
	}
	cur, err := t.db.CurrentBranch(f.ID)
	if err != nil {
		return nil, err
	}
	out := make([]BranchInfo, 0, len(branches))
	for _, b := range branches {
		out = append(out, BranchInfo{
			Name:        b.Name,
			FromVersion: b.FromVersion,
			CreatedAt:   b.CreatedAt,
			Current:     b.Name == cur,
		})
	}
	return out, nil
}

// CurrentBranch returns the checked-out branch for path.
func (t *Tracker) CurrentBranch(path string) (string, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return "", err
	}
	return t.db.CurrentBranch(f.ID)
}

// CheckoutBranch switches the checked-out branch for path.
func (t *Tracker) CheckoutBranch(path, name string) error {
	f, err := t.fileByPath(path)
	if err != nil {
		return err
	}
	return t.db.SetCurrentBranch(f.ID, name)
}

// CreateBranch forks a branch from a version and checks it out.
func (t *Tracker) CreateBranch(path, name string, fromVersion int) (BranchInfo, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return BranchInfo{}, err
	}
	b, err := t.db.CreateBranch(f.ID, name, fromVersion)
	if err != nil {
		return BranchInfo{}, err
	}
	return BranchInfo{
		Name:        b.Name,
		FromVersion: b.FromVersion,
		CreatedAt:   b.CreatedAt,
		Current:     true,
	}, nil
}

// SetVersionTitle sets or clears a version's display title.
func (t *Tracker) SetVersionTitle(path string, versionNum int, title string) error {
	f, err := t.fileByPath(path)
	if err != nil {
		return err
	}
	return t.db.SetVersionTitle(f.ID, versionNum, title)
}

// DiffResult is a compare between two versions of a tracked file.
type DiffResult struct {
	Path    string
	FromVer int
	ToVer   int
	Kind    string // text | image | generic
	Plugin  string
	Format  string
	SizeA   int64
	SizeB   int64
	Diff    diff.Result
}

// PreviewResult is metadata for a single version via the file-type registry.
type PreviewResult struct {
	Path       string
	Version    int
	Hash       string
	CreatedAt  time.Time
	Kind       string
	Plugin     string
	Format     string
	Size       int64
	TextSample string
}

// Diff compares two versions of path.
// If fromVer and toVer are both 0, compares previous vs latest.
func (t *Tracker) Diff(path string, fromVer, toVer int) (DiffResult, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return DiffResult{}, err
	}

	n, err := t.db.CountVersions(f.ID)
	if err != nil {
		return DiffResult{}, err
	}
	if fromVer == 0 && toVer == 0 {
		if n < 2 {
			return DiffResult{}, fmt.Errorf("need at least 2 versions to diff; got %d", n)
		}
		fromVer, toVer = n-1, n
	} else if fromVer == 0 || toVer == 0 {
		return DiffResult{}, fmt.Errorf("both versions are required (got %d and %d)", fromVer, toVer)
	}

	oldVer, err := t.db.VersionByNumber(f.ID, fromVer)
	if err != nil {
		return DiffResult{}, err
	}
	newVer, err := t.db.VersionByNumber(f.ID, toVer)
	if err != nil {
		return DiffResult{}, err
	}

	oldData, err := t.store.Load(oldVer.Hash)
	if err != nil {
		return DiffResult{}, fmt.Errorf("load version %d: %w", fromVer, err)
	}
	newData, err := t.store.Load(newVer.Hash)
	if err != nil {
		return DiffResult{}, fmt.Errorf("load version %d: %w", toVer, err)
	}

	ft, err := filetype.Default().Diff(f.Path, oldData, newData)
	if err != nil {
		return DiffResult{}, err
	}
	return DiffResult{
		Path:    f.Path,
		FromVer: fromVer,
		ToVer:   toVer,
		Kind:    string(ft.Kind),
		Plugin:  ft.Plugin,
		Format:  ft.Format,
		SizeA:   ft.SizeA,
		SizeB:   ft.SizeB,
		Diff:    ft.TextDiff(),
	}, nil
}

// AnalyzeImageDiff compares two image versions with sensitivity 0–100.
// Results are cached by content hash and sensitivity.
func (t *Tracker) AnalyzeImageDiff(path string, fromVer, toVer, sensitivity int) (imagediff.Analysis, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return imagediff.Analysis{}, err
	}
	oldVer, err := t.db.VersionByNumber(f.ID, fromVer)
	if err != nil {
		return imagediff.Analysis{}, err
	}
	newVer, err := t.db.VersionByNumber(f.ID, toVer)
	if err != nil {
		return imagediff.Analysis{}, err
	}
	if cached, ok := t.imgCache.Get(oldVer.Hash, newVer.Hash, sensitivity); ok {
		return cached, nil
	}
	oldData, err := t.store.Load(oldVer.Hash)
	if err != nil {
		return imagediff.Analysis{}, fmt.Errorf("load version %d: %w", fromVer, err)
	}
	newData, err := t.store.Load(newVer.Hash)
	if err != nil {
		return imagediff.Analysis{}, fmt.Errorf("load version %d: %w", toVer, err)
	}
	analysis, err := imagediff.Analyze(oldData, newData, sensitivity)
	if err != nil {
		return imagediff.Analysis{}, err
	}
	t.imgCache.Put(oldVer.Hash, newVer.Hash, sensitivity, analysis)
	return analysis, nil
}

// Preview returns file-type metadata for a 1-based version.
func (t *Tracker) Preview(path string, versionNum int) (PreviewResult, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return PreviewResult{}, err
	}
	v, err := t.db.VersionByNumber(f.ID, versionNum)
	if err != nil {
		return PreviewResult{}, err
	}
	data, err := t.store.Load(v.Hash)
	if err != nil {
		return PreviewResult{}, fmt.Errorf("load version %d: %w", versionNum, err)
	}
	prev, err := filetype.Default().Preview(f.Path, data)
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{
		Path:       f.Path,
		Version:    versionNum,
		Hash:       v.Hash,
		CreatedAt:  v.CreatedAt,
		Kind:       string(prev.Kind),
		Plugin:     prev.Plugin,
		Format:     prev.Format,
		Size:       prev.Size,
		TextSample: prev.TextSample,
	}, nil
}

func (t *Tracker) lineStatsAgainstLatest(fileID int64, newHash string) (added, removed *int) {
	latest, ok, err := t.db.LatestVersion(fileID)
	if err != nil || !ok {
		return nil, nil
	}
	return t.lineStats(latest.Hash, newHash)
}

func (t *Tracker) lineStats(oldHash, newHash string) (added, removed *int) {
	oldData, err := t.store.Load(oldHash)
	if err != nil {
		return nil, nil
	}
	newData, err := t.store.Load(newHash)
	if err != nil {
		return nil, nil
	}
	ft, err := filetype.Default().Diff("", oldData, newData)
	if err != nil || ft.Kind != filetype.KindText {
		return nil, nil
	}
	a, r := ft.LinesAdded, ft.LinesRemoved
	return &a, &r
}

// Show returns the content of a 1-based version.
func (t *Tracker) Show(path string, versionNum int) ([]byte, error) {
	f, err := t.fileByPath(path)
	if err != nil {
		return nil, err
	}
	v, err := t.db.VersionByNumber(f.ID, versionNum)
	if err != nil {
		return nil, err
	}
	data, err := t.store.Load(v.Hash)
	if err != nil {
		return nil, fmt.Errorf("load version %d: %w", versionNum, err)
	}
	return data, nil
}

// RestoreResult describes a successful restore.
type RestoreResult struct {
	Path             string
	RestoredVersion  int
	SafetyVersionNum int  // new version of pre-restore content, if one was created
	CreatedSafetyNet bool // true when current content was snapshotted before overwrite
}

// Restore writes versionNum back to path. Current on-disk content is snapshotted
// first (when it differs) so the restore itself is undoable.
func (t *Tracker) Restore(path string, versionNum int) (RestoreResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("resolve path: %w", err)
	}
	f, err := t.db.GetFileByPath(abs)
	if err != nil {
		return RestoreResult{}, err
	}

	v, err := t.db.VersionByNumber(f.ID, versionNum)
	if err != nil {
		return RestoreResult{}, err
	}

	result := RestoreResult{Path: abs, RestoredVersion: versionNum}
	if _, statErr := os.Stat(abs); statErr == nil && f.Active {
		pre, err := t.snapshotIfChangedWithCause(abs, db.CauseRestore)
		if err != nil {
			return RestoreResult{}, fmt.Errorf("snapshot before restore: %w", err)
		}
		if !pre.Skipped {
			result.CreatedSafetyNet = true
			result.SafetyVersionNum = pre.VersionNum
		}
	}

	data, err := t.store.Load(v.Hash)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("load version %d: %w", versionNum, err)
	}
	if err := writeFileAtomic(abs, data); err != nil {
		return RestoreResult{}, err
	}
	return result, nil
}

// Export writes versionNum's content to dest (does not modify the tracked file).
func (t *Tracker) Export(path string, versionNum int, dest string) error {
	data, err := t.Show(path, versionNum)
	if err != nil {
		return err
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return fmt.Errorf("resolve dest: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absDest), 0o755); err != nil {
		return fmt.Errorf("create dest dir: %w", err)
	}
	return writeFileAtomic(absDest, data)
}

// Dashboard returns aggregate editing statistics for active tracked files.
func (t *Tracker) Dashboard() (stats.Dashboard, error) {
	rows, err := t.db.ListActiveVersionEvents()
	if err != nil {
		return stats.Dashboard{}, err
	}
	events := make([]stats.Event, 0, len(rows))
	for _, r := range rows {
		ev := stats.Event{
			Path:      r.Path,
			Size:      r.Size,
			CreatedAt: r.CreatedAt,
		}
		if r.LinesAdded != nil && r.LinesRemoved != nil {
			ev.HasLineStats = true
			ev.LinesAdded = *r.LinesAdded
			ev.LinesRemoved = *r.LinesRemoved
		}
		events = append(events, ev)
	}
	return stats.BuildDashboard(events, stats.DefaultSessionGap), nil
}

func (t *Tracker) fileByPath(path string) (db.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return db.File{}, fmt.Errorf("resolve path: %w", err)
	}
	return t.db.GetFileByPath(abs)
}

func absExistingFile(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("path is a directory: %s", abs)
	}
	return abs, nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".strata-restore-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
