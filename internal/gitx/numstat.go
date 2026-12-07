package gitx

import (
	"strconv"
	"strings"
)

// enrichNumstat fills Added/Removed/Binary/Label on status files using
// `git diff --numstat HEAD` plus untracked/"new" heuristics.
func (r *Runner) enrichNumstat(st *Status) {
	if st == nil || len(st.Files) == 0 {
		return
	}
	stats := map[string]struct {
		added, removed int
		binary         bool
	}{}
	if out, err := r.Run(st.Root, "diff", "--numstat", "HEAD"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			path := fields[len(fields)-1]
			entry := struct {
				added, removed int
				binary         bool
			}{}
			if fields[0] == "-" || fields[1] == "-" {
				entry.binary = true
			} else {
				entry.added, _ = strconv.Atoi(fields[0])
				entry.removed, _ = strconv.Atoi(fields[1])
			}
			stats[path] = entry
		}
	}
	// Staged-only changes (index vs HEAD) when working tree matches index.
	if out, err := r.Run(st.Root, "diff", "--numstat", "--cached", "HEAD"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			path := fields[len(fields)-1]
			if _, ok := stats[path]; ok {
				continue
			}
			entry := struct {
				added, removed int
				binary         bool
			}{}
			if fields[0] == "-" || fields[1] == "-" {
				entry.binary = true
			} else {
				entry.added, _ = strconv.Atoi(fields[0])
				entry.removed, _ = strconv.Atoi(fields[1])
			}
			stats[path] = entry
		}
	}

	for i := range st.Files {
		f := &st.Files[i]
		code := f.Code
		if code == "?" {
			f.Label = "new"
			continue
		}
		if code == "u" {
			f.Label = "conflict"
			continue
		}
		if strings.HasPrefix(code, "2 ") {
			f.Label = "renamed"
			continue
		}
		// Deleted: XY has D in either index or worktree slot ("1 MD", "1 .D", …).
		if (strings.HasPrefix(code, "1 ") || strings.HasPrefix(code, "2 ")) && strings.Contains(code[2:], "D") {
			f.Label = "deleted"
			continue
		}
		if ns, ok := stats[f.Path]; ok {
			f.Added = ns.added
			f.Removed = ns.removed
			f.Binary = ns.binary
			if ns.binary {
				f.Label = "changed"
			} else if ns.added == 0 && ns.removed == 0 {
				f.Label = "changed"
			} else {
				f.Label = formatNumstatLabel(ns.added, ns.removed)
			}
			continue
		}
		f.Label = "changed"
	}
}

func formatNumstatLabel(added, removed int) string {
	return "+" + strconv.Itoa(added) + " −" + strconv.Itoa(removed)
}
