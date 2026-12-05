package hostserver

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/Derek-Wadsworth/Strata/internal/host"
)

// recordActivity writes a feed event. Failures are ignored so activity never blocks the main action.
func (s *Server) recordActivity(projectID, kind, actor, summary, ref, commitSHA string) {
	_ = s.db.addActivity(projectID, kind, actor, summary, ref, commitSHA)
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
		return
	}
	user, err := s.userFromAuth(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "", "unauthorized")
		return
	}
	ids, err := s.db.memberProjectIDs(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := s.db.listActivity(ids, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if list == nil {
		list = []host.ActivityEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

func (s *Server) projectActivity(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "", "method not allowed")
		return
	}
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	list, err := s.db.listActivity([]string{p.ID}, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if list == nil {
		list = []host.ActivityEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

func pushSummary(branch, commit string) string {
	return fmt.Sprintf("pushed to %s (%s)", branch, shortSHA(commit))
}
