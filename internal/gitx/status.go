package gitx

import (
	"strconv"
	"strings"
)

// FileChange is one changed path from porcelain status.
type FileChange struct {
	Path    string `json:"path"`
	Code    string `json:"code"` // e.g. "1 .M", "?", "u"
	Staged  bool   `json:"staged"`
	Dirty   bool   `json:"dirty"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary"`
	Label   string `json:"label"` // "new", "changed", "deleted", or "+N −M"
}

// Status is a parsed git status --porcelain=v2 --branch snapshot.
type Status struct {
	Root     string       `json:"root"`
	Branch   string       `json:"branch"`
	OID      string       `json:"oid"`
	Upstream string       `json:"upstream"`
	Ahead    int          `json:"ahead"`
	Behind   int          `json:"behind"`
	Detached bool         `json:"detached"`
	Dirty    int          `json:"dirty"`
	Files    []FileChange `json:"files"`
}

// StatusOf returns status for the repository containing path (file or dir).
func StatusOf(path string) (Status, error) {
	return Default.StatusOf(path)
}

func (r *Runner) StatusOf(path string) (Status, error) {
	root, err := r.Root(path)
	if err != nil {
		return Status{}, err
	}
	out, err := r.Run(root, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return Status{}, err
	}
	st := ParseStatus(out)
	st.Root = root
	r.enrichNumstat(&st)
	return st, nil
}

// ParseStatus parses porcelain v2 --branch output (newline-separated; also accepts NUL).
func ParseStatus(out string) Status {
	out = strings.ReplaceAll(out, "\x00", "\n")
	st := Status{Files: []FileChange{}}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# branch.head ") {
			st.Branch = strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
			if st.Branch == "(detached)" {
				st.Detached = true
				st.Branch = ""
			}
			continue
		}
		if strings.HasPrefix(line, "# branch.oid ") {
			st.OID = strings.TrimSpace(strings.TrimPrefix(line, "# branch.oid "))
			continue
		}
		if strings.HasPrefix(line, "# branch.upstream ") {
			st.Upstream = strings.TrimSpace(strings.TrimPrefix(line, "# branch.upstream "))
			continue
		}
		if strings.HasPrefix(line, "# branch.ab ") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "# branch.ab "))
			for _, tok := range strings.Fields(rest) {
				if strings.HasPrefix(tok, "+") {
					st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(tok, "+"))
				} else if strings.HasPrefix(tok, "-") {
					st.Behind, _ = strconv.Atoi(strings.TrimPrefix(tok, "-"))
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		fc := parseChangeLine(line)
		if fc.Path != "" {
			st.Files = append(st.Files, fc)
			st.Dirty++
		}
	}
	return st
}

func parseChangeLine(line string) FileChange {
	kind, rest, ok := strings.Cut(line, " ")
	if !ok {
		return FileChange{}
	}
	switch kind {
	case "?":
		return FileChange{Path: rest, Code: "?", Dirty: true}
	case "!":
		return FileChange{Path: rest, Code: "!", Dirty: false}
	case "1":
		// 1 XY sub mH mI mW hH hI path
		fields := strings.SplitN(rest, " ", 8)
		if len(fields) < 8 {
			return FileChange{}
		}
		xy := fields[0]
		return FileChange{
			Path:   fields[7],
			Code:   "1 " + xy,
			Staged: len(xy) > 0 && xy[0] != '.',
			Dirty:  len(xy) > 1 && xy[1] != '.',
		}
	case "2":
		// rename/copy — path is last field after score, may include tab
		fields := strings.SplitN(rest, " ", 9)
		if len(fields) < 9 {
			return FileChange{}
		}
		xy := fields[0]
		pathField := fields[8]
		path, _, _ := strings.Cut(pathField, "\t")
		return FileChange{
			Path:   path,
			Code:   "2 " + xy,
			Staged: len(xy) > 0 && xy[0] != '.',
			Dirty:  len(xy) > 1 && xy[1] != '.',
		}
	case "u":
		fields := strings.SplitN(rest, " ", 10)
		if len(fields) < 10 {
			return FileChange{}
		}
		return FileChange{Path: fields[9], Code: "u", Dirty: true}
	default:
		return FileChange{}
	}
}
