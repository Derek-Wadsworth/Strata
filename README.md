# Strata

Local-first desktop app that tracks files you choose, saves a version on every change, shows rich diffs, and (next) lets small teams share projects through Git on GitLab — with no web UI of its own.

Working name: **Strata**.

## Goals

- Track selected files and automatically create a version on each save
- Browse version history and restore older versions
- Show visual diffs between versions (text today; images; more file types via plug-ins)
- Provide statistics about how files and projects evolve
- Link related files (code, docs, plans) and display them as a graph
- Let small teams share projects through **Git + GitLab** (merge requests, conflicts, pipelines inside the app) — planned

## Non-goals (for now)

- Real-time co-editing of a single file — teams share through Git / GitLab
- Replacing Git — Strata adds automatic save-level history **between** commits
- Merging Strata’s own snapshot “branches” — branches and merges live in Git
- A hosted web product or custom sync protocol
- Semantic audio/video diffs (optional later; files can still be versioned and restored)

## Architecture

```
+-------------------------------------------------+
| Frontends                                       |
| CLI (cmd/strata)             GUI (Wails)        |
+------------------------+------------------------+
                         |
+------------------------v------------------------+
| Core library (internal/...)                     |
| tracker · watcher · store · db · diff ·         |
| filetype · stats · graph                        |
| (+ later: gitx · sync · host · merge · ci)      |
+-------------------------------------------------+
```

The core library knows nothing about the CLI or GUI. Both frontends call the same API.

| Concern | Choice |
| --- | --- |
| Language | Go |
| File watching | fsnotify |
| Metadata | SQLite (modernc.org/sqlite) |
| Snapshot content | Content-addressed files (SHA-256) |
| Text diff | sergi/go-diff via `internal/filetype` plug-ins |
| GUI | Wails |
| Team remotes (planned) | `git` CLI + GitLab API behind a host interface |

Data lives under `%APPDATA%\Strata` on Windows (or `~/.strata` on macOS/Linux): `strata.db`, `objects/`, `config.json`, `strata.pid`, `strata.log`. Snapshots stay on each machine; Git is the source of truth for commits once integration lands.

## File-type plug-ins

Diff and preview go through `internal/filetype`: a registry picks a plug-in by path and file header.

| Plug-in | Role |
| --- | --- |
| **text** | Line diffs for plain text |
| **document** | Extracts text from Markdown, `.docx`, `.xlsx`, and (best-effort) PDF, then reuses the line diff |
| **image** | Recognizes common images; pixel analysis in `internal/imagediff` |
| **generic** | Fallback: format, size, hash — restore/export still work |

Unknown or unreadable binaries get a metadata view instead of a broken text dump.

## Quick start

### CLI

```bash
go run ./cmd/strata version
go run ./cmd/strata add path\to\file.txt
go run ./cmd/strata list
go run ./cmd/strata run
go run ./cmd/strata start
go run ./cmd/strata status
go run ./cmd/strata stop
go run ./cmd/strata history path\to\file.txt
go run ./cmd/strata diff path\to\file.txt
go run ./cmd/strata diff path\to\file.txt 1 2 --stat
go run ./cmd/strata show path\to\file.txt 1
go run ./cmd/strata restore path\to\file.txt 1
go run ./cmd/strata export path\to\file.txt 1 path\to\copy.txt
go run ./cmd/strata remove path\to\file.txt
go run ./cmd/strata link path\to\a.md path\to\b.go "related"
go run ./cmd/strata graph
```

### Desktop GUI (Wails)

```bash
# from repo root
wails dev          # development
wails build        # produces build/bin/strata-gui.exe
```

The GUI uses the same `api.Client` as the CLI: Files / Stats / Graph, history timeline, side-by-side or inline text diffs, image modes (2-up, swipe, onion skin, difference), and a reserved Assistant panel. Dark theme by default.

While the window is open it runs its own watcher (stop the daemon first if you use `strata start`).

UI mockups: `docs/mockups/`.

## Status

**Built:** watch → snapshot store → history/restore → text diffs → daemon → core API → Wails GUI → stats → file graph links → file-type plug-ins (M14) → image diffs (M15) → document diffs (M16) → **snapshot Git metadata (M17)** (`branch`, `base_commit`, `cause`; Git-op snapshots excluded from work stats).

**Next (design doc):** local Git client via `gitx` (M18), then remote sync / GitLab milestones.

**Note:** Strata-local SQLite branches exist from an earlier experiment. The current design treats Git as the only branch model; that local branch UI will be retired as Git integration lands.

## License

TBD
