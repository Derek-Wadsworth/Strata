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

// Server is an HTTP API for auth + projects.
type Server struct {
	opts  Options
	mu    sync.Mutex
	db    *store
	http  *http.Server
	ready chan struct{}
}

// New creates a server; call ListenAndServe or Start.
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
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/auth/register", s.handleRegister)
	mux.HandleFunc("/v1/auth/login", s.handleLogin)
	mux.HandleFunc("/v1/me", s.handleMe)
	mux.HandleFunc("/v1/projects", s.handleProjects)
	mux.HandleFunc("/v1/projects/", s.handleProjectByID)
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
	return s.http.Serve(ln)
}

// Shutdown stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.http == nil {
		return nil
	}
	err := s.http.Shutdown(ctx)
	_ = s.db.close()
	return err
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		http.Error(w, "username and password required", http.StatusBadRequest)
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}
	u, err := s.db.createUser(req.Username, hashPassword(req.Password), req.DisplayName)
	if err != nil {
		if errors.Is(err, host.ErrAlreadyExists) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "user exists"})
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	token, err := s.db.createToken(u.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "user": u})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	u, hash, err := s.db.userByUsername(strings.TrimSpace(req.Username))
	if err != nil || hash != hashPassword(req.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}
	token, err := s.db.createToken(u.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": u})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, err := s.userFromAuth(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	u, err := s.userFromAuth(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		list, err := s.db.listProjects(u.ID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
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
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			http.Error(w, "name required", http.StatusBadRequest)
			return
		}
		slug := slugify(req.Name)
		repoDir := filepath.Join(s.opts.DataDir, "repos", slug+".git")
		if err := initBareRepo(repoDir); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		p, err := s.db.createProject(u.ID, req.Name, slug, req.Description)
		if err != nil {
			_ = os.RemoveAll(repoDir)
			if errors.Is(err, host.ErrAlreadyExists) {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "project exists"})
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		p.CloneURL = s.cloneURL(slug)
		writeJSON(w, http.StatusCreated, p)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleProjectByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, err := s.userFromAuth(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/projects/")
	id = strings.Trim(id, "/")
	p, err := s.db.getProject(u.ID, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	p.CloneURL = s.cloneURL(p.Slug)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) userFromAuth(r *http.Request) (host.User, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return host.User{}, host.ErrUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	return s.db.userByToken(token)
}

func (s *Server) cloneURL(slug string) string {
	// Local bare repo path — git clone works without a web UI.
	path := filepath.Join(s.opts.DataDir, "repos", slug+".git")
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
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
