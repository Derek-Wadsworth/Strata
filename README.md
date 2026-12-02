# Strata

Local-first desktop app that tracks files you choose, saves a version on every change, shows rich diffs, and lets small teams share projects through **Git on a Strata-owned host** — with **no project web UI**. The cloud holds history; only the Strata app shows the project.

Working name: **Strata**.

## Goals

- Track selected files and automatically create a version on each save
- Browse version history and restore older versions
- Show visual diffs between versions (text today; images; more file types via plug-ins)
- Provide statistics about how files and projects evolve
- Link related files (code, docs, plans) and display them as a graph
- Let small teams share through **Git + a Strata host** (merge requests, conflicts, and actions later — all inside the app)

## Non-goals (for now)

- Real-time co-editing of a single file — teams share through Git
- Replacing Git — Strata adds automatic save-level history **between** commits
- Merging Strata’s own snapshot “branches” — branches and merges live in Git
- A hosted **web product** that browses projects (API-only host; Strata is the client)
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
| filetype · stats · graph · gitx · gitsync ·     |
| host · hostserver · (+ later: merge · ci)       |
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
| Local Git | `internal/gitx` wrapping the `git` CLI |
| Remote sync | `internal/gitsync` — fetch loop, push/pull, offline outbox |
| Team host | `internal/host` + API-only `internal/hostserver` (self-hosted; no project webview) |

Data lives under `%APPDATA%\Strata` on Windows (or `~/.strata` on macOS/Linux): `strata.db`, `objects/`, `config.json`, `strata.pid`, `strata.log`, and `host/` for a local Strata host. Snapshots stay on each machine; Git is the source of truth for commits once a host remote is linked. Host tokens go in the OS keychain.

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

### Local Strata host (API only)

```bash
go run ./cmd/strata host serve
go run ./cmd/strata host register http://127.0.0.1:7420 ada secret
go run ./cmd/strata host login http://127.0.0.1:7420 ada secret
go run ./cmd/strata host whoami
go run ./cmd/strata host create "Demo"
go run ./cmd/strata host projects
go run ./cmd/strata host clone demo

# merge requests (M21): branches must already be pushed to the host
go run ./cmd/strata host member add demo bob
go run ./cmd/strata host mr create demo feature main "Add greeting"
go run ./cmd/strata host mr list demo
go run ./cmd/strata host mr diff demo 1
go run ./cmd/strata host mr comment demo 1 "Looks good"
go run ./cmd/strata host mr merge demo 1
```

Merge requests merge on the host with fast-forward or a merge commit. If the branches conflict, the merge is refused and the target branch is left unchanged; conflict resolution comes in M22. Comments made while offline are queued in the local outbox with a client ID, so retries never post twice. They are sent the next time the Strata app runs online.

### Desktop GUI (Wails)

```bash
# from repo root
wails dev          # development
wails build        # produces build/bin/strata-gui.exe
```

The GUI uses the same `api.Client` as the CLI: Files / Stats / Graph / Team, history timeline, side-by-side or inline text diffs, image modes (2-up, swipe, onion skin, difference), and a reserved Assistant panel. Dark theme by default.

While the window is open it runs its own watcher (stop the daemon first if you use `strata start`).

UI mockups: `docs/mockups/`.

## Status

**Built:** … → remote sync / offline outbox (M19) → host sign-in & projects (M20) via a Strata-owned API-only host (`host` interface, local `hostserver`, OS keychain tokens, Team screen + CLI) → **merge requests & comments (M21)**: list, create, colored diff, comments, and merge in the Team tab and CLI, with offline comment queuing and a cached MR list. Merges are fast-forward or merge commit; squash is not built yet.

**Next:** conflict resolution (M22), then Strata-owned actions/CI (M23) — still no project web UI.

**Note:** Strata-local SQLite branches exist from an earlier experiment. The current design treats Git as the only branch model; that local branch UI will be retired as Git integration lands.

## License

TBD
