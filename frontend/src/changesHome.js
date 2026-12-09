/**
 * Changes home (Screen 2) + shared top bar + sidebar footer.
 *
 * Owns: repo / branch switchers, Fetch / Pull / Push, sync indicator, offline banner,
 * working-tree changes list, snapshots-since-commit panel, commit box, working-tree
 * diff, and the "waiting to send" outbox. main.js only wires navigation around it.
 */
import {
  ListFiles,
  LinkGitRepo,
  ListGitRepos,
  GetGitStatus,
  ListGitBranches,
  GitCheckoutBranch,
  GitFetchRemote,
  GitPullRemote,
  GitPushRemote,
  GitCommitSelected,
  DiffWorkingTree,
  GetSyncStatus,
  ListOutbox,
  CancelOutboxItem,
  ListSnapshotsSinceCommit,
  GetHostAccount,
} from "../wailsjs/go/main/App.js";
import { applyMergeLockToTopBar, isMergeInProgress } from "./conflictResolver.js";

const $ = (id) => document.getElementById(id);

const REPO_KEY = "strata.activeRepo";
const POLL_MS = 15000;
const MAX_DIFF_LINES = 2000;

const state = {
  inited: false,
  opts: { toast: () => {}, onNavigate: () => {}, onRepoChanged: () => {} },
  repos: [],
  root: "",
  status: null, // GitStatusInfo | null
  branches: [],
  sync: null,
  outbox: [],
  snaps: [],
  account: null,
  unchecked: new Set(),
  selected: null,
  diffToken: 0,
  diffFor: null,
  refreshing: false,
  pending: false,
  busy: false,
};

/* ———————————————————— Helpers ———————————————————— */

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function baseName(path) {
  const parts = String(path || "").replace(/\\/g, "/").split("/");
  return parts[parts.length - 1] || String(path || "");
}

function normRoot(p) {
  return String(p || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();
}

function plural(n, one, many = `${one}s`) {
  return `${n} ${n === 1 ? one : many}`;
}

function extBadge(path) {
  const name = baseName(path);
  const dot = name.lastIndexOf(".");
  if (dot <= 0 || dot === name.length - 1) return "FILE";
  return name.slice(dot + 1, dot + 4).toUpperCase();
}

function ago(iso) {
  if (!iso) return "never";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "never";
  const sec = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
  if (sec < 45) return "just now";
  if (sec < 3600) return `${Math.max(1, Math.round(sec / 60))} min ago`;
  if (sec < 86400) return `${Math.round(sec / 3600)} h ago`;
  if (sec < 86400 * 7) return `${Math.round(sec / 86400)} d ago`;
  return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

function clock(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
}

function highlightLine(text, path) {
  const escaped = escapeHtml(String(text ?? "").replace(/\r$/, ""));
  const ext = (baseName(path).split(".").pop() || "").toLowerCase();
  if (!["go", "js", "ts", "jsx", "tsx", "py", "css", "html", "json", "sh", "rs", "java", "c", "cpp", "cs"].includes(ext)) {
    return escaped;
  }
  return escaped
    .replace(/(&quot;)(?:(?!&quot;).)*?&quot;/g, '<span class="tok-str">$&</span>')
    .replace(
      /\b(func|package|import|return|const|let|var|if|else|for|while|class|def|from|async|await|type|struct|interface|switch|case|nil|null|true|false|err)\b(?![^<]*<\/span>)/g,
      '<span class="tok-kw">$1</span>'
    )
    .replace(/(\/\/.*$)/, '<span class="tok-comment">$1</span>');
}

function toast(msg) {
  state.opts.toast?.(msg);
}

function errText(err) {
  return String(err?.message || err || "");
}

function files() {
  return state.status?.files || [];
}

function linked() {
  return !!(state.root && state.status?.linked);
}

function isOnline() {
  return state.sync ? !!state.sync.online : true;
}

function checkedPaths() {
  return files()
    .map((f) => f.path)
    .filter((p) => !state.unchecked.has(p));
}

/* ———————————————————— Loading ———————————————————— */

async function loadRepos() {
  try {
    state.repos = (await ListGitRepos()) || [];
  } catch {
    state.repos = [];
  }
  const stored = localStorage.getItem(REPO_KEY) || "";
  const pick =
    state.repos.find((r) => normRoot(r.rootPath) === normRoot(state.root)) ||
    state.repos.find((r) => normRoot(r.rootPath) === normRoot(stored)) ||
    state.repos[0];
  state.root = pick ? pick.rootPath : "";
  if (state.root) localStorage.setItem(REPO_KEY, state.root);
}

async function loadStatus() {
  if (!state.root) {
    state.status = null;
    return;
  }
  try {
    state.status = await GetGitStatus(state.root);
  } catch (err) {
    state.status = { available: true, linked: false, error: errText(err), files: [] };
  }
  const present = new Set(files().map((f) => f.path));
  for (const p of [...state.unchecked]) if (!present.has(p)) state.unchecked.delete(p);
  if (!state.selected || !present.has(state.selected)) {
    state.selected = files()[0]?.path || null;
  }
}

async function loadBranches() {
  if (!linked()) {
    state.branches = [];
    return;
  }
  try {
    state.branches = (await ListGitBranches(state.root)) || [];
  } catch {
    state.branches = [];
  }
}

async function loadSync() {
  try {
    state.sync = await GetSyncStatus();
  } catch {
    state.sync = null;
  }
}

async function loadOutbox() {
  try {
    state.outbox = (await ListOutbox()) || [];
  } catch {
    state.outbox = [];
  }
}

async function loadSnaps() {
  if (!linked()) {
    state.snaps = [];
    return;
  }
  try {
    state.snaps = (await ListSnapshotsSinceCommit(state.root, 50)) || [];
  } catch {
    state.snaps = [];
  }
}

async function loadAccount(force = false) {
  if (state.account && !force) return;
  try {
    state.account = await GetHostAccount();
  } catch {
    state.account = null;
  }
}

/**
 * Reload everything the Changes screen and shared chrome depend on.
 * Overlapping calls are coalesced into one trailing refresh.
 */
export async function refreshChangesHome({ account = false } = {}) {
  if (state.refreshing) {
    state.pending = true;
    return;
  }
  state.refreshing = true;
  try {
    do {
      state.pending = false;
      await loadRepos();
      await Promise.all([loadStatus(), loadSync(), loadOutbox(), loadAccount(account)]);
      await Promise.all([loadBranches(), loadSnaps()]);
      renderAll();
    } while (state.pending);
  } finally {
    state.refreshing = false;
  }
  if (linked() && state.selected) loadDiff(state.selected);
  else clearDiff();
}

export async function setActiveRepo(root) {
  state.root = root || "";
  if (state.root) localStorage.setItem(REPO_KEY, state.root);
  state.unchecked.clear();
  state.selected = null;
  state.diffFor = null;
  await refreshChangesHome();
  state.opts.onRepoChanged?.();
}

export function getActiveRepoRoot() {
  return state.root;
}

export function setNavBadge(nav, count) {
  const el = $(`badge-${nav}`);
  if (!el) return;
  const n = Number(count) || 0;
  el.textContent = n > 99 ? "99+" : String(n);
  el.classList.toggle("hidden", n <= 0);
}

export function setPipelinesActive(active) {
  $("dot-pipelines")?.classList.toggle("hidden", !active);
}

export function openQueue() {
  const card = $("outbox-card");
  if (!card) return;
  card.scrollIntoView({ block: "nearest", behavior: "smooth" });
  card.classList.remove("flash");
  void card.offsetWidth;
  card.classList.add("flash");
  card.focus({ preventScroll: true });
  setTimeout(() => card.classList.remove("flash"), 1600);
}

async function refreshSyncOnly() {
  const prev = state.sync;
  await Promise.all([loadSync(), loadOutbox()]);
  const changed =
    !prev ||
    !state.sync ||
    prev.online !== state.sync.online ||
    prev.outboxCount !== state.sync.outboxCount;
  if (changed) {
    await refreshChangesHome();
    state.opts.onRepoChanged?.();
    return;
  }
  renderTopBar();
  renderBanner();
}

/* ———————————————————— Rendering ———————————————————— */

function renderAll() {
  renderTopBar();
  renderSidebarMeta();
  renderBanner();
  renderChanges();
  renderSnaps();
  renderOutbox();
  updateCommitBox();
}

function renderTopBar() {
  const repoSel = $("repo-switcher");
  const branchSel = $("top-branch-select");
  const fetchBtn = $("top-fetch");
  const pullBtn = $("top-pull");
  const pushBtn = $("top-push");
  const online = isOnline();
  const st = state.status;
  const ok = linked();

  if (!state.repos.length) {
    repoSel.innerHTML = `<option value="">No repository linked</option>`;
    repoSel.disabled = true;
  } else {
    repoSel.disabled = false;
    repoSel.innerHTML = state.repos
      .map((r) => `<option value="${escapeHtml(r.rootPath)}" title="${escapeHtml(r.rootPath)}">${escapeHtml(r.label)}</option>`)
      .join("");
    repoSel.value = state.root;
  }

  if (!ok) {
    branchSel.innerHTML = `<option value="">—</option>`;
    branchSel.disabled = true;
  } else {
    const names = state.branches.length ? [...state.branches] : [];
    if (st.branch && !names.includes(st.branch)) names.unshift(st.branch);
    branchSel.disabled = false;
    branchSel.innerHTML = names
      .map((b) => `<option value="${escapeHtml(b)}">${escapeHtml(b)}</option>`)
      .join("");
    branchSel.value = st.branch || names[0] || "";
  }

  const behind = st?.behind || 0;
  const ahead = st?.ahead || 0;
  const queuedPush = state.outbox.some(
    (it) => it.kind === "git-push" && normRoot(parsePayload(it).root) === normRoot(state.root)
  );

  fetchBtn.disabled = !ok || !online;
  fetchBtn.title = online ? "Fetch from remote" : "Offline — reconnect to fetch";
  pullBtn.disabled = !ok || !online;
  pullBtn.textContent = behind > 0 ? `↓ Pull ${behind}` : "↓ Pull";
  pullBtn.title = online ? "Pull from remote" : "Offline — reconnect to pull";

  pushBtn.disabled = !ok;
  // Offline: Push stays clickable but reads as queued (mock correction).
  if (!online) {
    pushBtn.textContent = ahead > 0 ? `↑ Push ${ahead} (queued)` : "↑ Push (queued)";
  } else if (ahead > 0) {
    pushBtn.textContent = `↑ Push ${ahead}`;
  } else {
    pushBtn.textContent = queuedPush ? "↑ Push (queued)" : "↑ Push";
  }
  pushBtn.title = online ? "Push to remote" : "Offline — push will be queued and sent when you reconnect";

  const sync = $("top-sync");
  const text = $("top-sync-text");
  sync.classList.toggle("is-offline", !online);
  sync.classList.toggle("is-online", online);
  if (!state.sync) {
    text.textContent = "Sync unavailable";
  } else if (!online) {
    text.textContent = `Offline · last synced ${ago(state.sync.lastSynced)}`;
  } else if (state.sync.outboxCount > 0) {
    text.textContent = `Syncing ${plural(state.sync.outboxCount, "action")}…`;
  } else if (state.sync.lastSynced) {
    text.textContent = `Synced ${ago(state.sync.lastSynced)}`;
  } else {
    text.textContent = state.sync.message || "Online";
  }
  sync.title = state.sync?.lastError || state.sync?.message || "Sync status";
  applyMergeLockToTopBar();

  setNavBadge("changes", files().length);
  setNavBadge("branches", state.branches.length);
  setNavBadge("snapshots", state.snaps.length);
}

function accountInitials(acct) {
  const name = (acct?.displayName || acct?.username || "").trim();
  if (!name) return "S";
  const words = name.split(/\s+/).filter(Boolean);
  if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
  return name.slice(0, 2).toUpperCase();
}

function renderSidebarMeta() {
  const acct = state.account;
  const signed = !!acct?.signedIn;
  const who = signed ? acct.displayName || acct.username : "";
  $("user-avatar").textContent = accountInitials(signed ? acct : null);
  $("sidebar-user").textContent = signed ? `Signed in as ${acct.username || who}` : "Working locally";
  $("user-menu-head").textContent = signed ? `${who}${acct.username && who !== acct.username ? ` · ${acct.username}` : ""}` : "Working locally";

  let host = "";
  if (signed && acct.baseUrl) {
    try {
      host = new URL(acct.baseUrl).host;
    } catch {
      host = String(acct.baseUrl).replace(/^https?:\/\//, "");
    }
  }
  const repo = state.repos.find((r) => normRoot(r.rootPath) === normRoot(state.root));
  const repoName = repo ? baseName(repo.rootPath) : "";
  const label = [host, repoName].filter(Boolean).join("/") || "No repository";
  const hostEl = $("sidebar-host");
  hostEl.textContent = label;
  hostEl.title = state.root || label;
}

function renderBanner() {
  const el = $("offline-banner");
  const text = $("offline-text");
  const st = state.sync;
  if (!st) {
    el.classList.add("hidden");
    return;
  }
  const n = st.outboxCount || 0;
  if (!st.online) {
    el.classList.remove("hidden", "is-online");
    text.innerHTML =
      `<strong>You are offline.</strong> Everything is saved locally.` +
      (n > 0 ? ` ${plural(n, "action")} will send when you reconnect.` : "");
  } else if (n > 0) {
    el.classList.remove("hidden");
    el.classList.add("is-online");
    text.innerHTML = `<strong>Back online.</strong> Sending ${plural(n, "queued action")}…`;
  } else {
    el.classList.add("hidden");
  }
}

function renderChanges() {
  const list = $("changes-list");
  const empty = $("changes-empty");
  const emptyText = $("changes-empty-text");
  const linkBtn = $("changes-link-btn");
  const fs = files();
  $("changes-count").textContent = plural(fs.length, "file");

  if (!linked()) {
    list.innerHTML = "";
    empty.classList.remove("hidden");
    const noRepos = !state.repos.length;
    emptyText.textContent = noRepos
      ? "No repository linked yet. Link the Git repository that contains your tracked files."
      : state.status?.error || "This folder is not a Git repository.";
    linkBtn.classList.toggle("hidden", !noRepos);
    return;
  }
  linkBtn.classList.add("hidden");
  if (!fs.length) {
    list.innerHTML = "";
    empty.classList.remove("hidden");
    emptyText.textContent = "No uncommitted changes. Edit a file and it will show up here.";
    return;
  }
  empty.classList.add("hidden");
  list.innerHTML = fs
    .map((f) => {
      const checked = !state.unchecked.has(f.path);
      const label = f.label || (f.binary ? "changed" : `+${f.added || 0} −${f.removed || 0}`);
      const sel = f.path === state.selected;
      return `<li class="change-row${sel ? " selected" : ""}" role="option" aria-selected="${sel}" data-path="${escapeHtml(f.path)}">
        <input type="checkbox" class="change-check" aria-label="Include ${escapeHtml(f.path)} in commit"${checked ? " checked" : ""} />
        <span class="ext-badge">${escapeHtml(extBadge(f.path))}</span>
        <span class="change-path" title="${escapeHtml(f.path)}">${escapeHtml(f.path)}</span>
        <span class="change-label">${escapeHtml(label)}</span>
      </li>`;
    })
    .join("");
}

function renderSnaps() {
  const list = $("snap-list");
  const n = state.snaps.length;
  $("snapshots-title").textContent = `Snapshots since last commit · ${n}`;
  if (!n) {
    list.innerHTML = `<li class="snap-empty">${linked() ? "No snapshots since the last commit." : "No repository linked."}</li>`;
  } else {
    list.innerHTML = state.snaps
      .slice(0, 3)
      .map((s) => {
        const cause = !s.cause || s.cause === "save" ? "Auto-saved" : s.cause.replace(/-/g, " ").replace(/^./, (c) => c.toUpperCase());
        const title = `${s.path} · v${s.version}${s.title ? ` · ${s.title}` : ""}`;
        return `<li title="${escapeHtml(title)}"><span class="snap-dot" aria-hidden="true"></span><span class="snap-time">${escapeHtml(clock(s.createdAt))}</span><span class="snap-cause">${escapeHtml(cause)}</span></li>`;
      })
      .join("");
  }
  $("snap-to-commit").disabled = n === 0;
}

function parsePayload(it) {
  try {
    return JSON.parse(it.payload || "{}") || {};
  } catch {
    return {};
  }
}

function describeOutbox(it) {
  const pl = parsePayload(it);
  const sameRepo = pl.root && normRoot(pl.root) === normRoot(state.root);
  const branch = sameRepo ? state.status?.branch || baseName(pl.root) : baseName(pl.root || "");
  switch (it.kind) {
    case "git-push": {
      const ahead = sameRepo ? state.status?.ahead || 0 : 0;
      return `Push ${branch ? `<span class="pill">${escapeHtml(branch)}</span>` : ""}${ahead > 0 ? ` · ${plural(ahead, "commit")}` : ""}`;
    }
    case "git-pull":
      return `Pull ${branch ? `<span class="pill">${escapeHtml(branch)}</span>` : ""}`;
    case "host-mr-comment":
      return `Comment on !${escapeHtml(pl.number ?? "?")}${pl.project ? ` · ${escapeHtml(pl.project)}` : ""}`;
    default:
      return escapeHtml(it.kind || "Action");
  }
}

function renderOutbox() {
  const list = $("outbox-list");
  const n = state.outbox.length;
  $("outbox-title").textContent = n ? `Waiting to send · ${n}` : "Waiting to send";
  if (!n) {
    list.innerHTML = `<li class="outbox-empty">Nothing is waiting to send.</li>`;
    return;
  }
  list.innerHTML = state.outbox
    .map((it) => {
      const err = it.lastError ? `<span class="outbox-err" title="${escapeHtml(it.lastError)}">Last attempt failed</span>` : "";
      return `<li class="outbox-item" data-id="${it.id}">
        <span class="outbox-main">${describeOutbox(it)}${err}</span>
        <button type="button" class="btn btn-ghost btn-sm outbox-cancel" data-cancel="${it.id}" title="Cancel this queued action">Cancel</button>
      </li>`;
    })
    .join("");
}

function updateCommitBox() {
  const n = checkedPaths().length;
  const branch = state.status?.branch || "";
  const btn = $("commit-btn");
  const hasSummary = $("commit-summary").value.trim().length > 0;
  btn.textContent =
    n > 0 && branch ? `Commit ${plural(n, "file")} to ${branch}` : branch ? `Commit to ${branch}` : "Commit";
  btn.disabled = !linked() || !hasSummary || n < 1 || state.busy;
  btn.title = !hasSummary ? "Add a summary to commit" : n < 1 ? "Select at least one file" : "Commit (Ctrl+Enter)";
}

/* ———————————————————— Diff ———————————————————— */

function clearDiff() {
  state.diffToken++;
  state.diffFor = null;
  $("ch-diff-path").textContent = "No file selected";
  $("ch-diff-stat").innerHTML = "";
  $("ch-diff-view").innerHTML = `<div class="diff-empty">${
    linked() && files().length ? "Select a changed file to see what changed." : "Nothing to compare."
  }</div>`;
}

async function loadDiff(rel) {
  if (!linked() || !rel) {
    clearDiff();
    return;
  }
  const token = ++state.diffToken;
  $("ch-diff-path").textContent = rel;
  const view = $("ch-diff-view");
  // Keep the current diff on screen while re-fetching the same file (avoids flicker).
  const refetch = state.diffFor === rel;
  if (!refetch) {
    $("ch-diff-stat").innerHTML = "";
    view.innerHTML = `<div class="diff-empty">Loading…</div>`;
  }
  try {
    const d = await DiffWorkingTree(state.root, rel);
    if (token !== state.diffToken) return;
    state.diffFor = rel;
    renderDiff(d, rel);
  } catch (err) {
    if (token !== state.diffToken) return;
    state.diffFor = null;
    $("ch-diff-stat").innerHTML = "";
    view.innerHTML = `<div class="diff-empty">${escapeHtml(errText(err))}</div>`;
  }
}

function renderDiff(d, rel) {
  const view = $("ch-diff-view");
  const stat = $("ch-diff-stat");
  if (d.binary || (d.kind && d.kind !== "text")) {
    stat.innerHTML = "";
    view.innerHTML = `<div class="diff-empty"><strong>${d.isImage ? "Image changed" : "Binary file changed"}</strong>Strata keeps every saved version of this file. Visual comparison is available under Tracked files.</div>`;
    return;
  }
  stat.innerHTML = `<span class="add">+${d.linesAdded || 0}</span> <span class="del">−${d.linesRemoved || 0}</span>`;
  const lines = d.lines || [];
  if (!lines.length) {
    view.innerHTML = `<div class="diff-empty">No textual changes.</div>`;
    return;
  }
  const rows = [];
  let lastOld = 0;
  let lastNew = 0;
  const shown = lines.slice(0, MAX_DIFF_LINES);
  for (const l of shown) {
    const gapOld = l.oldNo && lastOld && l.oldNo > lastOld + 1;
    const gapNew = l.newNo && lastNew && l.newNo > lastNew + 1;
    if (gapOld || gapNew) rows.push(`<div class="d-fold d-fold-static">···</div>`);
    if (l.oldNo) lastOld = l.oldNo;
    if (l.newNo) lastNew = l.newNo;
    const cls = l.op === "add" ? " add" : l.op === "remove" ? " remove" : "";
    const sign = l.op === "add" ? "+" : l.op === "remove" ? "−" : "";
    rows.push(
      `<div class="d-row${cls}"><span class="d-ln">${l.oldNo || ""}</span><span class="d-ln">${l.newNo || ""}</span><span class="d-sign">${sign}</span><span class="d-code">${highlightLine(l.text, rel)}</span></div>`
    );
  }
  if (lines.length > shown.length) {
    rows.push(`<div class="d-fold d-fold-static">··· ${lines.length - shown.length} more lines not shown</div>`);
  }
  view.innerHTML = `<div class="d-table d-inline">${rows.join("")}</div>`;
}

/* ———————————————————— Selection ———————————————————— */

function selectRow(rel, { scroll = false } = {}) {
  if (!rel || rel === state.selected) return;
  state.selected = rel;
  document.querySelectorAll("#changes-list .change-row").forEach((li) => {
    const on = li.dataset.path === rel;
    li.classList.toggle("selected", on);
    li.setAttribute("aria-selected", String(on));
    if (on && scroll) li.scrollIntoView({ block: "nearest" });
  });
  loadDiff(rel);
}

function moveSelection(delta) {
  const fs = files();
  if (!fs.length) return;
  const i = Math.max(0, fs.findIndex((f) => f.path === state.selected));
  const next = Math.min(fs.length - 1, Math.max(0, i + delta));
  selectRow(fs[next].path, { scroll: true });
}

function setChecked(rel, on) {
  if (on) state.unchecked.delete(rel);
  else state.unchecked.add(rel);
  const li = [...document.querySelectorAll("#changes-list .change-row")].find((x) => x.dataset.path === rel);
  const cb = li?.querySelector(".change-check");
  if (cb) cb.checked = on;
  updateCommitBox();
}

/* ———————————————————— Actions ———————————————————— */

async function withBusy(fn) {
  if (state.busy) return;
  state.busy = true;
  document.body.classList.add("is-busy");
  updateCommitBox();
  try {
    await fn();
  } finally {
    state.busy = false;
    document.body.classList.remove("is-busy");
    updateCommitBox();
  }
}

async function doFetch() {
  if (!linked() || isMergeInProgress()) return;
  await withBusy(async () => {
    try {
      await GitFetchRemote(state.root);
      toast("Fetched remotes");
    } catch (err) {
      toast(errText(err));
    }
    await refreshChangesHome();
  });
}

async function doPull() {
  if (!linked() || isMergeInProgress()) return;
  await withBusy(async () => {
    try {
      const res = await GitPullRemote(state.root, "merge");
      toast(res?.queued ? "Offline — pull queued" : `Pulled (${res?.mode || "merge"})`);
    } catch (err) {
      toast(errText(err));
    }
    await refreshChangesHome();
    state.opts.onRepoChanged?.();
  });
}

async function doPush() {
  if (!linked() || isMergeInProgress()) return;
  await withBusy(async () => {
    try {
      const res = await GitPushRemote(state.root);
      toast(res?.queued ? "Offline — push queued" : "Pushed");
    } catch (err) {
      toast(errText(err));
    }
    await refreshChangesHome();
  });
}

async function doSwitchBranch(name) {
  if (!linked() || isMergeInProgress() || !name || name === state.status?.branch) return;
  const dirty = state.status?.dirty || 0;
  if (dirty > 0) {
    const ok = window.confirm(
      `You have ${plural(dirty, "uncommitted change")}.\n\nSwitch to "${name}" and carry them along?\n\nOK = carry changes over\nCancel = stay on ${state.status.branch}\n\n(Commit your changes first if the switch is refused.)`
    );
    if (!ok) {
      renderTopBar();
      return;
    }
  }
  await withBusy(async () => {
    try {
      await GitCheckoutBranch(state.root, name);
      toast(`Switched to ${name}`);
    } catch (err) {
      toast(errText(err));
    }
    state.selected = null;
    await refreshChangesHome();
    state.opts.onRepoChanged?.();
  });
}

async function doCommit() {
  const summary = $("commit-summary").value.trim();
  const desc = $("commit-desc").value.trim();
  const paths = checkedPaths();
  if (!linked() || !summary || !paths.length || state.busy) return;
  const message = desc ? `${summary}\n\n${desc}` : summary;
  await withBusy(async () => {
    try {
      const res = await GitCommitSelected(state.root, message, paths);
      toast(`Committed ${plural(res?.files ?? paths.length, "file")} · ${String(res?.oid || "").slice(0, 7)}`.replace(/ · $/, ""));
      $("commit-summary").value = "";
      $("commit-desc").value = "";
    } catch (err) {
      toast(errText(err));
    }
    await refreshChangesHome();
    state.opts.onRepoChanged?.();
  });
}

async function doLinkRepo() {
  let tracked = [];
  try {
    tracked = (await ListFiles()) || [];
  } catch {
    tracked = [];
  }
  if (!tracked.length) {
    toast("Track a file inside a Git repository first (Tracked files → Add file).");
    state.opts.onNavigate?.("files");
    return;
  }
  let lastErr = "";
  for (const f of tracked) {
    try {
      const root = await LinkGitRepo(f.path);
      localStorage.setItem(REPO_KEY, root);
      state.root = root;
      toast(`Linked ${baseName(root)}`);
      await refreshChangesHome();
      state.opts.onRepoChanged?.();
      return;
    } catch (err) {
      lastErr = errText(err);
    }
  }
  toast(lastErr || "None of your tracked files are inside a Git repository.");
}

async function cancelOutbox(id) {
  try {
    await CancelOutboxItem(id);
    toast("Cancelled queued action");
  } catch (err) {
    toast(errText(err));
  }
  await loadOutbox();
  await loadSync();
  renderTopBar();
  renderBanner();
  renderOutbox();
}

/* ———————————————————— Init ———————————————————— */

/**
 * @param {{toast?:(m:string)=>void,onNavigate?:(nav:string)=>void,onRepoChanged?:()=>void}} opts
 */
export function initChangesHome(opts = {}) {
  state.opts = { ...state.opts, ...opts };
  if (state.inited) return;
  state.inited = true;

  $("repo-switcher").addEventListener("change", (e) => setActiveRepo(e.target.value));
  $("top-branch-select").addEventListener("change", (e) => doSwitchBranch(e.target.value));
  $("top-fetch").addEventListener("click", doFetch);
  $("top-pull").addEventListener("click", doPull);
  $("top-push").addEventListener("click", doPush);
  $("offline-view-queue").addEventListener("click", openQueue);
  $("changes-link-btn").addEventListener("click", doLinkRepo);
  $("snap-to-commit").addEventListener("click", () => state.opts.onNavigate?.("snapshots"));
  $("top-sync").addEventListener("click", () => refreshSyncOnly());

  const list = $("changes-list");
  list.addEventListener("click", (e) => {
    const li = e.target.closest(".change-row");
    if (!li) return;
    if (e.target.classList.contains("change-check")) return;
    selectRow(li.dataset.path);
    list.focus({ preventScroll: true });
  });
  list.addEventListener("change", (e) => {
    if (!e.target.classList.contains("change-check")) return;
    const li = e.target.closest(".change-row");
    if (li) setChecked(li.dataset.path, e.target.checked);
  });
  list.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      moveSelection(1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      moveSelection(-1);
    } else if (e.key === " " || e.key === "Spacebar") {
      if (e.target.classList?.contains("change-check")) return; // native toggle
      e.preventDefault();
      if (state.selected) setChecked(state.selected, state.unchecked.has(state.selected));
    }
  });

  $("outbox-list").addEventListener("click", (e) => {
    const btn = e.target.closest("[data-cancel]");
    if (btn) cancelOutbox(Number(btn.dataset.cancel));
  });

  const onCommitKey = (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
      e.preventDefault();
      doCommit();
    }
  };
  $("commit-summary").addEventListener("input", updateCommitBox);
  $("commit-summary").addEventListener("keydown", onCommitKey);
  $("commit-desc").addEventListener("keydown", onCommitKey);
  $("commit-btn").addEventListener("click", doCommit);

  setInterval(() => {
    if ($("app").classList.contains("hidden")) return;
    refreshSyncOnly().catch(() => {});
  }, POLL_MS);
  window.addEventListener("focus", () => {
    if (!$("app").classList.contains("hidden")) refreshChangesHome().catch(() => {});
  });
  window.addEventListener("strata:merge-state", () => renderTopBar());
}
