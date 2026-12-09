/**
 * Screen 7: pipelines and job log.
 *
 * The host only knows workflow runs (one per workflow per commit) and their full
 * log text. A pipeline is every run for one commit + ref; its number is the
 * highest run id, as on the MR review screen. Stages are guessed from workflow
 * and job names, and jobs come from the runner's "==> job NAME" log headers.
 * There is no cancel API, no per-job timing and no incremental log, so the log
 * is refetched whole while a run is active.
 */
import {
  ListHostProjects,
  ListHostWorkflowRuns,
  GetHostWorkflowRun,
  GetHostWorkflowRunLog,
  RerunHostWorkflow,
  ListHostMergeRequests,
} from "../wailsjs/go/main/App.js";
import { getActiveRepoRoot, setPipelinesActive } from "./changesHome.js";

const $ = (id) => document.getElementById(id);

const DETAIL_POLL_MS = 4000;
const LIST_POLL_MS = 10_000;
const NAV_POLL_MS = 30_000;
const MAX_LOG_LINES = 5000;
const STAGES = ["Build", "Test", "Lint", "Other"];
const CANCEL_TITLE = "Cancel isn't available on this host yet";

const ANSI_RE = /\x1b\[[0-9;?]*[A-Za-z]/g;
const TS_RE = /^\[?(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?Z?|\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?)\]?\s+/;
const PATH_RE = /((?:[\w.-]+\/)*[\w-][\w.-]*\.[A-Za-z]\w*):(\d+)(?::\d+)?/g;
const ERR_RE = /^step failed|^panic:|\bFAIL\b|\berror\b/i;
const CURSOR = `<span class="pl-cursor" aria-hidden="true"></span>`;

const state = {
  toast: () => {},
  onOpenMR: null,
  onOpenFile: null,
  project: null, // { slug, name }
  runs: [],
  error: "",
  loaded: false,
  mrByBranch: {}, // sourceBranch → open MR number
  view: "list", // list | detail
  token: 0,
  detail: null,
  pollTimer: null,
  tickTimer: null,
  navTimer: null,
};

/* ———————————————————— Pure helpers ———————————————————— */

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function timeOf(iso) {
  const t = new Date(iso || 0).getTime();
  return Number.isNaN(t) ? 0 : t;
}

function fmtElapsed(fromIso, toIso) {
  const start = timeOf(fromIso);
  if (!start) return "";
  const end = toIso ? timeOf(toIso) : Date.now();
  const sec = Math.max(0, Math.round((end - start) / 1000));
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = String(sec % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

/** "42s", "3 min", "5 h", "2 d" — used as "started … ago". */
function relShort(iso) {
  const t = timeOf(iso);
  if (!t) return "";
  const sec = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (sec < 60) return `${sec}s`;
  if (sec < 3600) return `${Math.floor(sec / 60)} min`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} h`;
  return `${Math.floor(sec / 86400)} d`;
}

function shortSHA(sha) {
  return sha && sha.length > 8 ? sha.slice(0, 7) : sha || "";
}

function runRef(ref) {
  return String(ref || "").replace(/^refs\/heads\//, "");
}

function isActive(status) {
  return status === "running" || status === "queued";
}

function statusWord(status) {
  if (status === "passed") return "Passed";
  if (status === "failed") return "Failed";
  if (status === "running") return "Running";
  if (status === "queued") return "Queued";
  return status ? status[0].toUpperCase() + status.slice(1) : "Unknown";
}

function overallStatus(runs) {
  if (!runs.length) return "none";
  if (runs.some((r) => r.status === "running")) return "running";
  if (runs.some((r) => r.status === "queued")) return "queued";
  if (runs.some((r) => r.status === "failed")) return "failed";
  if (runs.every((r) => r.status === "passed")) return "passed";
  return runs[0].status || "none";
}

/** Build / Test / Lint from a workflow or job name; "" when nothing matches. */
export function stageOf(name) {
  const s = String(name || "").toLowerCase();
  if (/lint|fmt|format|vet|style|check/.test(s)) return "Lint";
  if (/test|spec|e2e|integration/.test(s)) return "Test";
  if (/build|compile|bundle|package/.test(s)) return "Build";
  return "";
}

/**
 * Groups runs into pipelines (same commit + ref), newest first. `latest` keeps
 * the newest run per workflow so a re-run replaces the run it retried.
 */
export function groupPipelines(runs) {
  const sorted = [...(runs || [])].sort((a, b) => timeOf(b.createdAt) - timeOf(a.createdAt) || b.id - a.id);
  const groups = new Map();
  for (const r of sorted) {
    const ref = runRef(r.ref);
    const key = `${r.commitSha || `run-${r.id}`}|${ref}`;
    let g = groups.get(key);
    if (!g) {
      g = { key, sha: r.commitSha || "", ref, event: r.event || "", runs: [], latest: [], id: 0 };
      groups.set(key, g);
    }
    g.runs.push(r);
    g.id = Math.max(g.id, r.id);
    if (!g.latest.some((x) => x.workflow === r.workflow)) g.latest.push(r);
  }
  for (const g of groups.values()) {
    g.latest.sort((a, b) => a.id - b.id);
    g.status = overallStatus(g.latest);
    const starts = g.latest.map((r) => timeOf(r.startedAt || r.createdAt)).filter(Boolean);
    const ends = g.latest.map((r) => timeOf(r.finishedAt)).filter(Boolean);
    g.startedAt = starts.length ? new Date(Math.min(...starts)).toISOString() : "";
    g.finishedAt = !isActive(g.status) && ends.length ? new Date(Math.max(...ends)).toISOString() : "";
    g.createdAt = g.runs[0]?.createdAt || "";
  }
  return [...groups.values()].sort((a, b) => b.id - a.id);
}

/** Splits a run log into lines and "==> job NAME" sections. */
export function parseJobs(log) {
  const lines = String(log ?? "").replace(/\r\n/g, "\n").split("\n");
  const jobs = [];
  for (let i = 0; i < lines.length; i++) {
    const m = /^==> job (.+)$/.exec(lines[i]);
    if (m) {
      if (jobs.length) jobs[jobs.length - 1].end = i;
      jobs.push({ name: m[1].trim(), start: i, end: lines.length, steps: 0 });
    } else if (jobs.length && lines[i].startsWith("$ ")) {
      jobs[jobs.length - 1].steps++;
    }
  }
  return { lines, jobs };
}

/** The runner stops at the first failing job, so only the last job can be failed or running. */
function jobStatus(run, index, count) {
  if (run.status === "passed" || index < count - 1) return "passed";
  return run.status;
}

/* ———————————————————— Project + data ———————————————————— */

/** Host project for the active repo, or null when signed out / offline. */
async function resolveProject() {
  try {
    const list = (await ListHostProjects()) || [];
    if (!list.length) return null;
    const root = (getActiveRepoRoot() || "").replace(/\\/g, "/").toLowerCase();
    let pick = list[0];
    if (root) {
      const byName = list.find(
        (p) => root.includes(String(p.slug || "").toLowerCase()) || root.includes(String(p.name || "").toLowerCase())
      );
      if (byName) pick = byName;
    }
    return { slug: pick.slug, name: pick.name || pick.slug };
  } catch {
    return null;
  }
}

async function loadRuns() {
  if (!state.project) {
    state.runs = [];
    state.error = "";
    state.loaded = true;
    return;
  }
  const slug = state.project.slug;
  const [runsR, mrsR] = await Promise.allSettled([ListHostWorkflowRuns(slug, ""), ListHostMergeRequests(slug)]);
  if (state.project?.slug !== slug) return;
  if (runsR.status === "fulfilled") {
    state.runs = runsR.value || [];
    state.error = "";
  } else {
    state.error = String(runsR.reason);
  }
  if (mrsR.status === "fulfilled") {
    const map = {};
    for (const mr of mrsR.value?.items || []) {
      if (mr.state === "open" && mr.sourceBranch && !map[mr.sourceBranch]) map[mr.sourceBranch] = mr.number;
    }
    state.mrByBranch = map;
  }
  state.loaded = true;
  setPipelinesNavDot();
}

/** Replace or add runs fetched for one pipeline so the list and nav dot stay current. */
function mergeRuns(runs) {
  const byId = new Map(state.runs.map((r) => [r.id, r]));
  for (const r of runs) byId.set(r.id, r);
  state.runs = [...byId.values()];
}

/**
 * Nav dot: amber while anything is queued or running, red when the newest
 * pipeline failed, hidden otherwise.
 */
export function setPipelinesNavDot() {
  const groups = groupPipelines(state.runs);
  const running = groups.some((g) => isActive(g.status));
  const failed = !running && groups[0]?.status === "failed";
  setPipelinesActive(running || failed);
  const dot = $("dot-pipelines");
  if (dot) {
    dot.classList.toggle("failed", failed);
    dot.title = running ? "Runs in progress" : failed ? `Pipeline #${groups[0].id} failed` : "";
  }
}

/* ———————————————————— Timers ———————————————————— */

function root() {
  return $("pipelines-home");
}

function visible() {
  const el = root();
  return !!el && !el.classList.contains("hidden");
}

function stopPoll() {
  clearTimeout(state.pollTimer);
  state.pollTimer = null;
}

function anyActive() {
  if (state.view === "detail") return !!state.detail?.group && isActive(state.detail.group.status);
  return groupPipelines(state.runs).some((g) => isActive(g.status));
}

function schedulePoll() {
  stopPoll();
  syncTick();
  if (!visible() || !anyActive()) return;
  const token = state.token;
  const ms = state.view === "detail" ? DETAIL_POLL_MS : LIST_POLL_MS;
  state.pollTimer = setTimeout(async () => {
    state.pollTimer = null;
    if (token !== state.token || !visible()) return;
    if (document.hidden) return schedulePoll();
    try {
      if (state.view === "detail") await loadDetail(token);
      else {
        await loadRuns();
        if (token === state.token) renderList();
      }
    } catch {
      /* next poll retries */
    }
    if (token === state.token) schedulePoll();
  }, ms);
}

function syncTick() {
  const want = visible() && anyActive();
  if (want && !state.tickTimer) {
    state.tickTimer = setInterval(() => {
      if (!visible()) {
        clearInterval(state.tickTimer);
        state.tickTimer = null;
        return;
      }
      const el = root();
      el.querySelectorAll("[data-since]").forEach((n) => (n.textContent = fmtElapsed(n.dataset.since)));
      el.querySelectorAll("[data-rel]").forEach((n) => (n.textContent = relShort(n.dataset.rel)));
    }, 1000);
  } else if (!want && state.tickTimer) {
    clearInterval(state.tickTimer);
    state.tickTimer = null;
  }
}

/** Light background check so the nav dot is right on every screen. */
function startNavPoll() {
  clearInterval(state.navTimer);
  state.navTimer = setInterval(async () => {
    if (document.hidden || visible()) return;
    if (document.documentElement.getAttribute("data-auth") === "landing") return;
    const project = await resolveProject();
    if (visible()) return;
    state.project = project;
    await loadRuns().catch(() => {});
  }, NAV_POLL_MS);
}

/* ———————————————————— List view ———————————————————— */

function mrLinkHTML(ref) {
  const n = state.mrByBranch[ref];
  if (!n || !state.onOpenMR) return "";
  return `<button type="button" class="pl-mr-link" data-action="open-mr" data-mr="${n}" title="Open merge request !${n}">!${n}</button>`;
}

function chipHTML(status) {
  return `<span class="pl-chip ${escapeHtml(status)}"><i></i>${escapeHtml(statusWord(status))}</span>`;
}

function durationHTML(g) {
  if (!g.startedAt) return "";
  if (isActive(g.status)) return `<span data-since="${escapeHtml(g.startedAt)}">${fmtElapsed(g.startedAt)}</span>`;
  return g.finishedAt ? fmtElapsed(g.startedAt, g.finishedAt) : "";
}

function rowHTML(g) {
  const dots = g.latest
    .map((r) => `<i class="pl-dot ${escapeHtml(r.status)}" title="${escapeHtml(r.workflow)} · ${escapeHtml(statusWord(r.status))}"></i>`)
    .join("");
  const age = g.createdAt ? `<span data-rel="${escapeHtml(g.createdAt)}">${relShort(g.createdAt)}</span> ago` : "";
  return `<li class="pl-row" data-key="${escapeHtml(g.key)}" tabindex="0">
      <span class="pl-row-status">${chipHTML(g.status)}</span>
      <div class="pl-row-main">
        <div class="pl-row-title"><strong>Pipeline #${g.id}</strong><span class="pl-row-dots">${dots}</span>
          <span class="pl-row-jobs">${escapeHtml(g.latest.map((r) => r.workflow).join(" · "))}</span></div>
        <div class="pl-row-meta">
          ${g.ref ? `<span class="pl-branch">${escapeHtml(g.ref)}</span>` : ""}
          ${g.sha ? `<code class="pl-sha">${escapeHtml(shortSHA(g.sha))}</code>` : ""}
          ${g.event ? `<span class="pl-faint">${escapeHtml(g.event.replaceAll("_", " "))}</span>` : ""}
          ${mrLinkHTML(g.ref)}
        </div>
      </div>
      <span class="pl-row-dur">${durationHTML(g)}</span>
      <span class="pl-row-age">${age}</span>
    </li>`;
}

function renderList() {
  const el = root();
  if (!el || state.view !== "list") return;
  el.classList.remove("pl-mode-detail");
  const groups = groupPipelines(state.runs);
  let body;
  if (!state.loaded) {
    body = `<div class="pl-empty">Loading pipelines…</div>`;
  } else if (!state.project) {
    body = `<div class="pl-empty"><p>No host project linked yet.</p>
      <p class="pl-faint">Sign in to a Strata host from Activity or Members, then return here.</p></div>`;
  } else if (state.error && !groups.length) {
    body = `<div class="pl-empty"><p>Couldn't load pipelines.</p><p class="pl-faint">${escapeHtml(state.error)}</p>
      <button type="button" class="btn btn-secondary" data-action="refresh">Try again</button></div>`;
  } else if (!groups.length) {
    body = `<div class="pl-empty"><p>No pipelines yet.</p>
      <p class="pl-faint">Runs come from <code>.strata/workflows/*.yml</code>. Push or open a merge request to start one.</p></div>`;
  } else {
    body = `${state.error ? `<div class="pl-strip" role="status">Showing the last list received. ${escapeHtml(state.error)}</div>` : ""}
      <ul class="pl-list" aria-label="Pipelines">${groups.map(rowHTML).join("")}</ul>`;
  }
  el.innerHTML = `<header class="pl-page-head">
      <div>
        <h2>Pipelines</h2>
        <p class="pl-subtitle">${escapeHtml(state.project ? state.project.name : "No host project")}</p>
      </div>
      <button type="button" class="btn btn-secondary" data-action="refresh"${state.project ? "" : " disabled"}>Refresh</button>
    </header>
    ${body}`;
}

function showList() {
  state.token++;
  state.view = "list";
  state.detail = null;
  stopPoll();
  renderList();
  loadRuns()
    .catch(() => {})
    .then(() => {
      if (state.view === "list") {
        renderList();
        schedulePoll();
      }
    });
}

export async function refreshPipelinesHome() {
  const token = ++state.token;
  state.view = "list";
  state.detail = null;
  stopPoll();
  renderList();
  const project = await resolveProject();
  if (token !== state.token) return;
  state.project = project;
  await loadRuns().catch(() => {});
  if (token !== state.token) return;
  renderList();
  schedulePoll();
}

/* ———————————————————— Detail view ———————————————————— */

/**
 * Opens Screen 7 for one pipeline.
 * opts: { commitSha, ref, runId?, project?, back?: { label, fn } }
 */
export async function openPipelineDetail(opts = {}) {
  const token = ++state.token;
  stopPoll();
  if (opts.project?.slug) state.project = { slug: opts.project.slug, name: opts.project.name || opts.project.slug };
  state.view = "detail";
  state.detail = {
    sha: opts.commitSha || "",
    ref: runRef(opts.ref),
    runId: Number(opts.runId) || 0,
    back: opts.back || null,
    group: null,
    cards: [],
    card: null,
    selected: null, // { key, workflow }
    manual: false,
    logs: new Map(),
    logStatus: new Map(),
    parsed: new Map(),
    follow: true,
    busy: false,
    error: "",
    renderedLog: "",
  };
  renderDetailShell();
  if (!state.project) {
    const project = await resolveProject();
    if (token !== state.token) return;
    state.project = project;
  }
  if (!state.project) {
    state.detail.error = "No host project linked yet.";
    renderDetail();
    return;
  }
  const d = state.detail;
  if (!d.sha && d.runId) {
    try {
      const run = await GetHostWorkflowRun(state.project.slug, d.runId);
      d.sha = run.commitSha || "";
      d.ref = d.ref || runRef(run.ref);
    } catch (err) {
      if (token !== state.token) return;
      d.error = String(err);
      renderDetail();
      return;
    }
  }
  await loadDetail(token);
  if (token === state.token) schedulePoll();
}

async function loadDetail(token) {
  const d = state.detail;
  if (!d || !state.project) return;
  const slug = state.project.slug;
  let runs;
  try {
    runs = (await ListHostWorkflowRuns(slug, d.sha)) || [];
  } catch (err) {
    if (token !== state.token) return;
    d.error = String(err);
    renderDetail();
    return;
  }
  if (token !== state.token) return;
  d.error = "";
  let mine = runs.filter((r) => !d.sha || r.commitSha === d.sha);
  if (!d.ref) {
    const seed = mine.find((r) => r.id === d.runId) || mine[0];
    d.ref = runRef(seed?.ref);
  }
  const byRef = mine.filter((r) => runRef(r.ref) === d.ref);
  if (byRef.length) mine = byRef;
  mergeRuns(mine);
  setPipelinesNavDot();
  d.group = groupPipelines(mine)[0] || null;
  if (!d.group) {
    d.cards = [];
    d.card = null;
    renderDetail();
    return;
  }

  const need = d.group.latest.filter(
    (r) => r.status !== "queued" && (!d.logs.has(r.id) || isActive(r.status) || d.logStatus.get(r.id) !== r.status)
  );
  const results = await Promise.allSettled(need.map((r) => GetHostWorkflowRunLog(slug, r.id)));
  if (token !== state.token) return;
  need.forEach((r, i) => {
    const res = results[i];
    if (res.status === "fulfilled") {
      const text = res.value || "";
      d.logs.set(r.id, text);
      d.logStatus.set(r.id, r.status);
      d.parsed.set(r.id, parseJobs(text));
    } else if (!d.logs.has(r.id)) {
      d.logs.set(r.id, `Couldn't load log: ${res.reason}`);
      d.parsed.set(r.id, parseJobs(d.logs.get(r.id)));
    }
  });

  d.cards = buildCards(d);
  d.card = resolveSelection(d.cards);
  if (d.card) d.selected = { key: d.card.key, workflow: d.card.run.workflow };
  renderDetail();
}

function buildCards(d) {
  const cards = [];
  for (const run of d.group.latest) {
    const jobs = d.parsed.get(run.id)?.jobs || [];
    if (!jobs.length) {
      cards.push({
        key: `${run.workflow}|`,
        run,
        job: null,
        solo: true,
        name: run.workflow,
        stage: stageOf(run.workflow) || "Other",
        status: run.status,
      });
      continue;
    }
    jobs.forEach((job, i) =>
      cards.push({
        key: `${run.workflow}|${job.name}`,
        run,
        job,
        solo: jobs.length === 1,
        name: job.name,
        stage: stageOf(job.name) || stageOf(run.workflow) || "Other",
        status: jobStatus(run, i, jobs.length),
      })
    );
  }
  return cards;
}

function preferred(list, fallbackLast = false) {
  return (
    list.find((c) => c.status === "failed") ||
    list.find((c) => c.status === "running") ||
    list.find((c) => c.status === "queued") ||
    (fallbackLast ? list[list.length - 1] : list[0])
  );
}

/**
 * Keeps the user's pick across polls and re-runs (cards are keyed by workflow +
 * job, not run id). Until the user picks, selection follows the failing or
 * running job.
 */
function resolveSelection(cards) {
  const d = state.detail;
  if (!cards.length) return null;
  if (d.runId) {
    const mine = cards.filter((c) => c.run.id === d.runId);
    d.runId = 0;
    if (mine.length) {
      d.manual = true;
      return preferred(mine, true);
    }
  }
  if (d.manual && d.selected) {
    const exact = cards.find((c) => c.key === d.selected.key);
    if (exact) return exact;
    const sameWorkflow = cards.filter((c) => c.run.workflow === d.selected.workflow);
    if (sameWorkflow.length) return preferred(sameWorkflow, true);
  }
  return preferred(cards);
}

function renderDetailShell() {
  const el = root();
  if (!el) return;
  el.classList.add("pl-mode-detail");
  const d = state.detail;
  el.innerHTML = `<div class="pl-detail">
      <button type="button" class="pl-back" data-action="back">‹ ${escapeHtml(d.back?.label || "Pipelines")}</button>
      <header class="pl-head" id="pl-head"></header>
      <div class="pl-body">
        <div class="pl-stages" id="pl-stages"><div class="pl-stages-empty">Loading pipeline…</div></div>
        <section class="pl-logpane" aria-label="Job log">
          <div class="pl-log-head">
            <strong class="pl-log-title" id="pl-log-title">Log</strong>
            <span class="pl-log-tools">
              <label class="pl-follow"><input type="checkbox" id="pl-follow" checked /> Follow output</label>
              <button type="button" class="pl-btn-sm" data-action="download" id="pl-download" disabled>Download log</button>
            </span>
          </div>
          <div class="pl-log-wrap">
            <div class="pl-log" id="pl-log" tabindex="0" role="log" aria-live="off"><div class="pl-log-lines" id="pl-log-lines"></div></div>
            <button type="button" class="pl-jump hidden" data-action="jump" id="pl-jump">Jump to latest ↓</button>
          </div>
        </section>
      </div>
    </div>`;
  $("pl-log").addEventListener("scroll", onLogScroll);
  renderHead();
}

function renderDetail() {
  if (state.view !== "detail" || !state.detail) return;
  if (!$("pl-head")) renderDetailShell();
  renderHead();
  renderStages();
  renderLog();
  syncTick();
}

function renderHead() {
  const d = state.detail;
  const head = $("pl-head");
  if (!head || !d) return;
  const g = d.group;
  const failed = g ? g.latest.filter((r) => r.status === "failed") : [];
  const active = g && isActive(g.status);
  const sub = [];
  if (g?.ref || d.ref) sub.push(`<span class="pl-branch">${escapeHtml(g?.ref || d.ref)}</span>`);
  if (g?.startedAt) sub.push(`started <span data-rel="${escapeHtml(g.startedAt)}">${relShort(g.startedAt)}</span> ago`);
  if (g?.finishedAt) sub.push(`took ${fmtElapsed(g.startedAt, g.finishedAt)}`);
  if (g?.sha || d.sha) sub.push(`<code class="pl-sha">${escapeHtml(shortSHA(g?.sha || d.sha))}</code>`);
  if (g?.event) sub.push(escapeHtml(g.event.replaceAll("_", " ")));
  const mr = mrLinkHTML(g?.ref || d.ref);
  if (mr) sub.push(mr);
  head.innerHTML = `<div class="pl-head-main">
      <div class="pl-title-row"><h2>${g ? `Pipeline #${g.id}` : "Pipeline"}</h2>${g ? chipHTML(g.status) : ""}</div>
      <p class="pl-sub">${sub.join(`<span class="pl-sep">·</span>`)}</p>
    </div>
    <div class="pl-actions">
      ${
        active
          ? `<button type="button" class="btn btn-secondary pl-cancel" data-action="cancel" aria-disabled="true" title="${CANCEL_TITLE}">Cancel</button>`
          : ""
      }
      <button type="button" class="btn btn-primary" data-action="retry"${failed.length && !d.busy ? "" : " disabled"}
        title="${failed.length ? `Re-run ${escapeHtml(failed.map((r) => r.workflow).join(", "))}` : "Nothing has failed"}">${
          d.busy ? "Retrying…" : "Retry failed"
        }</button>
    </div>`;
}

function cardMeta(c) {
  if (c.status === "queued") return "";
  if (c.solo) {
    if (c.status === "running" && c.run.startedAt)
      return ` · <span data-since="${escapeHtml(c.run.startedAt)}">${fmtElapsed(c.run.startedAt)}</span>`;
    if (c.run.startedAt && c.run.finishedAt) return ` · ${fmtElapsed(c.run.startedAt, c.run.finishedAt)}`;
    return "";
  }
  const n = c.job?.steps || 0;
  return n ? ` · ${n} step${n === 1 ? "" : "s"}` : "";
}

function renderStages() {
  const d = state.detail;
  const el = $("pl-stages");
  if (!el || !d) return;
  if (d.error) {
    el.innerHTML = `<div class="pl-stages-empty"><p>Couldn't load this pipeline.</p><p class="pl-faint">${escapeHtml(d.error)}</p>
      <button type="button" class="btn btn-secondary btn-sm" data-action="reload">Try again</button></div>`;
    return;
  }
  if (!d.group) {
    el.innerHTML = `<div class="pl-stages-empty">No runs for this commit${d.ref ? ` on ${escapeHtml(d.ref)}` : ""}.</div>`;
    return;
  }
  const byStage = new Map();
  d.cards.forEach((c, i) => {
    if (!byStage.has(c.stage)) byStage.set(c.stage, []);
    byStage.get(c.stage).push([c, i]);
  });
  el.innerHTML = STAGES.filter((s) => byStage.has(s))
    .map(
      (s) => `<div class="pl-stage">
        <div class="pl-stage-name">${s}</div>
        ${byStage
          .get(s)
          .map(([c, i]) => {
            const sel = c === d.card;
            return `<button type="button" class="pl-job${sel ? " selected" : ""}" data-action="job" data-idx="${i}" aria-pressed="${sel}"
              title="${escapeHtml(c.run.workflow)} · run #${c.run.id}">
              <span class="pl-job-name"><i class="pl-dot ${escapeHtml(c.status)}"></i><span>${escapeHtml(c.name)}</span></span>
              <span class="pl-job-meta">${escapeHtml(statusWord(c.status))}${cardMeta(c)}</span>
            </button>`;
          })
          .join("")}
      </div>`
    )
    .join("");
}

function linkPaths(escaped) {
  return escaped.replace(
    PATH_RE,
    (m, path, line) => `<span class="pl-path" role="link" tabindex="0" data-path="${path}" data-line="${line}">${m}</span>`
  );
}

function lineHTML(raw, n, cursor) {
  let text = raw.replace(ANSI_RE, "");
  let gutter = String(n);
  let gutCls = "pl-gut";
  const ts = TS_RE.exec(text);
  if (ts) {
    gutter = ts[1].length > 8 ? ts[1].match(/\d{2}:\d{2}:\d{2}/)?.[0] || ts[1] : ts[1];
    text = text.slice(ts[0].length);
    gutCls += " ts";
  }
  let cls = "pl-ln";
  if (text.startsWith("==> ")) cls += " head";
  else if (text.startsWith("$ ")) cls += " cmd";
  else if (text.startsWith("--- ")) cls += " step";
  else if (ERR_RE.test(text)) cls += " err";
  return `<div class="${cls}"><span class="${gutCls}">${escapeHtml(gutter)}</span><span class="pl-txt">${linkPaths(
    escapeHtml(text)
  )}${cursor ? CURSOR : ""}</span></div>`;
}

function logHTML(card) {
  const d = state.detail;
  const active = isActive(card.status);
  const text = d.logs.get(card.run.id);
  if (text === undefined) {
    const msg = card.status === "queued" ? "Waiting for a runner…" : "Loading log…";
    return `<div class="pl-ln note"><span class="pl-gut"></span><span class="pl-txt">${msg}${active ? CURSOR : ""}</span></div>`;
  }
  const { lines } = d.parsed.get(card.run.id) || parseJobs(text);
  let start = card.job ? card.job.start : 0;
  let end = card.job ? card.job.end : lines.length;
  while (end > start && !lines[end - 1].trim()) end--;
  while (start < end && !lines[start].trim()) start++;
  if (end === start) {
    return `<div class="pl-ln note"><span class="pl-gut"></span><span class="pl-txt">${active ? "" : "(no output)"}${active ? CURSOR : ""}</span></div>`;
  }
  const from = Math.max(start, end - MAX_LOG_LINES);
  const out = [];
  if (from > start) {
    out.push(
      `<div class="pl-ln note"><span class="pl-gut"></span><span class="pl-txt">Showing the last ${MAX_LOG_LINES} of ${
        end - start
      } lines. Download the log for everything.</span></div>`
    );
  }
  for (let i = from; i < end; i++) out.push(lineHTML(lines[i], i + 1, active && i === end - 1));
  return out.join("");
}

function renderLog() {
  const d = state.detail;
  const box = $("pl-log");
  const linesEl = $("pl-log-lines");
  const title = $("pl-log-title");
  if (!box || !linesEl || !d) return;
  const card = d.card;
  $("pl-download").disabled = !card || !d.logs.has(card.run.id);
  $("pl-follow").checked = d.follow;
  $("pl-jump").classList.toggle("hidden", d.follow || !card);
  if (!card) {
    title.textContent = "Log";
    d.renderedLog = "";
    linesEl.innerHTML = `<div class="pl-ln note"><span class="pl-gut"></span><span class="pl-txt">${
      d.error ? "Log unavailable." : d.group ? "No jobs yet." : "Nothing to show."
    }</span></div>`;
    return;
  }
  title.textContent = `${card.stage.toLowerCase()} · ${card.name}`;
  const text = d.logs.get(card.run.id);
  const cardId = `${card.key}#${card.run.id}`;
  const key = [cardId, text?.length ?? -1, card.status, card.job?.end ?? ""].join("|");
  if (key === d.renderedLog) return;
  const sameCard = d.renderedLog.startsWith(`${cardId}|`);
  const prevTop = box.scrollTop;
  d.renderedLog = key;
  linesEl.innerHTML = logHTML(card);
  if (d.follow) box.scrollTop = box.scrollHeight;
  else box.scrollTop = sameCard ? prevTop : 0;
}

function onLogScroll() {
  const d = state.detail;
  const box = $("pl-log");
  if (!d || !box || !d.follow) return;
  const fromBottom = box.scrollHeight - box.scrollTop - box.clientHeight;
  if (fromBottom > 24) {
    d.follow = false;
    $("pl-follow").checked = false;
    $("pl-jump").classList.remove("hidden");
  }
}

function setFollow(on) {
  const d = state.detail;
  if (!d) return;
  d.follow = on;
  $("pl-follow").checked = on;
  $("pl-jump").classList.toggle("hidden", on || !d.card);
  if (on) {
    const box = $("pl-log");
    box.scrollTop = box.scrollHeight;
  }
}

function downloadLog() {
  const d = state.detail;
  const card = d?.card;
  if (!card) return;
  const text = d.logs.get(card.run.id);
  if (text === undefined) return;
  const safe = String(card.run.workflow || "run").replace(/[^\w.-]+/g, "-");
  const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `pipeline-${d.group?.id || card.run.id}-${safe}-run-${card.run.id}.log`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function retryFailed() {
  const d = state.detail;
  if (!d?.group || d.busy || !state.project) return;
  const failed = d.group.latest.filter((r) => r.status === "failed");
  if (!failed.length) return;
  const token = state.token;
  d.busy = true;
  renderHead();
  const results = await Promise.allSettled(failed.map((r) => RerunHostWorkflow(state.project.slug, r.id)));
  if (token !== state.token) return;
  const started = results.filter((r) => r.status === "fulfilled").map((r) => r.value);
  const errors = results.filter((r) => r.status === "rejected").map((r) => String(r.reason));
  if (started.length) {
    const names = started.map((r) => `${r.workflow} #${r.id}`).join(", ");
    state.toast(errors.length ? `Re-running ${names}. ${errors.length} couldn't restart: ${errors[0]}` : `Re-running ${names}`);
  } else {
    state.toast(`Couldn't retry: ${errors[0] || "unknown error"}`);
  }
  d.busy = false;
  await loadDetail(token);
  if (token === state.token) schedulePoll();
}

function selectCard(idx) {
  const d = state.detail;
  const card = d?.cards[idx];
  if (!card) return;
  d.manual = true;
  d.card = card;
  d.selected = { key: card.key, workflow: card.run.workflow };
  renderStages();
  renderLog();
}

function openPath(path, line) {
  if (state.onOpenFile) state.onOpenFile(path, Number(line) || 0);
  else state.toast(`${path}:${line}`);
}

/* ———————————————————— Events ———————————————————— */

function onClick(e) {
  const path = e.target.closest(".pl-path");
  if (path) {
    openPath(path.dataset.path, path.dataset.line);
    return;
  }
  const btn = e.target.closest("[data-action]");
  if (btn) {
    if (btn.disabled) return;
    const d = btn.dataset;
    switch (d.action) {
      case "refresh":
        refreshPipelinesHome().catch(() => {});
        return;
      case "back": {
        const back = state.detail?.back;
        if (back?.fn) {
          state.token++;
          stopPoll();
          back.fn();
        } else showList();
        return;
      }
      case "reload": {
        const token = state.token;
        loadDetail(token).then(() => token === state.token && schedulePoll());
        return;
      }
      case "cancel":
        state.toast(CANCEL_TITLE);
        return;
      case "retry":
        retryFailed();
        return;
      case "job":
        selectCard(Number(d.idx));
        return;
      case "download":
        downloadLog();
        return;
      case "jump":
        setFollow(true);
        return;
      case "open-mr":
        if (state.project && state.onOpenMR) {
          state.token++;
          stopPoll();
          state.onOpenMR(state.project, Number(d.mr));
        }
        return;
    }
    return;
  }
  const row = e.target.closest(".pl-row");
  if (row) openRow(row.dataset.key);
}

function openRow(key) {
  const g = groupPipelines(state.runs).find((x) => x.key === key);
  if (!g) return;
  openPipelineDetail({ commitSha: g.sha, ref: g.ref, project: state.project });
}

export function initPipelinesHome({ toast, onOpenMR, onOpenFile } = {}) {
  state.toast = toast || (() => {});
  state.onOpenMR = onOpenMR || null;
  state.onOpenFile = onOpenFile || null;
  const el = root();
  if (!el) return;
  el.addEventListener("click", onClick);
  el.addEventListener("change", (e) => {
    if (e.target.id === "pl-follow") setFollow(e.target.checked);
  });
  el.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" && e.key !== " ") return;
    const path = e.target.closest(".pl-path");
    const row = e.target.closest(".pl-row");
    if (path) {
      e.preventDefault();
      openPath(path.dataset.path, path.dataset.line);
    } else if (row && e.target === row) {
      e.preventDefault();
      openRow(row.dataset.key);
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && visible() && !state.pollTimer && anyActive()) schedulePoll();
  });
  startNavPoll();
}

/** One-off status check for the nav dot (e.g. right after sign-in). */
export async function refreshPipelinesNavDot() {
  const project = await resolveProject();
  if (visible()) return;
  state.project = project;
  await loadRuns().catch(() => {});
}
