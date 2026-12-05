package hostserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Derek-Wadsworth/Strata/internal/conflict"
	"github.com/Derek-Wadsworth/Strata/internal/host"
)

// Why a conflicted file is resolved as a whole instead of hunk by hunk.
const (
	reasonBinary         = "binary"
	reasonDeleteVsModify = "delete-vs-modify"
	reasonOther          = "other"
)

// conflictFile is one conflicted path with what is needed to resolve it.
type conflictFile struct {
	path      string
	merged    treeEntry          // the file in the merged tree (markers for text conflicts)
	doc       *conflict.Document // set for text conflicts
	reason    string             // set for whole-file conflicts
	target    treeEntry
	hasTarget bool
	source    treeEntry
	hasSource bool
}

// conflictState is the conflict picture for one source/target pair of heads.
type conflictState struct {
	source string
	target string
	tree   string // merged tree to build the resolution on
	files  []conflictFile
}

// loadConflicts merges source into target in memory and describes each conflicted file.
func loadConflicts(repo, source, target string) (conflictState, error) {
	tree, paths, err := mergeTreeConflicts(repo, target, source)
	if err != nil {
		return conflictState{}, err
	}
	st := conflictState{source: source, target: target, tree: tree}
	base, _ := mergeBase(repo, target, source) // "" when unavailable; only used to classify
	for _, path := range paths {
		f := conflictFile{path: path}
		merged, ok, err := lookupPath(repo, tree, path)
		if err != nil {
			return conflictState{}, err
		}
		if !ok {
			return conflictState{}, fmt.Errorf("conflicted path %q is missing from the merged tree", path)
		}
		f.merged = merged
		if f.target, f.hasTarget, err = lookupPath(repo, target, path); err != nil {
			return conflictState{}, err
		}
		if f.source, f.hasSource, err = lookupPath(repo, source, path); err != nil {
			return conflictState{}, err
		}
		if err := classify(repo, base, &f); err != nil {
			return conflictState{}, err
		}
		st.files = append(st.files, f)
	}
	return st, nil
}

// classify decides whether a conflicted file is resolved hunk by hunk (f.doc)
// or as a whole file (f.reason).
func classify(repo, base string, f *conflictFile) error {
	if f.hasTarget != f.hasSource {
		// One side deleted the file and the other changed it.
		f.reason = reasonDeleteVsModify
		return nil
	}
	merged, err := readBlob(repo, f.merged.sha)
	if err != nil {
		return err
	}
	if conflict.IsBinary(merged) {
		f.reason = reasonBinary
		return nil
	}
	if doc, perr := conflict.Parse(merged); perr == nil && doc.HunkCount() > 0 {
		f.doc = &doc
		return nil
	}
	// No usable markers. Git calls a conflict binary when any of base, target or
	// source has NUL bytes, so look at all three before giving up.
	candidates := []treeEntry{f.target, f.source}
	if base != "" {
		if entry, ok, err := lookupPath(repo, base, f.path); err == nil && ok {
			candidates = append(candidates, entry)
		}
	}
	for _, side := range candidates {
		data, err := readBlob(repo, side.sha)
		if err != nil {
			return err
		}
		if conflict.IsBinary(data) {
			f.reason = reasonBinary
			return nil
		}
	}
	f.reason = reasonOther
	return nil
}

func (st conflictState) report() host.ConflictReport {
	rep := host.ConflictReport{
		Source: st.source,
		Target: st.target,
		Clean:  len(st.files) == 0,
		Files:  make([]host.ConflictFile, 0, len(st.files)),
	}
	for _, f := range st.files {
		cf := host.ConflictFile{
			Path:          f.path,
			TargetHasFile: f.hasTarget,
			SourceHasFile: f.hasSource,
			Hunks:         []host.ConflictHunk{},
		}
		if f.doc != nil {
			cf.Kind = host.ConflictText
			for i, h := range f.doc.Hunks() {
				cf.Hunks = append(cf.Hunks, host.ConflictHunk{
					Index:  i,
					Target: strings.TrimSuffix(h.Target, "\n"),
					Source: strings.TrimSuffix(h.Source, "\n"),
				})
			}
		} else {
			cf.Kind = host.ConflictWhole
			cf.Reason = f.reason
		}
		rep.Files = append(rep.Files, cf)
	}
	return rep
}

// openMRHeads loads an open merge request and the current heads of its branches.
// On failure it writes the error response and returns ok=false.
func (s *Server) openMRHeads(w http.ResponseWriter, p host.Project, n int) (rec mrRecord, repo, source, target string, ok bool) {
	rec, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusNotFound, "", "merge request not found")
		return mrRecord{}, "", "", "", false
	}
	if rec.mr.State != "open" {
		writeErr(w, http.StatusConflict, "mr_closed", "merge request is not open")
		return mrRecord{}, "", "", "", false
	}
	repo = s.repoPath(p.Slug)
	source, err = branchSHA(repo, rec.mr.SourceBranch)
	if err != nil || source == "" {
		writeErr(w, http.StatusUnprocessableEntity, "", "source branch not found on host")
		return mrRecord{}, "", "", "", false
	}
	target, err = branchSHA(repo, rec.mr.TargetBranch)
	if err != nil || target == "" {
		writeErr(w, http.StatusUnprocessableEntity, "", "target branch not found on host")
		return mrRecord{}, "", "", "", false
	}
	return rec, repo, source, target, true
}

// mrConflicts lists the conflicts that block a merge request.
func (s *Server) mrConflicts(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	_, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	_, repo, source, target, ok := s.openMRHeads(w, p, n)
	if !ok {
		return
	}
	st, err := loadConflicts(repo, source, target)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st.report())
}

// resolveMR applies the caller's choices and records them as a merge commit on
// the source branch (parents: source, then target). The merge request then
// fast-forwards into the target like any other.
func (s *Server) resolveMR(w http.ResponseWriter, r *http.Request, slug, rawNumber string) {
	user, p, _, ok := s.member(w, r, slug)
	if !ok {
		return
	}
	n, ok := parseNumber(w, rawNumber)
	if !ok {
		return
	}
	var in host.ResolveInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "", "bad json")
		return
	}
	rec, repo, source, target, ok := s.openMRHeads(w, p, n)
	if !ok {
		return
	}
	if in.Source != source || in.Target != target {
		writeErr(w, http.StatusConflict, "stale_conflicts",
			"the branches changed since these conflicts were loaded; reload them and try again")
		return
	}
	st, err := loadConflicts(repo, source, target)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if len(st.files) == 0 {
		writeErr(w, http.StatusConflict, "not_conflicted", "this merge request has no conflicts to resolve")
		return
	}

	chosen := make(map[string]host.FileResolution, len(in.Files))
	for _, fr := range in.Files {
		if _, dup := chosen[fr.Path]; dup {
			writeErr(w, http.StatusUnprocessableEntity, "", fmt.Sprintf("%s is listed more than once", fr.Path))
			return
		}
		chosen[fr.Path] = fr
	}
	if len(chosen) != len(st.files) {
		writeErr(w, http.StatusUnprocessableEntity, "", "resolve every conflicted file, and only those")
		return
	}

	updates := make([]indexUpdate, 0, len(st.files))
	for _, f := range st.files {
		fr, ok := chosen[f.path]
		if !ok {
			writeErr(w, http.StatusUnprocessableEntity, "", fmt.Sprintf("no resolution given for %s", f.path))
			return
		}
		u, err := resolveFile(repo, f, fr)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, "", fmt.Sprintf("%s: %v", f.path, err))
			return
		}
		updates = append(updates, u)
	}

	tree, err := buildTree(repo, st.tree, updates)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	msg := fmt.Sprintf("Resolve conflicts in !%d: merge %s into %s (resolved by %s)",
		n, rec.mr.TargetBranch, rec.mr.SourceBranch, user.Username)
	commit, err := commitTree(repo, tree, source, target, msg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	if err := updateBranch(repo, rec.mr.SourceBranch, commit, source); err != nil {
		writeErr(w, http.StatusConflict, "stale_conflicts",
			"the source branch moved while resolving; reload the conflicts and try again")
		return
	}
	_, _ = s.enqueueEvent(p.ID, "push", rec.mr.SourceBranch, commit)
	_, _ = s.enqueueEvent(p.ID, "merge_request", rec.mr.SourceBranch, commit)
	updated, err := s.db.getMR(p.ID, n)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.view(p, updated))
}

// resolveFile turns one file's choices into a tree update.
func resolveFile(repo string, f conflictFile, fr host.FileResolution) (indexUpdate, error) {
	if f.doc != nil {
		choices := make([]conflict.Choice, len(fr.Hunks))
		for i, h := range fr.Hunks {
			choices[i] = conflict.Choice{Side: h.Choice, Text: h.Text}
		}
		data, err := conflict.Render(*f.doc, choices)
		if err != nil {
			return indexUpdate{}, err
		}
		sha, err := hashObject(repo, data)
		if err != nil {
			return indexUpdate{}, err
		}
		return indexUpdate{path: f.path, mode: f.merged.mode, sha: sha}, nil
	}

	// Whole-file conflict: keep one side's version, or delete if that side has none.
	var side treeEntry
	var has bool
	switch fr.Side {
	case conflict.SideTarget:
		side, has = f.target, f.hasTarget
	case conflict.SideSource:
		side, has = f.source, f.hasSource
	default:
		return indexUpdate{}, fmt.Errorf("choose %q or %q for the whole file", conflict.SideTarget, conflict.SideSource)
	}
	if !has {
		return indexUpdate{path: f.path, remove: true}, nil
	}
	return indexUpdate{path: f.path, mode: side.mode, sha: side.sha}, nil
}
