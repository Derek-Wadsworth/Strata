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
go run ./cmd/strata host mr conflicts demo 1
go run ./cmd/strata host mr resolve demo 1 --take source
go run ./cmd/strata host mr merge demo 1
go run ./cmd/strata host mr merge demo 2 --squash

# actions / CI (M23): workflows live in the repo under .strata/workflows/
go run ./cmd/strata host run list demo
go run ./cmd/strata host run log demo 1
go run ./cmd/strata host run rerun demo 1
go run ./cmd/strata host activity
go run ./cmd/strata host activity demo --limit 20
```

Example workflow (`.strata/workflows/ci.yml`):

```yaml
name: ci
on:
  push:
    branches: [main]
  merge_request:
required: true
jobs:
  test:
    steps:
      - run: go test ./...
```

Merge requests merge on the host with fast-forward or a merge commit by default. Pass `--squash` (or use **Squash and merge** in the app) to land one new commit on the target whose tree is the merge result and whose only parent is the previous target tip. If the branches conflict, the merge is refused and the target branch is left unchanged. Comments made while offline are queued in the local outbox with a client ID, so retries never post twice. They are sent the next time the Strata app runs online.

**Resolving conflicts (M22).** On a conflicting merge request the app shows a **Resolve conflicts** screen. For each conflicting hunk of a text file you keep the target's lines, keep the source's lines, keep both, or edit the result by hand. Binary files, and files deleted on one branch and changed on the other, are resolved by keeping one side's whole file. Saving adds a merge commit to the *source* branch (parents: source, then target), so the merge request becomes a plain fast-forward. The app sends the branch heads it showed you; if either branch moved in the meantime, the host rejects the resolution and the app reloads the conflicts. Resolving needs the host to be reachable, so unlike comments it is not queued offline. The CLI can settle everything with one side (`--take target|source`); per-hunk edits are app-only.

**Actions / CI (M23).** Workflows are YAML files in `.strata/workflows/`. A push to the bare repo writes a notice the host picks up; opening or updating a merge request also starts matching workflows. The host checks out the commit, runs each step's shell command, and stores status plus a plain-text log. `required: true` on a `merge_request` workflow blocks merge until that workflow has passed on the source commit. The Team tab's **Actions** button lists runs and shows logs; the CLI has `strata host run list|show|log|rerun`. This is a local runner on the host process — not a multi-machine fleet.

**Activity (M24).** The host records pushes, MR open/comment/merge, and check pass/fail. The Team tab shows a feed across your projects; `strata host activity [slug]` lists the same events. Non-members never see another project's activity.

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

**Built:** … → host (M20) → merge requests (M21) → conflicts (M22) → actions/CI (M23) → squash merges → **activity feed (M24)**: pushes, MR open/comment/merge, and check pass/fail in the Team tab and `strata host activity`.

**Next:** still open — runner hardening (timeouts, secrets, remote agents), or unread/notification badges. Still no project web UI.

**Note:** Strata-local SQLite branches exist from an earlier experiment. The current design treats Git as the only branch model; that local branch UI will be retired as Git integration lands.

## License

TBD
