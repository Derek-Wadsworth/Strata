/**
 * Screen 4: Merge requests inbox.
 * Shared top bar / sidebar come from the shell; this module owns the list UI.
 */
import {
  ListHostMergeRequests,
  ListHostProjects,
  ListHostWorkflowRuns,
  GetHostAccount,
} from "../wailsjs/go/main/App.js";
import { openMRDetail, openNewMR, closeProjectMRs } from "./mergeRequests.js";
import { getActiveRepoRoot, setNavBadge } from "./changesHome.js";

const $ = (id) => document.getElementById(id);

const state = {
  toast: () => {},
  tab: "open", // open | merged | closed | all
  filter: "",
  items: [],
  cached: false,
  project: null, // { slug, name, defaultBranch }
  pipelineByBranch: {}, // sourceBranch → { status, label }
  pollTimer: null,
  busy: false,
  onOpenPipeline: null,
};

const TAB_STATE = {
  open: "open",
  merged: "merged",
  closed: "closed",
  all: null,
};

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

function relativeAge(iso) {
  if (!iso) return "";
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return "";
  const sec = Math.round((Date.now() - t) / 1000);
  if (sec < 60) return "just now";
  if (sec < 3600) return `${Math.floor(sec / 60)} m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} h ago`;
  if (sec < 172800) return "Yesterday";
  return new Date(t).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

function stateLabel(s) {
  if (s === "open") return "Open";
  if (s === "merged") return "Merged";
  if (s === "closed") return "Closed";
  return s || "—";
}

function counts(items) {
  let open = 0,
    merged = 0,
    closed = 0;
  for (const mr of items) {
    if (mr.state === "open") open++;
    else if (mr.state === "merged") merged++;
    else if (mr.state === "closed") closed++;
  }
  return { open, merged, closed, all: items.length };
}

function filteredItems() {
  const want = TAB_STATE[state.tab];
  let list = state.items;
  if (want) list = list.filter((mr) => mr.state === want);
  const q = state.filter.trim().toLowerCase();
  if (q) {
    list = list.filter(
      (mr) =>
        String(mr.title || "").toLowerCase().includes(q) ||
        String(mr.author || "").toLowerCase().includes(q) ||
        String(mr.number).includes(q)
    );
  }
  // Newest updated first
  return [...list].sort((a, b) => {
    const ta = new Date(a.updatedAt || a.createdAt || 0).getTime();
    const tb = new Date(b.updatedAt || b.createdAt || 0).getTime();
    return tb - ta;
  });
}

function reviewLabel(mr) {
  if (mr.state === "merged") return "Approved";
  if (mr.state === "closed") return "—";
  if (mr.state === "open" && mr.mergeable === false) return "Conflicts";
  if (mr.state === "open") return "Waiting on review";
  return "—";
}

function pipelineCell(mr) {
  if (mr.state !== "open") {
    return `<span class="mrs-pipe mrs-pipe-muted">—</span>`;
  }
  const p = state.pipelineByBranch[mr.sourceBranch];
  if (!p) return `<span class="mrs-pipe mrs-pipe-muted">—</span>`;
  const cls =
    p.status === "passed"
      ? "passed"
      : p.status === "failed"
        ? "failed"
        : p.status === "running" || p.status === "queued"
          ? "running"
          : "muted";
  const label =
    p.status === "passed"
      ? "Passed"
      : p.status === "failed"
        ? "Failed"
        : p.status === "running"
          ? "Running"
          : p.status === "queued"
            ? "Queued"
            : p.status || "—";
  return `<span class="mrs-pipe mrs-pipe-${cls}"><i></i>${escapeHtml(label)}</span>`;
}

function rowHTML(mr) {
  const author = mr.author || "?";
  const hue = avatarHue(author);
  const conflict = mr.state === "open" && mr.mergeable === false;
  return `<li class="mrs-row" data-mr="${mr.number}" tabindex="0">
    <span class="mrs-avatar" style="--av-h:${hue}" title="${escapeHtml(author)}">${escapeHtml(initials(author))}</span>
    <div class="mrs-main">
      <div class="mrs-title-row">
        <span class="mrs-title">${escapeHtml(mr.title || "Untitled")}</span>
        <span class="mrs-num">!${mr.number}</span>
        ${conflict ? `<span class="mrs-warn" title="Can't merge — conflicts">⚠</span>` : ""}
      </div>
      <div class="mrs-branches">
        <span class="mrs-chip">${escapeHtml(mr.sourceBranch)}</span>
        <span class="mrs-into">into</span>
        <span class="mrs-chip">${escapeHtml(mr.targetBranch)}</span>
      </div>
    </div>
    <div class="mrs-pipe-col">${pipelineCell(mr)}</div>
    <div class="mrs-review">${escapeHtml(reviewLabel(mr))}</div>
    <span class="mrs-state mrs-state-${escapeHtml(mr.state)}">${escapeHtml(stateLabel(mr.state))}</span>
    <span class="mrs-age">${escapeHtml(relativeAge(mr.updatedAt || mr.createdAt))}</span>
  </li>`;
}

function renderTabs() {
  const c = counts(state.items);
  const tabs = [
    ["open", `Open ${c.open}`],
    ["merged", `Merged ${c.merged}`],
    ["closed", `Closed ${c.closed}`],
    ["all", "All"],
  ];
  const el = $("mrs-tabs");
  if (!el) return;
  el.innerHTML = tabs
    .map(
      ([id, label]) =>
        `<button type="button" class="mrs-tab${state.tab === id ? " active" : ""}" data-tab="${id}" role="tab" aria-selected="${state.tab === id}">${escapeHtml(label)}</button>`
    )
    .join("");
  el.querySelectorAll("[data-tab]").forEach((btn) => {
    btn.addEventListener("click", () => {
      state.tab = btn.dataset.tab;
      renderTabs();
      renderList();
    });
  });
}

function renderList() {
  const body = $("mrs-list");
  const empty = $("mrs-empty");
  const cache = $("mrs-cache-strip");
  if (!body) return;

  if (cache) {
    cache.classList.toggle("hidden", !state.cached);
    if (state.cached) {
      cache.textContent = "Showing saved data from the last successful fetch.";
    }
  }

  const list = filteredItems();
  if (!state.project) {
    body.innerHTML = "";
    empty.classList.remove("hidden");
    empty.innerHTML = `<p>No host project linked yet.</p>
      <p class="mrs-empty-hint">Sign in to a Strata host from Team / Activity, or create a project, then return here.</p>`;
    return;
  }

  if (!list.length) {
    body.innerHTML = "";
    empty.classList.remove("hidden");
    const q = state.filter.trim();
    if (q) {
      empty.innerHTML = `<p>No merge requests match “${escapeHtml(q)}”.</p>`;
    } else if (state.tab === "open") {
      empty.innerHTML = `<p>No open merge requests.</p>
        <button type="button" class="btn btn-primary" id="mrs-empty-new">Create your first</button>`;
      $("mrs-empty-new")?.addEventListener("click", startNew);
    } else {
      empty.innerHTML = `<p>No ${escapeHtml(state.tab)} merge requests.</p>`;
    }
    return;
  }

  empty.classList.add("hidden");
  body.innerHTML = list.map(rowHTML).join("");
  body.querySelectorAll(".mrs-row").forEach((row) => {
    const open = () => openRow(Number(row.dataset.mr));
    row.addEventListener("click", open);
    row.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        open();
      }
    });
  });
}

function renderHeader() {
  const sub = $("mrs-subtitle");
  const title = $("mrs-title");
  if (title) title.textContent = "Merge requests";
  if (sub) {
    sub.textContent = state.project
      ? state.project.name || state.project.slug
      : "No host project";
  }
  const btn = $("mrs-new-btn");
  if (btn) btn.disabled = !state.project || state.busy;
}

async function resolveProject() {
  try {
    const list = (await ListHostProjects()) || [];
    if (!list.length) {
      state.project = null;
      return;
    }
    const root = (getActiveRepoRoot() || "").replace(/\\/g, "/").toLowerCase();
    let pick = list[0];
    if (root) {
      const byName = list.find((p) => root.includes(String(p.slug || "").toLowerCase()) || root.includes(String(p.name || "").toLowerCase()));
      if (byName) pick = byName;
    }
    state.project = {
      slug: pick.slug,
      name: pick.name || pick.slug,
      defaultBranch: pick.defaultBranch || "main",
    };
  } catch {
    state.project = null;
  }
}

async function loadPipelines() {
  state.pipelineByBranch = {};
  if (!state.project) return;
  try {
    const runs = (await ListHostWorkflowRuns(state.project.slug, "")) || [];
    // Prefer newest run per branch (list is typically newest-first).
    for (const run of runs) {
      if (run.event && run.event !== "merge_request" && run.event !== "push") continue;
      const ref = run.ref || "";
      if (!ref || state.pipelineByBranch[ref]) continue;
      state.pipelineByBranch[ref] = { status: run.status, label: run.status };
    }
  } catch {
    // Pipeline column degrades to —
  }
}

async function loadList() {
  if (!state.project) {
    state.items = [];
    state.cached = false;
    setNavBadge("mrs", 0);
    renderHeader();
    renderTabs();
    renderList();
    return;
  }
  state.busy = true;
  renderHeader();
  try {
    const res = await ListHostMergeRequests(state.project.slug);
    state.items = res.items || [];
    state.cached = !!res.cached;
    const open = counts(state.items).open;
    setNavBadge("mrs", open);
    await loadPipelines();
  } catch (err) {
    state.toast(String(err));
    state.items = [];
    state.cached = false;
  } finally {
    state.busy = false;
    renderHeader();
    renderTabs();
    renderList();
  }
}

function openRow(number) {
  if (!state.project) return;
  openMRDetail(state.project, number, {
    toast: state.toast,
    onBack: () => refreshMrsHome(),
    onOpenPipeline: state.onOpenPipeline,
  });
}

/** Open one MR's review from another screen (e.g. back from a pipeline). */
export function openMrsHomeDetail(project, number) {
  if (project?.slug) state.project = { ...state.project, ...project };
  openRow(number);
}

function startNew() {
  if (!state.project) {
    state.toast("Create or open a host project first");
    return;
  }
  const branchSel = $("top-branch-select");
  const defaultSource = branchSel?.value || "";
  openNewMR(state.project, {
    toast: state.toast,
    defaultSource,
    onBack: () => refreshMrsHome(),
    onOpenPipeline: state.onOpenPipeline,
  });
}

function startPoll() {
  stopPoll();
  state.pollTimer = setInterval(() => {
    if (document.hidden) return;
    if ($("mrs-home")?.classList.contains("hidden")) return;
    loadList().catch(() => {});
  }, 60_000);
}

function stopPoll() {
  if (state.pollTimer) {
    clearInterval(state.pollTimer);
    state.pollTimer = null;
  }
}

export async function refreshMrsHome() {
  closeProjectMRs();
  await resolveProject();
  // Refresh account line for footer (best-effort)
  try {
    const acct = await GetHostAccount();
    if (acct?.signedIn && acct.username) {
      const foot = $("sidebar-user");
      if (foot) foot.textContent = `Signed in as ${acct.username}`;
    }
  } catch {
    /* ignore */
  }
  await loadList();
  startPoll();
}

export function initMrsHome({ toast, onOpenPipeline } = {}) {
  state.toast = toast || (() => {});
  state.onOpenPipeline = onOpenPipeline || null;
  $("mrs-new-btn")?.addEventListener("click", startNew);
  $("mrs-filter")?.addEventListener("input", (e) => {
    state.filter = e.target.value || "";
    renderList();
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && !$("mrs-home")?.classList.contains("hidden")) {
      loadList().catch(() => {});
    }
  });
}
