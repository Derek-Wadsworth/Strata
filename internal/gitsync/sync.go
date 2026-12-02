// Package gitsync runs background fetch, push/pull, and offline outbox replay.
package gitsync

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Derek-Wadsworth/Strata/internal/db"
	"github.com/Derek-Wadsworth/Strata/internal/gitx"
)

const (
	defaultInterval = 45 * time.Second
	minBackoff      = 30 * time.Second
	maxBackoff      = 10 * time.Minute
)

// PauseFunc pauses/resumes the file watcher around working-tree rewrites.
type PauseFunc func()
type ResumeFunc func()

// AfterPullFunc runs after a successful pull (e.g. tag Strata snapshots).
type AfterPullFunc func(root string)

// Options configures the sync loop.
type Options struct {
	Interval  time.Duration
	Log       *slog.Logger
	Pause     PauseFunc
	Resume    ResumeFunc
	AfterPull AfterPullFunc
	Now       func() time.Time
}

// Status is a snapshot of connectivity and pending work.
type Status struct {
	Online       bool      `json:"online"`
	LastSyncedAt time.Time `json:"lastSyncedAt"`
	LastError    string    `json:"lastError"`
	OutboxCount  int       `json:"outboxCount"`
	Message      string    `json:"message"`
}

// Service fetches remotes, queues offline actions, and replays the outbox.
type Service struct {
	db        *db.DB
	log       *slog.Logger
	pause     PauseFunc
	resume    ResumeFunc
	afterPull AfterPullFunc
	now       func() time.Time
	base      time.Duration

	handlersMu sync.Mutex
	handlers   map[string]func(payload string) error

	mu           sync.Mutex
	online       bool
	lastSynced   time.Time
	lastError    string
	backoff      time.Duration
	nextFetchAt  time.Time
	knownOffline bool // true after a failed network probe
}

// New creates a sync service. Call Run in a goroutine.
func New(database *db.DB, opts Options) *Service {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = defaultInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{
		db:        database,
		log:       opts.Log,
		pause:     opts.Pause,
		resume:    opts.Resume,
		afterPull: opts.AfterPull,
		now:       opts.Now,
		base:      opts.Interval,
		online:    true, // optimistic until a request fails
		handlers:  map[string]func(payload string) error{},
	}
}

// RegisterHandler sets the replay function for a non-Git outbox kind (e.g. host comments).
// The handler must be idempotent: it may run again after a crash mid-replay.
func (s *Service) RegisterHandler(kind string, fn func(payload string) error) {
	s.handlersMu.Lock()
	defer s.handlersMu.Unlock()
	s.handlers[kind] = fn
}

// Status returns the current sync indicator state.
func (s *Service) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.db.CountOutbox()
	if err != nil {
		return Status{}, err
	}
	st := Status{
		Online:       s.online,
		LastSyncedAt: s.lastSynced,
		LastError:    s.lastError,
		OutboxCount:  n,
	}
	st.Message = formatStatus(st, s.now())
	return st, nil
}

func formatStatus(st Status, now time.Time) string {
	parts := []string{}
	if !st.Online {
		parts = append(parts, "Offline")
	} else if st.LastSyncedAt.IsZero() {
		parts = append(parts, "Sync pending")
	} else {
		ago := now.Sub(st.LastSyncedAt).Round(time.Minute)
		if ago < time.Minute {
			parts = append(parts, "Synced just now")
		} else if ago < time.Hour {
			m := int(ago / time.Minute)
			parts = append(parts, fmt.Sprintf("Last synced %d min ago", m))
		} else {
			h := int(ago / time.Hour)
			parts = append(parts, fmt.Sprintf("Last synced %d hour%s ago", h, plural(h)))
		}
	}
	if st.OutboxCount > 0 {
		parts = append(parts, fmt.Sprintf("%d change%s waiting to send", st.OutboxCount, plural(st.OutboxCount)))
	}
	return strings.Join(parts, " · ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Run loops until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.log.Info("gitsync started")
	defer s.log.Info("gitsync stopped")
	// Kick off immediately.
	s.tick(ctx)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	due := s.now().After(s.nextFetchAt) || s.nextFetchAt.IsZero()
	s.mu.Unlock()
	if due {
		s.fetchAll(ctx)
	}
	if err := s.ReplayOutbox(ctx); err != nil {
		s.log.Debug("outbox replay", "err", err)
	}
}

func (s *Service) fetchAll(ctx context.Context) {
	repos, err := s.db.ListGitRepos()
	if err != nil {
		s.noteError(err)
		return
	}
	if len(repos) == 0 {
		s.scheduleNext(true)
		return
	}
	okAny := false
	netFail := false
	for _, repo := range repos {
		if ctx.Err() != nil {
			return
		}
		if err := gitx.Fetch(repo.RootPath); err != nil {
			if IsConnectivityError(err) {
				netFail = true
				s.noteError(err)
				continue
			}
			// Non-network (no remote configured, auth, etc.) — keep going.
			s.log.Debug("fetch", "root", repo.RootPath, "err", err)
			s.cacheRepoState(repo.RootPath)
			continue
		}
		okAny = true
		s.cacheRepoState(repo.RootPath)
	}
	if netFail && !okAny {
		s.setOnline(false)
		s.scheduleNext(false)
		return
	}
	if okAny {
		s.setOnline(true)
		s.mu.Lock()
		s.lastSynced = s.now()
		s.lastError = ""
		s.mu.Unlock()
	}
	s.scheduleNext(true)
}

func (s *Service) cacheRepoState(root string) {
	ahead, behind, err := gitx.AheadBehind(root)
	if err != nil {
		return
	}
	body, _ := json.Marshal(map[string]int{"ahead": ahead, "behind": behind})
	_ = s.db.PutRemoteCache("aheadbehind:"+root, string(body), s.now())
}

func (s *Service) scheduleNext(success bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if success {
		s.backoff = 0
		s.nextFetchAt = s.now().Add(s.base)
		return
	}
	if s.backoff == 0 {
		s.backoff = minBackoff
	} else {
		s.backoff *= 2
		if s.backoff > maxBackoff {
			s.backoff = maxBackoff
		}
	}
	s.nextFetchAt = s.now().Add(s.backoff)
}

func (s *Service) setOnline(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.online = v
	s.knownOffline = !v
}

func (s *Service) noteError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError = err.Error()
}

// FetchNow runs an immediate fetch for all linked repos (or one path inside a repo).
func (s *Service) FetchNow(ctx context.Context, path string) error {
	if path != "" {
		root, err := gitx.Root(path)
		if err != nil {
			return err
		}
		if _, err := s.db.UpsertGitRepo(root, s.now()); err != nil {
			return err
		}
		if err := gitx.Fetch(root); err != nil {
			if IsConnectivityError(err) {
				s.setOnline(false)
				s.noteError(err)
			}
			return err
		}
		s.setOnline(true)
		s.mu.Lock()
		s.lastSynced = s.now()
		s.lastError = ""
		s.mu.Unlock()
		s.cacheRepoState(root)
		return nil
	}
	s.fetchAll(ctx)
	st, _ := s.Status()
	if !st.Online && st.LastError != "" {
		return fmt.Errorf("%s", st.LastError)
	}
	return nil
}

type pushPayload struct {
	Root string `json:"root"`
}

type pullPayload struct {
	Root string `json:"root"`
	Mode string `json:"mode"` // merge | rebase
}

// Push pushes root, or queues the action when offline / network fails.
func (s *Service) Push(ctx context.Context, root string, queueIfOffline bool) (queued bool, err error) {
	root, err = gitx.Root(root)
	if err != nil {
		return false, err
	}
	if _, err := s.db.UpsertGitRepo(root, s.now()); err != nil {
		return false, err
	}
	if err := gitx.Push(root); err != nil {
		if IsConnectivityError(err) {
			s.setOnline(false)
			s.noteError(err)
			if queueIfOffline {
				payload, _ := json.Marshal(pushPayload{Root: root})
				if _, qerr := s.db.EnqueueOutbox(db.OutboxPush, string(payload), s.now()); qerr != nil {
					return false, qerr
				}
				return true, nil
			}
		}
		return false, err
	}
	s.setOnline(true)
	s.mu.Lock()
	s.lastSynced = s.now()
	s.lastError = ""
	s.mu.Unlock()
	return false, nil
}

// Pull pulls into root (merge or rebase). Queues when offline if requested.
func (s *Service) Pull(ctx context.Context, root string, mode gitx.PullMode, queueIfOffline bool) (queued bool, err error) {
	root, err = gitx.Root(root)
	if err != nil {
		return false, err
	}
	if _, err := s.db.UpsertGitRepo(root, s.now()); err != nil {
		return false, err
	}
	if s.pause != nil {
		s.pause()
		defer s.resume()
	}
	if err := gitx.Pull(root, mode); err != nil {
		if IsConnectivityError(err) {
			s.setOnline(false)
			s.noteError(err)
			if queueIfOffline {
				payload, _ := json.Marshal(pullPayload{Root: root, Mode: string(mode)})
				if _, qerr := s.db.EnqueueOutbox(db.OutboxPull, string(payload), s.now()); qerr != nil {
					return false, qerr
				}
				return true, nil
			}
		}
		return false, err
	}
	s.setOnline(true)
	s.mu.Lock()
	s.lastSynced = s.now()
	s.lastError = ""
	s.mu.Unlock()
	if s.afterPull != nil {
		s.afterPull(root)
	}
	return false, nil
}

// EnqueuePush queues a push without attempting it (for tests / explicit offline).
func (s *Service) EnqueuePush(root string) (int64, error) {
	root, err := gitx.Root(root)
	if err != nil {
		return 0, err
	}
	payload, _ := json.Marshal(pushPayload{Root: root})
	return s.db.EnqueueOutbox(db.OutboxPush, string(payload), s.now())
}

// ReplayOutbox attempts every pending action. Safe to call repeatedly.
func (s *Service) ReplayOutbox(ctx context.Context) error {
	items, err := s.db.ListOutbox()
	if err != nil {
		return err
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.replayOne(item); err != nil {
			if IsConnectivityError(err) {
				s.setOnline(false)
				s.noteError(err)
				_ = s.db.MarkOutboxAttempt(item.ID, err.Error())
				return err // stop; still offline
			}
			_ = s.db.MarkOutboxAttempt(item.ID, err.Error())
			s.log.Warn("outbox item failed", "id", item.ID, "kind", item.Kind, "err", err)
			continue
		}
		if err := s.db.DeleteOutbox(item.ID); err != nil {
			return err
		}
		s.setOnline(true)
	}
	return nil
}

func (s *Service) replayOne(item db.OutboxItem) error {
	switch item.Kind {
	case db.OutboxPush:
		var p pushPayload
		if err := json.Unmarshal([]byte(item.Payload), &p); err != nil {
			return err
		}
		return gitx.Push(p.Root)
	case db.OutboxPull:
		var p pullPayload
		if err := json.Unmarshal([]byte(item.Payload), &p); err != nil {
			return err
		}
		mode := gitx.PullMode(p.Mode)
		if mode == "" {
			mode = gitx.PullMerge
		}
		if s.pause != nil {
			s.pause()
			defer s.resume()
		}
		if err := gitx.Pull(p.Root, mode); err != nil {
			return err
		}
		if s.afterPull != nil {
			s.afterPull(p.Root)
		}
		return nil
	default:
		s.handlersMu.Lock()
		fn := s.handlers[item.Kind]
		s.handlersMu.Unlock()
		if fn == nil {
			return fmt.Errorf("unknown outbox kind %q", item.Kind)
		}
		return fn(item.Payload)
	}
}

// IsConnectivityError reports whether err looks like a network failure.
// Connectivity is inferred from failed git requests, not the OS online flag.
func IsConnectivityError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	needles := []string{
		"could not resolve host",
		"unable to access",
		"failed to connect",
		"connection refused",
		"network is unreachable",
		"no route to host",
		"timed out",
		"timeout",
		"temporary failure in name resolution",
		"name or service not known",
		"could not read from remote",
		"ssl_error",
		"tls handshake",
		"remote end hung up",
		"operation timed out",
		"connection reset",
		"errno 110",
		"errno 111",
		"errno 101",
		// Windows wording for refused and unreachable connections.
		"actively refused",
		"no connection could be made",
		"connectex",
		"the requested address is not valid",
		"an established connection was aborted",
		"an existing connection was forcibly closed",
		"no such host",
	}
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}
