/**
 * Screen 5: merge request review. Renders into the shared #mr-view overlay.
 *
 * The host only knows flat MR comments: no reviewers, approvals or line anchors.
 * Line threads, resolutions and approvals are layered on top with an HTML-comment
 * marker at the start of the comment body, so other clients still see readable text.
 */
import {
  GetHostMergeRequest,
  GetHostMergeRequestDiff,
  ListHostMRComments,
  AddHostMRComment,
  MergeHostMergeRequest,
  ListHostWorkflowRuns,
  GetHostWorkflowRunLog,
  GetHostAccount,
} from "../wailsjs/go/main/App.js";

const DIFF_MODE_KEY = "strata.mrDiffMode";
const MAX_FILE_ROWS = 1500;
const RUN_POLL_MS = 15_000;

const THREAD_RE = /^\s*<!--strata-thread\s+([\s\S]*?)-->[ \t]*\r?\n?/;
const RESOLVE_RE = /^\s*<!--strata-thread-resolve\s+([\s\S]*?)-->[ \t]*\r?\n?/;
const APPROVE_RE = /^\s*<!--strata-approve-->[ \t]*\r?\n?/;

/** Comments queued offline never come back from ListHostMRComments; keep them per MR. */
const pendingByMR = new Map();

let rv = null;
let openToken = 0;

/* ———————————————————— Pure helpers ———————————————————— */

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function initials(name) {
  const parts = String(name || "?").trim().split(/[\s._-]+/).filter(Boolean);
  if (!parts.length) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}

function avatarHue(name) {
  let h = 0;
  for (const ch of String(name || "")) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return h % 360;
}

function avatarHTML(name, cls = "") {
  return `<span class="mrr-avatar ${cls}" style="--av-h:${avatarHue(name)}" title="${escapeHtml(name)}">${escapeHtml(
    initials(name)
  )}</span>`;
}

function timeOf(iso) {
  const t = new Date(iso || 0).getTime();
  return Number.isNaN(t) ? 0 : t;
}

function relTime(iso) {
  const t = timeOf(iso);
  if (!t) return "";
  const sec = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (sec < 45) return "just now";
  if (sec < 3600) return `${Math.max(1, Math.round(sec / 60))} min ago`;
  if (sec < 86400) return `${Math.round(sec / 3600)}h ago`;
  if (sec < 172800) return "yesterday";
  return new Date(t).toLocaleDateString(undefined, { month: "short", day: "numeric" });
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

function shortSHA(sha) {
  return sha && sha.length > 8 ? sha.slice(0, 7) : sha || "";
}

function sameUser(a, b) {
  return !!a && !!b && String(a).toLowerCase() === String(b).toLowerCase();
}

function plural(n, word) {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

function bodyHTML(text) {
  return escapeHtml(String(text ?? "").trim()).replace(/`([^`\n]+)`/g, "<code>$1</code>");
}

function stripGitPath(p) {
  let s = String(p || "").trim();
  if (s.startsWith('"') && s.endsWith('"')) s = s.slice(1, -1);
  if (s === "/dev/null") return "";
  return s.replace(/^[ab]\//, "");
}

/**
 * Parses `git diff` output into files → hunks → lines. Hunk line counts decide
 * where a hunk ends, so content lines that start with "---" or "+++" stay content.
 */
export function parseUnifiedDiff(text) {
  const files = [];
  let file = null;
  let hunk = null;
  let oldNo = 0;
  let newNo = 0;

  const startFile = () => {
    file = { path: "", oldPath: "", newPath: "", status: "modified", binary: false, hunks: [], adds: 0, dels: 0 };
    files.push(file);
    hunk = null;
  };

  for (const line of String(text ?? "").replace(/\r\n/g, "\n").split("\n")) {
    if (hunk && (hunk.oldLeft > 0 || hunk.newLeft > 0)) {
      if (line.startsWith("\\")) continue;
      const c = line[0];
      const body = line.slice(1);
      if (c === "+") {
        hunk.lines.push({ op: "add", oldNo: 0, newNo: newNo++, text: body });
        hunk.newLeft--;
        file.adds++;
      } else if (c === "-") {
        hunk.lines.push({ op: "remove", oldNo: oldNo++, newNo: 0, text: body });
        hunk.oldLeft--;
        file.dels++;
      } else {
        hunk.lines.push({ op: "context", oldNo: oldNo++, newNo: newNo++, text: body });
        hunk.oldLeft--;
        hunk.newLeft--;
      }
      continue;
    }
    if (line.startsWith("\\")) continue;

    if (line.startsWith("diff --git ")) {
      startFile();
      const m = line.match(/^diff --git ("?a\/.+?"?) ("?b\/.+"?)$/);
      if (m) {
        file.oldPath = stripGitPath(m[1]);
        file.newPath = stripGitPath(m[2]);
      }
      continue;
    }
    const h = line.match(/^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$/);
    if (h) {
      if (!file) startFile();
      oldNo = Number(h[1]);
      newNo = Number(h[3]);
      hunk = {
        oldStart: oldNo,
        newStart: newNo,
        oldLeft: h[2] === undefined ? 1 : Number(h[2]),
        newLeft: h[4] === undefined ? 1 : Number(h[4]),
        section: h[5] || "",
        lines: [],
      };
      file.hunks.push(hunk);
      continue;
    }
    if (line.startsWith("--- ")) {
      // A diff without "diff --git" headers starts each file at "---".
      if (!file || file.hunks.length) startFile();
      const p = line.slice(4).replace(/\t.*$/, "");
      if (p.trim() === "/dev/null") file.status = "added";
      else file.oldPath = stripGitPath(p);
      continue;
    }
    if (!file) continue;
    if (line.startsWith("+++ ")) {
      const p = line.slice(4).replace(/\t.*$/, "");
      if (p.trim() === "/dev/null") file.status = "deleted";
      else file.newPath = stripGitPath(p);
    } else if (line.startsWith("new file mode")) {
      file.status = "added";
    } else if (line.startsWith("deleted file mode")) {
      file.status = "deleted";
    } else if (line.startsWith("rename from ")) {
      file.status = "renamed";
      file.oldPath = line.slice(12);
    } else if (line.startsWith("rename to ")) {
      file.status = "renamed";
      file.newPath = line.slice(10);
    } else if (line.startsWith("Binary files ") || line.startsWith("GIT binary patch")) {
      file.binary = true;
    }
  }

  for (const f of files) {
    f.path = (f.status === "deleted" ? f.oldPath : f.newPath) || f.newPath || f.oldPath || "(unknown file)";
    if (f.status === "deleted") f.newPath = "";
    if (f.status === "added") f.oldPath = "";
  }
  return files;
}

export function diffTotals(files) {
  return files.reduce((t, f) => ({ adds: t.adds + f.adds, dels: t.dels + f.dels }), { adds: 0, dels: 0 });
}

function encAttr(s) {
  return String(s ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll('"', "&quot;")
    .replaceAll(">", "&gt;");
}

function decAttr(s) {
  return String(s ?? "")
    .replaceAll("&gt;", ">")
    .replaceAll("&quot;", '"')
    .replaceAll("&amp;", "&");
}

function parseAttrs(src) {
  const out = {};
  for (const m of String(src).matchAll(/(\w+)="([^"]*)"/g)) out[m[1]] = decAttr(m[2]);
  return out;
}

/** Round-trips through data-* attributes, so it must stay plain text. */
export function threadKey(path, side, line) {
  return `${side === "old" ? "old" : "new"}:${Number(line) || 0}:${path}`;
}

export function threadPrefix({ path, line, side }) {
  return `<!--strata-thread path="${encAttr(path)}" line="${Number(line) || 0}" side="${side === "old" ? "old" : "new"}"-->\n`;
}

export function resolveMarker({ path, line, side }) {
  return `<!--strata-thread-resolve path="${encAttr(path)}" line="${Number(line) || 0}" side="${
    side === "old" ? "old" : "new"
  }"-->\nResolved this thread.`;
}

export const APPROVE_BODY = "<!--strata-approve-->\nApproved these changes.";

/** Splits a raw comment into { kind, text, path?, line?, side? } using the body markers. */
export function classifyComment(c) {
  const body = String(c?.body ?? "");
  let m = body.match(THREAD_RE);
  if (m) {
    const a = parseAttrs(m[1]);
    return { ...c, kind: "thread", path: a.path || "", line: Number(a.line) || 0, side: a.side === "old" ? "old" : "new", text: body.slice(m[0].length) };
  }
  m = body.match(RESOLVE_RE);
  if (m) {
    const a = parseAttrs(m[1]);
    return { ...c, kind: "resolve", path: a.path || "", line: Number(a.line) || 0, side: a.side || "", text: "" };
  }
  if (APPROVE_RE.test(body)) return { ...c, kind: "approve", text: "" };
  return { ...c, kind: "comment", text: body };
}

/** Groups classified comments (chronological) into line threads keyed by threadKey. */
export function buildThreads(items) {
  const threads = new Map();
  for (const it of items) {
    if (it.kind === "thread") {
      const key = threadKey(it.path, it.side, it.line);
      let t = threads.get(key);
      if (!t) {
        t = { key, path: it.path, side: it.side, line: it.line, comments: [], resolved: false, resolvedBy: "" };
        threads.set(key, t);
      }
      t.comments.push(it);
      t.resolved = false;
    } else if (it.kind === "resolve") {
      for (const t of threads.values()) {
        if (t.path === it.path && t.line === it.line && (!it.side || it.side === t.side)) {
          t.resolved = true;
          t.resolvedBy = it.author || "";
        }
      }
    }
  }
  return threads;
}

const TEST_RE = /(^|\/)(test|tests|__tests__|spec)\/|[._-](test|spec)\.[a-z0-9]+$|_test\.go$/i;
const DEP_RE = /(^|\/)(go\.mod|go\.sum|package\.json|package-lock\.json|yarn\.lock|pnpm-lock\.yaml|requirements\.txt|Cargo\.toml|Cargo\.lock)$/;

function addedText(f) {
  const out = [];
  for (const h of f.hunks) for (const l of h.lines) if (l.op === "add") out.push(l.text);
  return out.join("\n");
}

/** Review notes derived from the diff alone. Each is a short lower-case phrase. */
export function reviewSignals(files) {
  const notes = [];
  const tests = files.filter((f) => TEST_RE.test(f.path));
  const code = files.filter((f) => !TEST_RE.test(f.path) && !f.binary);
  const rewritten = tests.filter((f) => f.dels >= 10 && f.dels >= f.adds * 0.4);
  const codeAdded = code.map(addedText).join("\n");

  if (/\btime\.Now\(\)(?!\.UTC\(\))/.test(codeAdded)) notes.push("time checks use local time (time.Now)");
  if (rewritten.length) notes.push(rewritten.length === 1 ? "one test was rewritten" : `${rewritten.length} tests were rewritten`);
  if (/(api[_-]?key|secret|password|token)\s*[:=]\s*["'][^"']{6,}/i.test(codeAdded)) notes.push("a value that looks like a hard-coded credential");
  if (/\b(console\.log|fmt\.Print(ln|f)?|println!?)\(/.test(codeAdded)) notes.push("debug output left in");
  if (/\b(TODO|FIXME|XXX)\b/.test(codeAdded)) notes.push("new TODO notes");
  if (files.some((f) => DEP_RE.test(f.path))) notes.push("dependencies changed");
  const deleted = files.filter((f) => f.status === "deleted").length;
  if (deleted) notes.push(`${plural(deleted, "file")} deleted`);
  const big = code.find((f) => f.adds > 400);
  if (big) notes.push(`a large change in ${big.path.split("/").pop()}`);
  if (files.some((f) => f.binary)) notes.push("binary files changed");
  if (!tests.length && code.reduce((n, f) => n + f.adds, 0) > 20) notes.push("no tests were changed");
  return notes;
}

const VERBS = {
  add: "Adds",
  fix: "Fixes",
  update: "Updates",
  remove: "Removes",
  refactor: "Refactors",
  improve: "Improves",
  implement: "Implements",
  introduce: "Introduces",
  rename: "Renames",
  move: "Moves",
  bump: "Bumps",
  support: "Supports",
  use: "Uses",
  make: "Makes",
  clean: "Cleans",
  drop: "Drops",
  allow: "Allows",
  handle: "Handles",
};

function joinList(items, last = "and") {
  if (items.length <= 1) return items.join("");
  return `${items.slice(0, -1).join(", ")} ${last} ${items[items.length - 1]}`;
}

/**
 * A short, deterministic "AI-style" summary from the title, description and files.
 * variant re-rolls the phrasing only; the facts stay the same.
 */
export function heuristicSummary({ title, description, files }, variant = 0) {
  const t = String(title || "").trim().replace(/[.\s]+$/, "");
  const m = t.match(/^(\w+)\b\s*(.*)$/);
  const verb = m && VERBS[m[1].toLowerCase()];
  const rest = m ? m[2] : "";
  const leadCore = verb ? `${verb.toLowerCase()} ${rest}`.trim() : t ? `changes ${t.charAt(0).toLowerCase()}${t.slice(1)}` : "";

  const n = files.length;
  const { adds, dels } = diffTotals(files);
  const areas = [...new Set(files.map((f) => (f.path.includes("/") ? f.path.split("/")[0] : "root")))].slice(0, 3);
  const notes = reviewSignals(files).slice(0, 3);
  const firstDesc = String(description || "")
    .trim()
    .split(/(?<=[.!?])\s+|\n/)[0]
    ?.slice(0, 160);

  const v = ((variant % 3) + 3) % 3;
  const cap = (s) => (s ? s.charAt(0).toUpperCase() + s.slice(1) : s);
  const lead = !leadCore
    ? `Changes ${plural(n, "file")}.`
    : [`${cap(leadCore)}.`, `This merge request ${leadCore}.`, `In short: ${leadCore}.`][v];
  const scope = !n
    ? "No file changes yet."
    : [
        `Touches ${plural(n, "file")} in ${joinList(areas)} (+${adds} −${dels}).`,
        `${plural(n, "file")} changed across ${joinList(areas)}, +${adds} −${dels}.`,
        `Spans ${joinList(areas)}: ${plural(n, "file")}, +${adds} −${dels}.`,
      ][v];
  const desc = firstDesc && v !== 1 ? ` ${firstDesc.replace(/[.\s]*$/, ".")}` : "";
  const tail = notes.length
    ? [`Worth a look: ${joinList(notes)}.`, `Reviewers may want to check ${joinList(notes)}.`, `Keep an eye on ${joinList(notes)}.`][v]
    : ["Nothing stands out as risky from the diff alone.", "No obvious risks in the diff.", "The diff looks routine."][v];
  return `${lead}${desc} ${scope} ${tail}`.replace(/\s+/g, " ").trim();
}

/* ———————————————————— Derived state ———————————————————— */

function pendingKey() {
  return `${rv.project.slug}#${rv.number}`;
}

function pendingList() {
  const key = pendingKey();
  if (!pendingByMR.has(key)) pendingByMR.set(key, []);
  return pendingByMR.get(key);
}

function derive() {
  const pend = pendingList();
  // A queued comment that has since been delivered shows up in the server list.
  const delivered = new Set(rv.comments.map((c) => String(c.body || "").trim()));
  for (let i = pend.length - 1; i >= 0; i--) if (delivered.has(pend[i].body.trim())) pend.splice(i, 1);

  rv.items = [...rv.comments, ...pend]
    .map(classifyComment)
    .sort((a, b) => timeOf(a.createdAt) - timeOf(b.createdAt) || (Number(a.id) || 0) - (Number(b.id) || 0));
  rv.threads = buildThreads(rv.items);
}

function me() {
  return rv.account?.signedIn ? rv.account.username : "";
}

function isAuthor() {
  return sameUser(me(), rv.mr.author);
}

function approvers() {
  const set = new Set();
  for (const it of rv.items) if (it.kind === "approve" && it.author) set.add(it.author.toLowerCase());
  return set;
}

function runRef(ref) {
  return String(ref || "").replace(/^refs\/heads\//, "");
}

/** Runs grouped by commit, newest pipeline first. */
function pipelines() {
  const runs = [...rv.runs].sort((a, b) => timeOf(b.createdAt) - timeOf(a.createdAt) || b.id - a.id);
  const groups = new Map();
  for (const r of runs) {
    const key = r.commitSha || `run-${r.id}`;
    let g = groups.get(key);
    if (!g) {
      g = { sha: r.commitSha || "", runs: [], latest: [], id: 0, createdAt: r.createdAt, event: r.event };
      groups.set(key, g);
    }
    g.runs.push(r);
    g.id = Math.max(g.id, r.id);
    if (!g.latest.some((x) => x.workflow === r.workflow)) g.latest.push(r);
  }
  for (const g of groups.values()) g.status = overallStatus(g.latest);
  return [...groups.values()];
}

function overallStatus(runs) {
  if (!runs.length) return "none";
  if (runs.some((r) => r.status === "failed")) return "failed";
  if (runs.some((r) => r.status === "running")) return "running";
  if (runs.some((r) => r.status === "queued")) return "queued";
  if (runs.every((r) => r.status === "passed")) return "passed";
  return runs[0].status || "none";
}

/**
 * Runs that gate the merge: host-required ones when present, otherwise every
 * run on the latest pipeline (including lint), so a still-running job blocks.
 */
function gatingRuns(runs) {
  const required = runs.filter((r) => r.required);
  if (required.length) return required;
  return runs;
}

function unresolvedThreadCount() {
  let n = 0;
  for (const t of rv.threads.values()) {
    if (!t.resolved) n++;
  }
  return n;
}

function mergeBlock() {
  const reasons = [];
  if (rv.mr.state !== "open") return { reasons, conflicts: false, running: false };
  const conflicts = !rv.mr.mergeable;
  if (conflicts) reasons.push("conflicts");
  const latest = pipelines()[0];
  const gate = latest ? gatingRuns(latest.latest) : [];
  if (gate.some((r) => r.status === "failed")) reasons.push("checks failed");
  const active = (r) => r.status === "running" || r.status === "queued";
  if (gate.some(active)) reasons.push("pipeline running");
  const openThreads = unresolvedThreadCount();
  if (openThreads > 0) {
    reasons.push(`${openThreads} unresolved thread${openThreads === 1 ? "" : "s"}`);
  }
  return { reasons, conflicts, running: !!latest && latest.latest.some(active) };
}

/* ———————————————————— Entry ———————————————————— */

/**
 * Opens the review screen for one MR inside container.
 * opts: { project, number, toast, onBack, onResolveConflicts }
 */
export async function openMRReview(container, opts) {
  stopTimers();
  const token = ++openToken;
  let mode = "inline";
  try {
    if (localStorage.getItem(DIFF_MODE_KEY) === "side") mode = "side";
  } catch {
    /* storage unavailable */
  }
  rv = {
    token,
    project: opts.project,
    number: opts.number,
    toast: opts.toast || (() => {}),
    onBack: opts.onBack || (() => {}),
    onResolveConflicts: opts.onResolveConflicts || (() => {}),
    onOpenPipeline: opts.onOpenPipeline || null,
    tab: "changes",
    mode,
    expanded: new Set([0]),
    composer: null, // { key, path, side, line }
    replyTo: null, // thread key
    shownResolved: new Set(),
    menuOpen: false,
    openRun: null,
    logs: new Map(),
    summaryVariant: 0,
    busy: false,
    mr: null,
    files: [],
    comments: [],
    commentsError: "",
    runs: [],
    runsError: "",
    account: null,
    items: [],
    threads: new Map(),
    timers: { tick: null, poll: null },
    root: null,
  };

  container.innerHTML = `<div class="mrr">
      <button type="button" class="mrr-back" data-action="back">‹ Merge requests</button>
      <div class="mrr-loading">Loading merge request !${escapeHtml(opts.number)}…</div>
    </div>`;
  rv.root = container.querySelector(".mrr");
  bindRoot(rv.root);

  const ok = await load();
  if (!ok || token !== openToken) return;
  renderAll();
}

async function load() {
  const { slug } = rv.project;
  const n = rv.number;
  const token = rv.token;
  const [mrR, diffR, comR, acctR, runsR] = await Promise.allSettled([
    GetHostMergeRequest(slug, n),
    GetHostMergeRequestDiff(slug, n),
    ListHostMRComments(slug, n),
    rv.account ? Promise.resolve(rv.account) : GetHostAccount(),
    ListHostWorkflowRuns(slug, ""),
  ]);
  if (token !== openToken) return false;
  if (mrR.status === "rejected") {
    rv.root.innerHTML = `<button type="button" class="mrr-back" data-action="back">‹ Merge requests</button>
      <div class="mrr-error">${escapeHtml(String(mrR.reason))}</div>`;
    return false;
  }
  rv.mr = mrR.value;
  rv.files = diffR.status === "fulfilled" ? parseUnifiedDiff(diffR.value) : [];
  rv.diffError = diffR.status === "rejected" ? String(diffR.reason) : "";
  rv.comments = comR.status === "fulfilled" ? comR.value || [] : [];
  rv.commentsError = comR.status === "rejected" ? String(comR.reason) : "";
  rv.account = acctR.status === "fulfilled" ? acctR.value : null;
  applyRuns(runsR);
  derive();
  return true;
}

function applyRuns(res) {
  if (res.status === "fulfilled") {
    const src = rv.mr.sourceBranch;
    rv.runs = (res.value || []).filter(
      (r) => (!r.event || r.event === "merge_request" || r.event === "push") && runRef(r.ref) === src
    );
    rv.runsError = "";
  } else {
    rv.runsError = String(res.reason);
  }
}

async function reload() {
  const ok = await load();
  if (ok) renderAll();
}

/* ———————————————————— Timers ———————————————————— */

function stopTimers() {
  if (!rv) return;
  clearInterval(rv.timers.tick);
  clearTimeout(rv.timers.poll);
  rv.timers.tick = null;
  rv.timers.poll = null;
}

function alive() {
  return rv && rv.root && rv.root.isConnected;
}

function startTimers() {
  stopTimers();
  const active = rv.runs.some((r) => r.status === "running" || r.status === "queued");
  if (!active) return;
  rv.timers.tick = setInterval(() => {
    if (!alive()) return stopTimers();
    rv.root.querySelectorAll("[data-since]").forEach((el) => {
      el.textContent = fmtElapsed(el.dataset.since);
    });
  }, 1000);
  const token = rv.token;
  rv.timers.poll = setTimeout(async () => {
    if (!alive() || token !== openToken) return;
    const res = await Promise.allSettled([ListHostWorkflowRuns(rv.project.slug, "")]);
    if (!alive() || token !== openToken) return;
    applyRuns(res[0]);
    renderHead();
    renderBar();
    renderSide();
    if (rv.tab === "pipelines") renderMain();
    startTimers();
  }, RUN_POLL_MS);
}

/* ———————————————————— Rendering ———————————————————— */

function slot(name) {
  return rv.root.querySelector(`[data-slot="${name}"]`);
}

function renderAll() {
  rv.root.innerHTML = `
    <button type="button" class="mrr-back" data-action="back">‹ Merge requests</button>
    <header class="mrr-head" data-slot="head"></header>
    <div class="mrr-bar" data-slot="bar"></div>
    <div class="mrr-grid">
      <div class="mrr-main" data-slot="main"></div>
      <aside class="mrr-side" data-slot="side"></aside>
    </div>`;
  renderHead();
  renderBar();
  renderMain();
  renderSide();
  startTimers();
}

function stateChip(s) {
  const label = s === "open" ? "Open" : s === "merged" ? "Merged" : s === "closed" ? "Closed" : s || "Unknown";
  return `<span class="mrr-state mrr-state-${escapeHtml(s)}">${escapeHtml(label)}</span>`;
}

function renderHead() {
  const mr = rv.mr;
  const open = mr.state === "open";
  const block = mergeBlock();
  const blocked = block.reasons.length > 0;
  const approved = approvers().has(String(me()).toLowerCase());
  const disabled = blocked || rv.busy ? "disabled" : "";
  const blockTitle = blocked ? `Merge blocked: ${block.reasons.join(", ")}` : "";

  let actions = "";
  if (open) {
    const approve = isAuthor()
      ? ""
      : approved
        ? `<button type="button" class="mrr-btn mrr-btn-secondary is-done" disabled>✓ Approved</button>`
        : `<button type="button" class="mrr-btn mrr-btn-secondary" data-action="approve" ${rv.busy ? "disabled" : ""}>Approve</button>`;
    actions = `${approve}
      <div class="mrr-split${rv.menuOpen ? " open" : ""}">
        <button type="button" class="mrr-btn mrr-btn-primary mrr-split-main" data-action="merge" data-squash="0" ${disabled} title="${escapeHtml(blockTitle)}">Merge</button>
        <button type="button" class="mrr-btn mrr-btn-primary mrr-split-caret" data-action="merge-menu" aria-haspopup="menu" aria-expanded="${rv.menuOpen}" aria-label="More merge options" ${rv.busy ? "disabled" : ""}>▾</button>
        <div class="mrr-menu" role="menu" ${rv.menuOpen ? "" : "hidden"}>
          <button type="button" role="menuitem" class="mrr-menu-item" data-action="merge" data-squash="0" ${disabled}>
            <strong>Merge now</strong><span>Merge commit or fast-forward into ${escapeHtml(mr.targetBranch)}</span>
          </button>
          <button type="button" role="menuitem" class="mrr-menu-item" data-action="merge" data-squash="1" ${disabled}>
            <strong>Squash and merge</strong><span>Land all commits as one</span>
          </button>
          ${
            block.running
              ? `<button type="button" role="menuitem" class="mrr-menu-item" disabled title="Not supported by this host yet">
                  <strong>Merge when pipeline passes</strong><span>Not available on this host yet</span>
                </button>`
              : ""
          }
        </div>
      </div>`;
  } else if (mr.state === "merged" && mr.mergeCommit) {
    actions = `<span class="mrr-merged-note">Merged as <code>${escapeHtml(shortSHA(mr.mergeCommit))}</code></span>`;
  }

  const blockLine =
    open && blocked
      ? `<div class="mrr-blocked" role="status">
          <span class="mrr-blocked-icon" aria-hidden="true">!</span>
          <span>Merge blocked: ${escapeHtml(block.reasons.join(" · "))}</span>
          ${block.conflicts ? `<button type="button" class="mrr-btn mrr-btn-sm mrr-btn-warn" data-action="resolve-conflicts">Resolve conflicts</button>` : ""}
          ${block.reasons.includes("checks failed") ? `<button type="button" class="mrr-link" data-action="view-logs">View logs</button>` : ""}
        </div>`
      : "";

  slot("head").innerHTML = `
    <div class="mrr-head-main">
      <h1 class="mrr-title">${escapeHtml(mr.title || "Untitled")} <span class="mrr-num">!${escapeHtml(mr.number)}</span></h1>
      <div class="mrr-sub">
        ${stateChip(mr.state)}
        ${avatarHTML(mr.author || "?", "mrr-avatar-sm")}
        <span class="mrr-sub-text">${escapeHtml(mr.author || "Someone")} ${open ? "wants to merge" : mr.state === "merged" ? "merged" : "proposed merging"}
          <span class="mrr-branch mrr-branch-src">${escapeHtml(mr.sourceBranch)}</span> into
          <span class="mrr-branch mrr-branch-dst">${escapeHtml(mr.targetBranch)}</span></span>
      </div>
      ${blockLine}
    </div>
    <div class="mrr-actions">${actions}</div>`;
}

function renderBar() {
  const files = rv.files;
  const { adds, dels } = diffTotals(files);
  const pipes = pipelines().length;
  const tab = (id, label, count) =>
    `<button type="button" class="mrr-tab${rv.tab === id ? " active" : ""}" role="tab" aria-selected="${rv.tab === id}" data-action="tab" data-tab="${id}">${label}${
      count !== undefined ? ` <span class="mrr-tab-count">${count}</span>` : ""
    }</button>`;
  const modeSeg =
    rv.tab === "changes"
      ? `<div class="mrr-seg" role="group" aria-label="Diff layout">
          <button type="button" class="mrr-seg-btn${rv.mode === "inline" ? " active" : ""}" data-action="mode" data-mode="inline">Inline</button>
          <button type="button" class="mrr-seg-btn${rv.mode === "side" ? " active" : ""}" data-action="mode" data-mode="side">Side by side</button>
        </div>`
      : "";
  const stats =
    rv.tab === "changes"
      ? `<span class="mrr-stat">${plural(files.length, "file")} · <span class="add">+${adds}</span> <span class="del">−${dels}</span></span>`
      : "";
  slot("bar").innerHTML = `
    <div class="mrr-tabs" role="tablist">
      ${tab("conversation", "Conversation")}
      ${tab("changes", "Changes", files.length)}
      ${tab("pipelines", "Pipelines", pipes)}
    </div>
    ${modeSeg}
    ${stats}`;
}

function renderMain() {
  const el = slot("main");
  if (rv.tab === "conversation") el.innerHTML = conversationHTML();
  else if (rv.tab === "pipelines") el.innerHTML = pipelinesHTML();
  else el.innerHTML = changesHTML();
}

function renderSide() {
  slot("side").innerHTML = `${pipelineCardHTML()}${reviewersCardHTML()}${summaryCardHTML()}`;
}

/* ———— Changes tab ———— */

function threadsForFile(path) {
  return [...rv.threads.values()].filter((t) => t.path === path);
}

function changesHTML() {
  if (rv.diffError) return `<div class="mrr-card mrr-empty">${escapeHtml(rv.diffError)}</div>`;
  if (!rv.files.length) return `<div class="mrr-card mrr-empty">No changes between these branches.</div>`;
  const known = new Set(rv.files.map((f) => f.path));
  const orphans = [...rv.threads.values()].filter((t) => !known.has(t.path));
  return `<div class="mrr-diff mrr-diff-${rv.mode}">
      ${rv.files.map((f, i) => fileHTML(f, i)).join("")}
    </div>
    ${
      orphans.length
        ? `<p class="mrr-hint">${plural(orphans.length, "thread")} on files no longer in this diff. See Conversation.</p>`
        : ""
    }
    ${rv.commentsError ? `<p class="mrr-hint">Comments unavailable: ${escapeHtml(rv.commentsError)}</p>` : ""}`;
}

function fileHTML(f, idx) {
  const open = rv.expanded.has(idx);
  const threads = threadsForFile(f.path);
  const unresolved = threads.filter((t) => !t.resolved).length;
  const statusChip =
    f.status === "added"
      ? `<span class="mrr-file-chip add">new</span>`
      : f.status === "deleted"
        ? `<span class="mrr-file-chip del">deleted</span>`
        : f.status === "renamed"
          ? `<span class="mrr-file-chip">renamed from ${escapeHtml(f.oldPath)}</span>`
          : "";
  const head = `<button type="button" class="mrr-file-head" data-action="toggle-file" data-file="${idx}" aria-expanded="${open}">
      <span class="mrr-caret">${open ? "▾" : "▸"}</span>
      <span class="mrr-file-path">${escapeHtml(f.path)}</span>
      ${statusChip}
      ${threads.length ? `<span class="mrr-file-chip" title="${plural(threads.length, "thread")}">💬 ${unresolved || threads.length}</span>` : ""}
      <span class="mrr-file-stat"><span class="add">+${f.adds}</span> <span class="del">−${f.dels}</span></span>
    </button>`;
  if (!open) return `<section class="mrr-file">${head}</section>`;
  return `<section class="mrr-file is-open">${head}<div class="mrr-file-body">${fileBodyHTML(f, threads)}</div></section>`;
}

function addBtn(path, side, line, label) {
  if (!line || rv.commentsError) return "";
  return `<button type="button" class="mrr-add" data-action="compose" data-path="${escapeHtml(path)}" data-side="${side}" data-line="${line}" aria-label="Comment on ${label} line ${line}" title="Comment on this line">+</button>`;
}

function fileBodyHTML(f, threads) {
  if (f.binary) return `<div class="mrr-file-note">Binary file changed.</div>`;
  if (!f.hunks.length) {
    return `<div class="mrr-file-note">${f.status === "renamed" ? "File renamed without changes." : "No textual changes."}</div>`;
  }
  const placed = new Set();
  const rows = [];
  let count = 0;
  const after = (anchors) => {
    for (const a of anchors) {
      const key = threadKey(f.path, a.side, a.line);
      const t = rv.threads.get(key);
      if (t && !placed.has(key)) {
        placed.add(key);
        rows.push(threadRowHTML(t));
      }
      if (rv.composer && rv.composer.key === key && !placed.has(`c:${key}`)) {
        placed.add(`c:${key}`);
        rows.push(composerRowHTML(rv.composer));
      }
    }
  };

  outer: for (let hi = 0; hi < f.hunks.length; hi++) {
    const h = f.hunks[hi];
    if (hi > 0) {
      rows.push(`<div class="mrr-fold"><span>⋯</span>${h.section ? `<code>${escapeHtml(h.section)}</code>` : ""}</div>`);
    }
    const units = rv.mode === "side" ? sideUnits(h.lines) : h.lines.map((l) => ({ inline: l }));
    for (const u of units) {
      if (++count > MAX_FILE_ROWS) {
        rows.push(`<div class="mrr-fold">Diff truncated. ${plural(totalLines(f) - MAX_FILE_ROWS, "more line")} not shown.</div>`);
        break outer;
      }
      if (u.inline) {
        const l = u.inline;
        const anchor = l.op === "remove" ? { side: "old", line: l.oldNo } : { side: "new", line: l.newNo };
        rows.push(`<div class="mrr-row ${l.op}">
            <span class="mrr-ln">${l.oldNo || ""}</span><span class="mrr-ln">${l.newNo || ""}</span>
            <span class="mrr-code">${escapeHtml(l.text) || " "}</span>
            ${addBtn(f.path, anchor.side, anchor.line, anchor.side)}
          </div>`);
        after([anchor]);
      } else {
        const { left, right } = u;
        const anchors = [];
        const half = (l, which) => {
          if (!l) return `<div class="mrr-half blank"><span class="mrr-ln"></span><span class="mrr-code"></span></div>`;
          const isOld = which === "left";
          const no = isOld ? l.oldNo : l.newNo;
          const anchor = l.op === "remove" ? { side: "old", line: l.oldNo } : { side: "new", line: l.newNo };
          if (!anchors.some((a) => a.side === anchor.side && a.line === anchor.line)) anchors.push(anchor);
          return `<div class="mrr-half ${l.op}"><span class="mrr-ln">${no || ""}</span><span class="mrr-code">${
            escapeHtml(l.text) || " "
          }</span>${addBtn(f.path, anchor.side, anchor.line, anchor.side)}</div>`;
        };
        rows.push(`<div class="mrr-srow">${half(left, "left")}${half(right, "right")}</div>`);
        after(anchors);
      }
    }
  }

  const outdated = threads.filter((t) => !placed.has(t.key));
  if (outdated.length) {
    rows.push(`<div class="mrr-fold mrr-fold-label">Comments on lines outside this diff</div>`);
    for (const t of outdated) rows.push(threadRowHTML(t, true));
  }
  if (rv.composer && rv.composer.path === f.path && !placed.has(`c:${rv.composer.key}`)) {
    rows.push(composerRowHTML(rv.composer));
  }
  return rows.join("");
}

function totalLines(f) {
  return f.hunks.reduce((n, h) => n + h.lines.length, 0);
}

/** Pairs removed/added runs for side-by-side, like the working-tree diff. */
function sideUnits(lines) {
  const out = [];
  let i = 0;
  while (i < lines.length) {
    const l = lines[i];
    if (l.op === "context") {
      out.push({ left: l, right: l });
      i++;
      continue;
    }
    const removed = [];
    const added = [];
    while (i < lines.length && lines[i].op !== "context") {
      (lines[i].op === "remove" ? removed : added).push(lines[i]);
      i++;
    }
    const n = Math.max(removed.length, added.length);
    for (let k = 0; k < n; k++) out.push({ left: removed[k] || null, right: added[k] || null });
  }
  return out;
}

function commentHTML(c) {
  return `<div class="mrr-tc${c.queued ? " is-queued" : ""}">
      ${avatarHTML(c.author || "?")}
      <div class="mrr-tc-main">
        <div class="mrr-tc-head"><strong>${escapeHtml(c.author || "You")}</strong><span class="mrr-faint">· ${escapeHtml(
          relTime(c.createdAt)
        )}</span>${c.queued ? `<span class="mrr-sending">sending</span>` : ""}</div>
        <div class="mrr-tc-body">${bodyHTML(c.text)}</div>
      </div>
    </div>`;
}

function threadRowHTML(t, outdated = false) {
  const where = outdated ? `<div class="mrr-thread-where">${t.side === "old" ? "Old" : "New"} line ${t.line}</div>` : "";
  if (t.resolved && !rv.shownResolved.has(t.key)) {
    return `<div class="mrr-thread-row" data-thread-key="${escapeHtml(t.key)}">
        <button type="button" class="mrr-thread-collapsed" data-action="show-resolved" data-key="${escapeHtml(t.key)}">
          <span class="mrr-check">✓</span> Resolved${t.resolvedBy ? ` by ${escapeHtml(t.resolvedBy)}` : ""} · ${plural(t.comments.length, "comment")}
          <span class="mrr-link">Show</span>
        </button>
      </div>`;
  }
  const replying = rv.replyTo === t.key;
  return `<div class="mrr-thread-row" data-thread-key="${escapeHtml(t.key)}">
      <div class="mrr-thread${t.resolved ? " is-resolved" : ""}">
        ${where}
        ${t.comments.map(commentHTML).join("")}
        ${
          replying
            ? `<form class="mrr-composer mrr-composer-inline" data-form="reply" data-key="${escapeHtml(t.key)}">
                <textarea rows="2" placeholder="Reply…" aria-label="Reply"></textarea>
                <div class="mrr-composer-actions">
                  <button type="button" class="mrr-btn mrr-btn-ghost" data-action="cancel-reply">Cancel</button>
                  <button type="submit" class="mrr-btn mrr-btn-primary mrr-btn-sm">Reply</button>
                </div>
              </form>`
            : `<div class="mrr-thread-actions">
                <button type="button" class="mrr-btn mrr-btn-chip" data-action="reply" data-key="${escapeHtml(t.key)}">Reply</button>
                ${
                  t.resolved
                    ? `<button type="button" class="mrr-btn mrr-btn-chip" data-action="hide-resolved" data-key="${escapeHtml(t.key)}">Hide resolved</button>`
                    : `<button type="button" class="mrr-btn mrr-btn-chip" data-action="resolve" data-key="${escapeHtml(t.key)}">Resolve thread</button>`
                }
              </div>`
        }
      </div>
    </div>`;
}

function composerRowHTML(c) {
  return `<div class="mrr-thread-row">
      <form class="mrr-composer mrr-thread" data-form="thread">
        <div class="mrr-thread-where">Comment on ${c.side === "old" ? "old" : "new"} line ${c.line}</div>
        <textarea rows="3" placeholder="Leave a comment on this line" aria-label="Line comment"></textarea>
        <div class="mrr-composer-actions">
          <span class="mrr-faint">Ctrl+Enter to send</span>
          <button type="button" class="mrr-btn mrr-btn-ghost" data-action="cancel-compose">Cancel</button>
          <button type="submit" class="mrr-btn mrr-btn-primary mrr-btn-sm">Comment</button>
        </div>
      </form>
    </div>`;
}

/* ———— Conversation tab ———— */

function conversationHTML() {
  const mr = rv.mr;
  const fileIndex = new Map(rv.files.map((f, i) => [f.path, i]));
  const items = rv.items
    .map((it) => {
      if (it.kind === "approve") {
        return `<li class="mrr-event"><span class="mrr-check ok">✓</span><strong>${escapeHtml(it.author)}</strong> approved these changes<span class="mrr-faint">· ${escapeHtml(
          relTime(it.createdAt)
        )}</span>${it.queued ? `<span class="mrr-sending">sending</span>` : ""}</li>`;
      }
      if (it.kind === "resolve") {
        return `<li class="mrr-event"><span class="mrr-check">✓</span><strong>${escapeHtml(it.author)}</strong> resolved a thread on <code>${escapeHtml(
          it.path
        )}:${it.line}</code><span class="mrr-faint">· ${escapeHtml(relTime(it.createdAt))}</span></li>`;
      }
      const anchor =
        it.kind === "thread"
          ? fileIndex.has(it.path)
            ? `<button type="button" class="mrr-anchor" data-action="goto-thread" data-key="${escapeHtml(
                threadKey(it.path, it.side, it.line)
              )}" data-file="${fileIndex.get(it.path)}">${escapeHtml(it.path)}:${it.line}</button>`
            : `<span class="mrr-anchor is-stale">${escapeHtml(it.path)}:${it.line}</span>`
          : "";
      return `<li class="mrr-card mrr-comment${it.queued ? " is-queued" : ""}">
          ${avatarHTML(it.author || "?")}
          <div class="mrr-tc-main">
            <div class="mrr-tc-head"><strong>${escapeHtml(it.author || "You")}</strong><span class="mrr-faint">· ${escapeHtml(
              relTime(it.createdAt)
            )}</span>${anchor}${it.queued ? `<span class="mrr-sending">sending</span>` : ""}</div>
            <div class="mrr-tc-body">${bodyHTML(it.text)}</div>
          </div>
        </li>`;
    })
    .join("");

  return `<div class="mrr-convo">
      <article class="mrr-card mrr-desc">
        <div class="mrr-tc-head">${avatarHTML(mr.author || "?")}<strong>${escapeHtml(mr.author || "Someone")}</strong>
          <span class="mrr-faint">opened this merge request · ${escapeHtml(relTime(mr.createdAt))}</span></div>
        <div class="mrr-desc-body">${mr.description ? bodyHTML(mr.description) : `<span class="mrr-faint">No description provided.</span>`}</div>
      </article>
      ${rv.commentsError ? `<p class="mrr-hint">Comments unavailable: ${escapeHtml(rv.commentsError)}</p>` : ""}
      ${items ? `<ol class="mrr-timeline">${items}</ol>` : `<p class="mrr-hint">No comments yet.</p>`}
      <form class="mrr-card mrr-composer" data-form="general">
        <textarea rows="3" placeholder="Leave a comment" aria-label="Comment"></textarea>
        <div class="mrr-composer-actions">
          <span class="mrr-faint">Ctrl+Enter to send</span>
          <button type="submit" class="mrr-btn mrr-btn-primary mrr-btn-sm">Comment</button>
        </div>
      </form>
    </div>`;
}

/* ———— Pipelines tab ———— */

function statusLabel(s) {
  return s === "none" ? "no runs" : s || "unknown";
}

function pipelinesHTML() {
  if (rv.runsError) return `<div class="mrr-card mrr-empty">Couldn't load pipelines: ${escapeHtml(rv.runsError)}</div>`;
  const groups = pipelines();
  if (!groups.length) {
    return `<div class="mrr-card mrr-empty">No pipelines for <code>${escapeHtml(rv.mr.sourceBranch)}</code> yet.
      Runs come from <code>.strata/workflows/*.yml</code> on push or when a merge request opens.</div>`;
  }
  return `<div class="mrr-pipes">${groups
    .map(
      (g) => `<section class="mrr-card mrr-pipe-group">
        <div class="mrr-pipe-group-head">
          <span class="mrr-dot ${escapeHtml(g.status)}"></span>
          <strong>Pipeline #${g.id}</strong>
          <span class="mrr-faint">${escapeHtml(shortSHA(g.sha))} · ${escapeHtml(g.event || "")} · ${escapeHtml(relTime(g.createdAt))}</span>
          <span class="mrr-pipe-status ${escapeHtml(g.status)}">${escapeHtml(statusLabel(g.status))}</span>
          ${rv.onOpenPipeline ? `<button type="button" class="mrr-link" data-action="open-pipeline" data-pipeline="${g.id}">Open pipeline</button>` : ""}
        </div>
        <ul class="mrr-run-list">${g.runs.map(runRowHTML).join("")}</ul>
      </section>`
    )
    .join("")}</div>`;
}

function runRowHTML(r) {
  const open = rv.openRun === r.id;
  const time =
    r.status === "running" && r.startedAt
      ? `<span data-since="${escapeHtml(r.startedAt)}">${fmtElapsed(r.startedAt)}</span>`
      : r.startedAt && r.finishedAt
        ? fmtElapsed(r.startedAt, r.finishedAt)
        : "";
  const log = rv.logs.get(r.id);
  return `<li class="mrr-run-item${open ? " open" : ""}">
      <button type="button" class="mrr-run" data-action="open-run" data-run="${r.id}" aria-expanded="${open}">
        <span class="mrr-dot ${escapeHtml(r.status)}"></span>
        <span class="mrr-run-name">${escapeHtml(r.workflow)}</span>
        <span class="mrr-faint">#${r.id}</span>
        ${r.required ? `<span class="mrr-file-chip">required</span>` : ""}
        <span class="mrr-run-status ${escapeHtml(r.status)}">${escapeHtml(r.status)}</span>
        <span class="mrr-run-time">${time}</span>
      </button>
      ${
        open
          ? `<div class="mrr-log">
              <div class="mrr-log-bar"><span>Log · ${escapeHtml(r.workflow)} #${r.id}</span>
                <button type="button" class="mrr-link" data-action="refresh-log" data-run="${r.id}">Refresh</button></div>
              <pre class="mrr-log-text">${log === undefined ? "Loading…" : escapeHtml(log || "(empty)")}</pre>
            </div>`
          : ""
      }
    </li>`;
}

/* ———— Sidebar ———— */

function pipelineCardHTML() {
  const latest = pipelines()[0];
  if (!latest) {
    return `<section class="mrr-card mrr-side-card">
        <div class="mrr-eyebrow">Pipeline</div>
        <p class="mrr-side-empty">${rv.runsError ? "Pipelines unavailable." : `No runs for ${escapeHtml(rv.mr.sourceBranch)}.`}</p>
      </section>`;
  }
  return `<section class="mrr-card mrr-side-card">
      <div class="mrr-eyebrow">Pipeline #${latest.id}</div>
      <ul class="mrr-pipe-list">${latest.latest
        .map((r) => {
          const extra =
            r.status === "running" && r.startedAt
              ? ` <span data-since="${escapeHtml(r.startedAt)}">${fmtElapsed(r.startedAt)}</span>`
              : "";
          return `<li><span class="mrr-dot ${escapeHtml(r.status)}"></span>${escapeHtml(r.workflow)} · ${escapeHtml(r.status)}${extra}</li>`;
        })
        .join("")}</ul>
      <button type="button" class="mrr-card-btn" data-action="view-logs">View logs</button>
    </section>`;
}

function reviewersCardHTML() {
  const author = rv.mr.author || "";
  const ok = approvers();
  const last = new Map();
  for (const it of rv.items) if (it.author) last.set(it.author.toLowerCase(), { name: it.author, at: timeOf(it.createdAt) });
  const authorLast = last.get(author.toLowerCase())?.at || 0;
  const people = [...last.values()].filter((p) => !sameUser(p.name, author));

  const rows = people
    .map((p) => {
      const key = p.name.toLowerCase();
      const [label, cls] = ok.has(key) ? ["Approved", "ok"] : authorLast > p.at ? ["Waiting", "wait"] : ["Commented", "note"];
      return `<li>${avatarHTML(p.name, "mrr-avatar-sm")}<span class="mrr-rev-name">${escapeHtml(p.name)}</span><span class="mrr-rev-status ${cls}">${label}</span></li>`;
    })
    .join("");
  return `<section class="mrr-card mrr-side-card">
      <div class="mrr-eyebrow">Reviewers</div>
      ${rows ? `<ul class="mrr-rev-list">${rows}</ul>` : `<p class="mrr-side-empty">No reviewers yet.</p>`}
      ${
        author
          ? `<ul class="mrr-rev-list mrr-rev-author"><li>${avatarHTML(author, "mrr-avatar-sm")}<span class="mrr-rev-name">${escapeHtml(
              author
            )}</span><span class="mrr-rev-status">Author</span></li></ul>`
          : ""
      }
    </section>`;
}

function summaryCardHTML() {
  const text = heuristicSummary({ title: rv.mr.title, description: rv.mr.description, files: rv.files }, rv.summaryVariant);
  return `<section class="mrr-card mrr-side-card mrr-ai">
      <div class="mrr-eyebrow mrr-ai-eyebrow"><span class="mrr-sparkle" aria-hidden="true">✦</span> AI summary</div>
      <p class="mrr-ai-text">${escapeHtml(text)}</p>
      <div class="mrr-ai-foot">
        <span title="Built on this device from the title, description and diff. No model is called.">Generated locally</span>
        <button type="button" class="mrr-link" data-action="regen">Regenerate</button>
      </div>
    </section>`;
}

/* ———————————————————— Actions ———————————————————— */

async function postComment(body) {
  const res = await AddHostMRComment(rv.project.slug, rv.number, body);
  if (res?.queued) {
    pendingList().push({
      id: `pending-${Date.now()}`,
      author: me() || "You",
      body: body.trim(),
      createdAt: new Date().toISOString(),
      queued: true,
    });
    rv.toast("Offline: comment saved and will post when connected");
  } else if (res?.comment) {
    rv.comments.push(res.comment);
  }
  derive();
  return res;
}

function setBusy(on, form) {
  rv.busy = on;
  if (form) form.querySelectorAll("button, textarea").forEach((el) => (el.disabled = on));
}

async function doMerge(squash) {
  const block = mergeBlock();
  if (block.reasons.length) {
    rv.toast(`Merge blocked: ${block.reasons.join(", ")}`);
    return;
  }
  const label = squash ? "Squash and merge" : "Merge";
  if (!window.confirm(`${label} !${rv.mr.number} into ${rv.mr.targetBranch}?`)) return;
  rv.menuOpen = false;
  setBusy(true);
  renderHead();
  try {
    await MergeHostMergeRequest(rv.project.slug, rv.mr.number, squash);
    rv.toast(squash ? `Squash-merged !${rv.mr.number}` : `Merged !${rv.mr.number}`);
  } catch (err) {
    const msg = String(err);
    rv.toast(msg.includes("merge conflict") ? "This merge has conflicts. Resolve them, then try again." : msg);
  }
  setBusy(false);
  await reload();
}

async function doApprove() {
  setBusy(true);
  renderHead();
  try {
    const res = await postComment(APPROVE_BODY);
    if (!res?.queued) rv.toast(`Approved !${rv.mr.number}`);
  } catch (err) {
    rv.toast(String(err));
  }
  setBusy(false);
  renderHead();
  renderSide();
  if (rv.tab === "conversation") renderMain();
}

async function openRunLog(id, force = false) {
  rv.openRun = id;
  if (force) rv.logs.delete(id);
  renderMain();
  if (rv.logs.has(id)) return;
  try {
    const text = await GetHostWorkflowRunLog(rv.project.slug, id);
    rv.logs.set(id, text || "");
  } catch (err) {
    rv.logs.set(id, `Couldn't load log: ${err}`);
  }
  if (alive() && rv.tab === "pipelines" && rv.openRun === id) renderMain();
}

function openPipeline(group, run) {
  stopTimers();
  rv.onOpenPipeline({
    project: rv.project,
    commitSha: group.sha,
    ref: runRef(run?.ref) || rv.mr.sourceBranch,
    runId: run?.id || 0,
    mrNumber: rv.number,
  });
}

function viewLogs() {
  const latest = pipelines()[0];
  if (latest && rv.onOpenPipeline) {
    const pick =
      latest.latest.find((r) => r.status === "failed") || latest.latest.find((r) => r.status === "running") || latest.latest[0];
    return openPipeline(latest, pick);
  }
  rv.tab = "pipelines";
  renderBar();
  if (!latest) return renderMain();
  const pick =
    latest.latest.find((r) => r.status === "failed") || latest.latest.find((r) => r.status === "running") || latest.latest[0];
  openRunLog(pick.id);
}

function gotoThread(key, fileIdx) {
  rv.tab = "changes";
  rv.expanded.add(fileIdx);
  rv.shownResolved.add(key);
  renderBar();
  renderMain();
  const row = [...rv.root.querySelectorAll("[data-thread-key]")].find((el) => el.dataset.threadKey === key);
  if (row) {
    row.scrollIntoView({ block: "center", behavior: "smooth" });
    row.classList.add("flash");
  }
}

function focusComposer(selector) {
  requestAnimationFrame(() => rv.root.querySelector(selector)?.focus());
}

function bindRoot(root) {
  root.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-action]");
    if (rv.menuOpen && !e.target.closest(".mrr-split")) {
      rv.menuOpen = false;
      renderHead();
    }
    if (!btn || btn.disabled || !root.contains(btn)) return;
    const d = btn.dataset;
    switch (d.action) {
      case "back":
        stopTimers();
        rv.onBack();
        break;
      case "tab":
        rv.tab = d.tab;
        renderBar();
        renderMain();
        break;
      case "mode":
        rv.mode = d.mode === "side" ? "side" : "inline";
        try {
          localStorage.setItem(DIFF_MODE_KEY, rv.mode);
        } catch {
          /* storage unavailable */
        }
        renderBar();
        renderMain();
        break;
      case "toggle-file": {
        const i = Number(d.file);
        if (rv.expanded.has(i)) rv.expanded.delete(i);
        else rv.expanded.add(i);
        renderMain();
        break;
      }
      case "compose": {
        const anchor = { path: d.path, side: d.side, line: Number(d.line) };
        rv.composer = { ...anchor, key: threadKey(anchor.path, anchor.side, anchor.line) };
        rv.replyTo = null;
        renderMain();
        focusComposer('[data-form="thread"] textarea');
        break;
      }
      case "cancel-compose":
        rv.composer = null;
        renderMain();
        break;
      case "reply":
        rv.replyTo = d.key;
        rv.composer = null;
        renderMain();
        focusComposer('[data-form="reply"] textarea');
        break;
      case "cancel-reply":
        rv.replyTo = null;
        renderMain();
        break;
      case "resolve":
        resolveThread(d.key);
        break;
      case "show-resolved":
        rv.shownResolved.add(d.key);
        renderMain();
        break;
      case "hide-resolved":
        rv.shownResolved.delete(d.key);
        renderMain();
        break;
      case "goto-thread":
        gotoThread(d.key, Number(d.file));
        break;
      case "merge-menu":
        rv.menuOpen = !rv.menuOpen;
        renderHead();
        if (rv.menuOpen) focusComposer(".mrr-menu-item:not(:disabled)");
        break;
      case "merge":
        rv.menuOpen = false;
        doMerge(d.squash === "1");
        break;
      case "approve":
        doApprove();
        break;
      case "resolve-conflicts":
        stopTimers();
        rv.onResolveConflicts();
        break;
      case "view-logs":
        viewLogs();
        break;
      case "open-pipeline": {
        const group = pipelines().find((g) => g.id === Number(d.pipeline));
        if (group && rv.onOpenPipeline) openPipeline(group, group.latest[0]);
        break;
      }
      case "open-run": {
        const id = Number(d.run);
        if (rv.openRun === id) {
          rv.openRun = null;
          renderMain();
        } else {
          openRunLog(id);
        }
        break;
      }
      case "refresh-log":
        openRunLog(Number(d.run), true);
        break;
      case "regen":
        rv.summaryVariant++;
        renderSide();
        break;
    }
  });

  root.addEventListener("submit", (e) => {
    const form = e.target.closest("form[data-form]");
    if (!form) return;
    e.preventDefault();
    submitForm(form);
  });

  root.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      if (rv.menuOpen) {
        rv.menuOpen = false;
        renderHead();
        root.querySelector(".mrr-split-caret")?.focus();
      } else if (e.target.closest('[data-form="thread"]')) {
        rv.composer = null;
        renderMain();
      } else if (e.target.closest('[data-form="reply"]')) {
        rv.replyTo = null;
        renderMain();
      }
      return;
    }
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && e.target.matches("textarea")) {
      const form = e.target.closest("form[data-form]");
      if (form) {
        e.preventDefault();
        submitForm(form);
      }
    }
  });
}

async function submitForm(form) {
  if (rv.busy) return;
  const box = form.querySelector("textarea");
  const text = box.value.trim();
  if (!text) {
    box.focus();
    return;
  }
  let body = text;
  if (form.dataset.form === "thread") {
    body = threadPrefix(rv.composer) + text;
  } else if (form.dataset.form === "reply") {
    const t = rv.threads.get(form.dataset.key);
    if (!t) return;
    body = threadPrefix(t) + text;
  }
  setBusy(true, form);
  try {
    const res = await postComment(body);
    if (!res?.queued) rv.toast(form.dataset.form === "general" ? "Comment posted" : "Comment added");
    if (form.dataset.form === "thread") rv.composer = null;
    if (form.dataset.form === "reply") rv.replyTo = null;
    setBusy(false);
    renderMain();
    renderSide();
  } catch (err) {
    setBusy(false, form);
    rv.toast(String(err));
  }
}

async function resolveThread(key) {
  const t = rv.threads.get(key);
  if (!t || rv.busy) return;
  setBusy(true);
  try {
    await postComment(resolveMarker(t));
    rv.shownResolved.delete(key);
  } catch (err) {
    rv.toast(String(err));
  }
  setBusy(false);
  renderMain();
}
