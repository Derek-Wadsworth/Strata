// Package hostserver is an API-only Strata host for local/self-hosted use.
// There is no HTML project browser — clients are Strata desktop/CLI only.
package hostserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Derek-Wadsworth/Strata/internal/gitx"
	"github.com/Derek-Wadsworth/Strata/internal/host"
)

const defaultAddr = "127.0.0.1:7420"

// Options configures the local host.
type Options struct {
	Addr    string // default 127.0.0.1:7420
	DataDir string // users, tokens, bare repos
}

// Server is an HTTP API for auth, projects, merge requests, and workflow runs.
type Server struct {
	opts   Options
	mu     sync.Mutex
	db     *store
	http   *http.Server
	ready  chan struct{}
	runner *runner
}

// New creates a server; call ListenAndServe to start it.
func New(opts Options) (*Server, error) {
	if opts.Addr == "" {
		opts.Addr = defaultAddr
	}
	if opts.DataDir == "" {
		return nil, fmt.Errorf("hostserver: DataDir required")
	}
	if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(opts.DataDir, "repos"), 0o700); err != nil {
		return nil, err
	}
	st, err := openStore(filepath.Join(opts.DataDir, "host.db"))
	if err != nil {
		return nil, err
	}
	s := &Server{opts: opts, db: st, ready: make(chan struct{})}
	if err := os.MkdirAll(s.spoolDir(), 0o700); err != nil {
		_ = st.close()
		return nil, err
	}
	s.ensureHooks()
	s.runner = newRunner(s)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/register", s.handleRegister)
	mux.HandleFunc("/v1/auth/login", s.handleLogin)
	mux.HandleFunc("/v1/me", s.handleMe)
	mux.HandleFunc("/v1/projects", s.handleProjects)
	mux.HandleFunc("/v1/projects/", s.handleProjectRoutes)
	mux.HandleFunc("/v1/activity", s.handleActivity)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	s.http = &http.Server{Addr: opts.Addr, Handler: mux}
	return s, nil
}

// Addr returns the listen address.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opts.Addr
}

// BaseURL is the HTTP origin clients should use.
func (s *Server) BaseURL() string {
	return "http://" + s.Addr()
}

// Ready is closed once the server is listening.
func (s *Server) Ready() <-chan struct{} { return s.ready }

// ListenAndServe blocks until the server stops.
func (s *Server) ListenAndServe() error {
	ln, err := net.Listen("tcp", s.opts.Addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.opts.Addr = ln.Addr().String()
	s.http.Addr = s.opts.Addr
	s.mu.Unlock()
	select {
	case <-s.ready:
	default:
		close(s.ready)
	}
	if s.runner != nil {
		s.runner.start()
	}
	return s.http.Serve(ln)
}

// Shutdown stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.runner != nil {
		s.runner.shutdown()
	}
	if s.http == nil {
		return nil
	}
	err := s.http.Shutdown(ctx)
	_ = s.db.close()
	return err
}

// ---- auth ----

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
		return
	}
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "", "bad json")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "", "username and password required")
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}
	id, err := newID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	u, err := s.db.createUser(id, req.Username, hashPassword(req.Password), req.DisplayName)
	if err != nil {
		if errors.Is(err, host.ErrAlreadyExists) {
			writeErr(w, http.StatusConflict, "", "user exists")
			return
		}
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	token, err := s.issueToken(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "user": u})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "", "bad json")
		return
	}
	u, hash, err := s.db.userByUsername(strings.TrimSpace(req.Username))
	if err != nil || hash != hashPassword(req.Password) {
		writeErr(w, http.StatusUnauthorized, "", "invalid credentials")
		return
	}
	token, err := s.issueToken(u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
		return
	}
	u, err := s.userFromAuth(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "", "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) issueToken(userID string) (string, error) {
	tok, err := randomToken()
	if err != nil {
		return "", err
	}
	if err := s.db.createToken(tok, userID); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Server) userFromAuth(r *http.Request) (host.User, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return host.User{}, host.ErrUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	return s.db.userByToken(token)
}

// member authenticates the caller and checks they belong to the project.
// Non-members get 404 so the server does not reveal which projects exist.
func (s *Server) member(w http.ResponseWriter, r *http.Request, idOrSlug string) (host.User, host.Project, string, bool) {
	user, err := s.userFromAuth(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "", "unauthorized")
		return host.User{}, host.Project{}, "", false
	}
	p, err := s.db.projectBy(idOrSlug)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "not found")
		return host.User{}, host.Project{}, "", false
	}
	role, err := s.db.memberRole(p.ID, user.ID)
	if err != nil || role == "" {
		writeErr(w, http.StatusNotFound, "", "not found")
		return host.User{}, host.Project{}, "", false
	}
	return user, p, role, true
}

// ---- projects ----

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	user, err := s.userFromAuth(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "", "unauthorized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		list, err := s.db.listProjects(user.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "", err.Error())
			return
		}
		for i := range list {
			list[i].CloneURL = s.cloneURL(list[i].Slug)
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": list})
	case http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "", "bad json")
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			writeErr(w, http.StatusBadRequest, "", "name required")
			return
		}
		slug := slugify(req.Name)
		repoDir := s.repoPath(slug)
	if err := initBareRepo(repoDir); err != nil {
		if errors.Is(err, host.ErrAlreadyExists) {
			writeErr(w, http.StatusConflict, "", "project exists")
			return
		}
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	_ = installPostReceiveHook(repoDir, s.spoolDir(), slug)
		id, err := newID()
		if err != nil {
			_ = os.RemoveAll(repoDir)
			writeErr(w, http.StatusInternalServerError, "", err.Error())
			return
		}
		p, err := s.db.createProject(id, user.ID, req.Name, slug, req.Description)
		if err != nil {
			_ = os.RemoveAll(repoDir)
			if errors.Is(err, host.ErrAlreadyExists) {
				writeErr(w, http.StatusConflict, "", "project exists")
				return
			}
			writeErr(w, http.StatusInternalServerError, "", err.Error())
			return
		}
		p.CloneURL = s.cloneURL(slug)
		writeJSON(w, http.StatusCreated, p)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
	}
}

// handleProjectRoutes dispatches /v1/projects/{slug}[/members | /mrs/...].
func (s *Server) handleProjectRoutes(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/projects/"), "/")
	parts := strings.Split(rest, "/")
	if rest == "" || parts[0] == "" {
		writeErr(w, http.StatusNotFound, "", "not found")
		return
	}
	slug := parts[0]
	switch {
	case len(parts) == 1 && r.Method == http.MethodGet:
		s.getProject(w, r, slug)
	case len(parts) == 2 && parts[1] == "members" && r.Method == http.MethodPost:
		s.addMember(w, r, slug)
	case len(parts) == 2 && parts[1] == "activity" && r.Method == http.MethodGet:
		s.projectActivity(w, r, slug)
	case len(parts) >= 2 && parts[1] == "mrs":
		s.routeMRs(w, r, slug, parts[2:])
	case len(parts) >= 2 && parts[1] == "runs":
		s.routeRuns(w, r, slug, parts[2:])
	default:
		writeErr(w, http.StatusNotFound, "", "not found")
	}
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request, slug string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	p.CloneURL = s.cloneURL(p.Slug)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request, slug string) {
	_, p, role, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	if role != "owner" {
		writeErr(w, http.StatusForbidden, "", "only the project owner can add members")
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Username) == "" {
		writeErr(w, http.StatusBadRequest, "", "username required")
		return
	}
	uid, err := s.db.userIDByUsername(strings.TrimSpace(req.Username))
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "no such user")
		return
	}
	if err := s.db.addMember(p.ID, uid); err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": req.Username, "added": true})
}

// ---- merge requests ----

// routeMRs handles the part of the path after /mrs.
func (s *Server) routeMRs(w http.ResponseWriter, r *http.Request, slug string, rest []string) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		s.listMRs(w, r, slug)
	case len(rest) == 0 && r.Method == http.MethodPost:
		s.createMR(w, r, slug)
	case len(rest) == 1 && r.Method == http.MethodGet:
		s.getMR(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "diff" && r.Method == http.MethodGet:
		s.mrDiff(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "merge" && r.Method == http.MethodPost:
		s.mergeMR(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "conflicts" && r.Method == http.MethodGet:
		s.mrConflicts(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "resolve" && r.Method == http.MethodPost:
		s.resolveMR(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "comments" && r.Method == http.MethodGet:
		s.listComments(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "comments" && r.Method == http.MethodPost:
		s.addComment(w, r, slug, rest[0])
	default:
		writeErr(w, http.StatusNotFound, "", "not found")
	}
}

func parseNumber(w http.ResponseWriter, raw string) (int, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		writeErr(w, http.StatusBadRequest, "", "merge request number must be a positive integer")
		return 0, false
	}
	return n, true
}

func (s *Server) repoPath(slug string) string {
	return filepath.Join(s.opts.DataDir, "repos", slug+".git")
}

func (s *Server) listMRs(w http.ResponseWriter, r *http.Request, slug string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	recs, err := s.db.listMRs(p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	out := make([]host.MergeRequest, 0, len(recs))
	for _, rec := range recs {
		out = append(out, s.view(p, rec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"mergeRequests": out})
}

func (s *Server) createMR(w http.ResponseWriter, r *http.Request, slug string) {
	user, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	var req struct {
		Source      string `json:"source"`
		Target      string `json:"target"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "", "bad json")
		return
	}
	in := host.MRInput{
		Source:      strings.TrimSpace(req.Source),
		Target:      strings.TrimSpace(req.Target),
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
	}
	switch {
	case in.Title == "":
		writeErr(w, http.StatusBadRequest, "", "title required")
		return
	case in.Source == "" || in.Target == "":
		writeErr(w, http.StatusBadRequest, "", "source and target branches required")
		return
	case in.Source == in.Target:
		writeErr(w, http.StatusBadRequest, "", "source and target must differ")
		return
	}
	repo := s.repoPath(p.Slug)
	for _, b := range []string{in.Source, in.Target} {
		sha, err := branchSHA(repo, b)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "", err.Error())
			return
		}
		if sha == "" {
			writeErr(w, http.StatusUnprocessableEntity, "", fmt.Sprintf("branch %q not found on host — push it first", b))
			return
		}
	}
	number, err := s.db.createMR(p.ID, user.ID, in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	rec, err := s.db.getMR(p.ID, number)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	// Kick merge_request workflows for the source tip.
	src := ""
	if sha, err := branchSHA(s.repoPath(p.Slug), in.Source); err == nil {
		src = sha
		if src != "" {
			_, _ = s.enqueueEvent(p.ID, "merge_request", in.Source, src)
		}
	}
	s.recordActivity(p.ID, host.ActivityMROpened, user.Username,
		fmt.Sprintf("%s opened !%d: %s", user.Username, number, in.Title),
		fmt.Sprintf("!%d", number), src)
	writeJSON(w, http.StatusCreated, s.view(p, rec))
}

func (s *Server) getMR(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return
	}
	writeJSON(w, http.StatusOK, s.view(p, rec))
}

// view adds live fields (mergeable) to a stored merge request.
func (s *Server) view(p host.Project, rec mrRecord) host.MergeRequest {
	mr := rec.mr
	if mr.State == "open" {
		mr.Mergeable = s.canMerge(p, mr)
	}
	return mr
}

func (s *Server) canMerge(p host.Project, mr host.MergeRequest) bool {
	repo := s.repoPath(p.Slug)
	tgt, err := branchSHA(repo, mr.TargetBranch)
	if err != nil || tgt == "" {
		return false
	}
	src, err := branchSHA(repo, mr.SourceBranch)
	if err != nil || src == "" {
		return false
	}
	_, clean, err := mergeTree(repo, tgt, src)
	return err == nil && clean
}

func (s *Server) mrDiff(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return
	}
	repo := s.repoPath(p.Slug)
	var rangeSpec string
	if rec.mr.State == "merged" {
		// Diff what the MR introduced, even after its source branch moves on.
		rangeSpec = rec.baseSHA + ".." + rec.headSHA
	} else {
		rangeSpec = "refs/heads/" + rec.mr.TargetBranch + "...refs/heads/" + rec.mr.SourceBranch
	}
	diff, err := diffRange(repo, rangeSpec)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(diff))
}

// mergeMR merges source into target. Fast-forwards when possible, otherwise
// creates a merge commit. With {"squash":true} it always lands as one new
// commit on the target (single parent). A conflict returns 409 and leaves
// the target untouched.
func (s *Server) mergeMR(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	user, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	var req struct {
		Squash bool `json:"squash"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // empty / "{}" → squash false
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return
	}
	if rec.mr.State == "merged" {
		writeJSON(w, http.StatusOK, s.view(p, rec)) // idempotent retry
		return
	}
	if rec.mr.State != "open" {
		writeErr(w, http.StatusConflict, "mr_closed", "merge request is not open")
		return
	}

	repo := s.repoPath(p.Slug)
	src, err := branchSHA(repo, rec.mr.SourceBranch)
	if err != nil || src == "" {
		writeErr(w, http.StatusUnprocessableEntity, "", "source branch not found on host")
		return
	}
	tgt, err := branchSHA(repo, rec.mr.TargetBranch)
	if err != nil || tgt == "" {
		writeErr(w, http.StatusUnprocessableEntity, "", "target branch not found on host")
		return
	}
	if ok, msg, err := s.requiredChecksOK(p.ID, src); err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	} else if !ok {
		writeErr(w, http.StatusConflict, "checks_failed", msg)
		return
	}
	base, err := mergeBase(repo, tgt, src)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "", err.Error())
		return
	}

	result, err := s.landMerge(repo, rec, n, src, tgt, req.Squash)
	if err != nil {
		writeMergeErr(w, err)
		return
	}

	if err := s.db.markMerged(rec.id, result, base, src); err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	how := "merged"
	if req.Squash {
		how = "squash-merged"
	}
	s.recordActivity(p.ID, host.ActivityMRMerged, user.Username,
		fmt.Sprintf("%s %s !%d into %s", user.Username, how, n, rec.mr.TargetBranch),
		fmt.Sprintf("!%d", n), result)
	updated, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.view(p, updated))
}

var (
	errLandConflict = errors.New("merge_conflict")
	errLandMoved    = errors.New("target_moved")
)

// landMerge updates the target branch. When squash is true it always creates a
// single-parent commit with the merged tree (except when source is already in
// target). When squash is false it fast-forwards or creates a two-parent merge.
func (s *Server) landMerge(repo string, rec mrRecord, n int, src, tgt string, squash bool) (string, error) {
	contained, err := isAncestor(repo, src, tgt)
	if err != nil {
		return "", err
	}
	if contained {
		return tgt, nil
	}
	if squash {
		tree, clean, err := mergeTree(repo, tgt, src)
		if err != nil {
			return "", err
		}
		if !clean {
			return "", errLandConflict
		}
		msg := fmt.Sprintf("%s (!%d)", rec.mr.Title, n)
		if d := strings.TrimSpace(rec.mr.Description); d != "" {
			msg += "\n\n" + d
		}
		commit, err := commitTreeOne(repo, tree, tgt, msg)
		if err != nil {
			return "", err
		}
		if err := updateBranch(repo, rec.mr.TargetBranch, commit, tgt); err != nil {
			return "", errLandMoved
		}
		return commit, nil
	}

	fastForward, err := isAncestor(repo, tgt, src)
	if err != nil {
		return "", err
	}
	if fastForward {
		if err := updateBranch(repo, rec.mr.TargetBranch, src, tgt); err != nil {
			return "", errLandMoved
		}
		return src, nil
	}
	tree, clean, err := mergeTree(repo, tgt, src)
	if err != nil {
		return "", err
	}
	if !clean {
		return "", errLandConflict
	}
	msg := fmt.Sprintf("Merge %s into %s (!%d): %s", rec.mr.SourceBranch, rec.mr.TargetBranch, n, rec.mr.Title)
	commit, err := commitTree(repo, tree, tgt, src, msg)
	if err != nil {
		return "", err
	}
	if err := updateBranch(repo, rec.mr.TargetBranch, commit, tgt); err != nil {
		return "", errLandMoved
	}
	return commit, nil
}

func writeMergeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errLandConflict):
		writeErr(w, http.StatusConflict, "merge_conflict",
			"branches conflict; resolve in your branch, then try again")
	case errors.Is(err, errLandMoved):
		writeErr(w, http.StatusConflict, "", "target branch moved; refresh and try again")
	default:
		writeErr(w, http.StatusInternalServerError, "", err.Error())
	}
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return
	}
	list, err := s.db.listComments(rec.id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"comments": list})
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	user, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	var req struct {
		ClientID string `json:"clientId"`
		Body     string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "", "bad json")
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		writeErr(w, http.StatusBadRequest, "", "comment body required")
		return
	}
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return
	}
	cm, created, err := s.db.addComment(rec.id, user.ID, strings.TrimSpace(req.ClientID), body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if created {
		s.recordActivity(p.ID, host.ActivityMRCommented, user.Username,
			fmt.Sprintf("%s commented on !%d", user.Username, n),
			fmt.Sprintf("!%d", n), "")
	}
	writeJSON(w, http.StatusCreated, cm)
}

// ---- helpers ----

func (s *Server) cloneURL(slug string) string {
	// Local bare repo path — git clone works without a web UI.
	abs, err := filepath.Abs(s.repoPath(slug))
	if err != nil {
		return s.repoPath(slug)
	}
	return abs
}

func initBareRepo(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(dir); err == nil {
		return host.ErrAlreadyExists
	}
	if err := gitx.Available(); err != nil {
		return err
	}
	r := &gitx.Runner{}
	if _, err := r.Run("", "init", "--bare", dir); err != nil {
		return err
	}
	return nil
}

func hashPassword(pw string) string {
	sum := sha256.Sum256([]byte("strata-host-v1:" + pw))
	return hex.EncodeToString(sum[:])
}

func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func newID() (string, error) {
	tok, err := randomToken()
	if err != nil {
		return "", err
	}
	return tok[:16], nil
}

func slugify(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "project"
	}
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr sends {"error": msg, "code": code}. code is optional and lets
// clients tell apart conflicts that look alike (e.g. merge_conflict).
func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}
