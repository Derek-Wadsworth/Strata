package hostserver

import (
	"net/http"
	"strconv"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

// routeRuns handles /v1/projects/{slug}/runs[/{id}[/log|/rerun]].
func (s *Server) routeRuns(w http.ResponseWriter, r *http.Request, slug string, rest []string) {
	switch {
	case len(rest) == 0 && r.Method == http.MethodGet:
		s.listRuns(w, r, slug)
	case len(rest) == 1 && r.Method == http.MethodGet:
		s.getRun(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "log" && r.Method == http.MethodGet:
		s.getRunLog(w, r, slug, rest[0])
	case len(rest) == 2 && rest[1] == "rerun" && r.Method == http.MethodPost:
		s.rerun(w, r, slug, rest[0])
	default:
		writeErr(w, http.StatusNotFound, "", "not found")
	}
}

func parseRunID(w http.ResponseWriter, raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "", "run id must be a positive integer")
		return 0, false
	}
	return id, true
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request, slug string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	commit := r.URL.Query().Get("commit")
	list, err := s.db.listRuns(p.ID, commit, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if list == nil {
		list = []host.WorkflowRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": list})
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request, slug, rawID string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	id, ok := parseRunID(w, rawID)
	if !ok {
		return
	}
	run, err := s.db.getRun(p.ID, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "run not found")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) getRunLog(w http.ResponseWriter, r *http.Request, slug, rawID string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	id, ok := parseRunID(w, rawID)
	if !ok {
		return
	}
	log, err := s.db.getRunLog(p.ID, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "run not found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(log))
}

func (s *Server) rerun(w http.ResponseWriter, r *http.Request, slug, rawID string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	id, ok := parseRunID(w, rawID)
	if !ok {
		return
	}
	prev, err := s.db.getRun(p.ID, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "run not found")
		return
	}
	run, err := s.db.createRun(p.ID, prev.Workflow, prev.Event, prev.Ref, prev.CommitSHA, prev.Required)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if s.runner != nil {
		s.runner.kick()
	}
	writeJSON(w, http.StatusCreated, run)
}
