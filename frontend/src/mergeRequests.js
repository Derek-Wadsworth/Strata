/**
 * Merge requests inside the Team tab. Everything here talks to the Strata host
 * through the desktop app's Go bindings; there is no web view of a project.
 */
import {
  ListHostMergeRequests,
  CreateHostMergeRequest,
  GetHostMergeRequest,
  GetHostMergeRequestConflicts,
  ResolveHostMergeRequest,
} from "../wailsjs/go/main/App.js";
import { openMRReview } from "./mrReview.js";
import { openConflictResolver, closeConflictResolver } from "./conflictResolver.js";

const $ = (id) => document.getElementById(id);

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

/** Classifies one unified-diff line for styling. Pure, so it is easy to test. */
export function diffLineClass(line) {
  if (line.startsWith("+++") || line.startsWith("---")) return "meta";
  if (line.startsWith("diff ") || line.startsWith("index ")) return "meta";
  if (line.startsWith("@@")) return "hunk";
  if (line.startsWith("+")) return "add";
  if (line.startsWith("-")) return "remove";
  return "context";
}

/** Turns a unified diff into HTML lines with a class per line kind. */
export function renderDiffHTML(diffText) {
  const text = String(diffText ?? "");
  if (!text.trim()) {
    return `<div class="history-empty">No changes between these branches.</div>`;
  }
  return text
    .split("\n")
    .map((line) => `<div class="mr-diff-line ${diffLineClass(line)}">${escapeHtml(line) || " "}</div>`)
    .join("");
}

/**
 * Conflict picks mirror report.files: a text file has one pick per hunk
 * ({ choice: "target"|"source"|"both"|"custom", text }), a whole-file conflict has
 * one side string ("target" | "source"). null means "not chosen yet".
 */
export function emptyPicks(report) {
  return (report.files || []).map((f) => (f.kind === "text" ? (f.hunks || []).map(() => null) : null));
}

/** How many conflicts still have no choice. */
export function countUnresolved(picks) {
  let n = 0;
  for (const p of picks) {
    if (Array.isArray(p)) n += p.filter((h) => h == null).length;
    else if (p == null) n += 1;
  }
  return n;
}

/** Total number of choices needed (hunks plus whole-file conflicts). */
export function countChoices(picks) {
  return picks.reduce((sum, p) => sum + (Array.isArray(p) ? p.length : 1), 0);
}

/** Builds the payload for ResolveHostMergeRequest. Returns null while choices are missing. */
export function buildResolveInput(report, picks) {
  if (countUnresolved(picks) > 0) return null;
  const files = (report.files || []).map((f, i) =>
    f.kind === "text"
      ? {
          path: f.path,
          hunks: picks[i].map((p) => ({ choice: p.choice, text: p.choice === "custom" ? p.text || "" : "" })),
        }
      : { path: f.path, side: picks[i] }
  );
  return { source: report.source, target: report.target, files };
}

export function formatWhen(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
}

const state = {
  project: null, // { slug, name, defaultBranch }
  onBack: null,
  toast: () => {},
  /** When true, detail/new "Back" returns to the caller (Screen 4) instead of the embedded list. */
  externalShell: false,
  /** Opens Screen 7 for a pipeline; without it the review screen shows logs inline. */
  onOpenPipeline: null,
};

function view() {
  return $("mr-view");
}

function setBody(html) {
  closeConflictResolver();
  view().innerHTML = html;
}

/**
 * Opens the merge request screens for a project. The caller hides the project list
 * and provides onBack, which should restore it.
 */
export function openProjectMRs(project, { onBack, toast, onOpenPipeline }) {
  state.project = project;
  state.onBack = onBack;
  state.toast = toast || (() => {});
  state.externalShell = false;
  state.onOpenPipeline = onOpenPipeline || null;
  view().classList.remove("hidden");
  return showList();
}

/** Open one MR's detail from Screen 4. Back returns via onBack. */
export function openMRDetail(project, number, { onBack, toast, onOpenPipeline } = {}) {
  state.project = project;
  state.onBack = onBack || null;
  state.toast = toast || (() => {});
  state.externalShell = true;
  state.onOpenPipeline = onOpenPipeline || null;
  view().classList.remove("hidden");
  return showDetail(number);
}

/** Open the create form from Screen 4. */
export function openNewMR(project, { onBack, toast, defaultSource, onOpenPipeline } = {}) {
  state.project = project;
  state.onBack = onBack || null;
  state.toast = toast || (() => {});
  state.externalShell = true;
  state.onOpenPipeline = onOpenPipeline || null;
  view().classList.remove("hidden");
  return showNew(defaultSource || "");
}

export function closeProjectMRs() {
  closeConflictResolver();
  view().classList.add("hidden");
  setBody("");
  state.externalShell = false;
}

function leaveDetailOrList() {
  if (state.externalShell && state.onBack) {
    closeProjectMRs();
    state.onBack();
    return;
  }
  showList();
}

function headerHTML(title) {
  return `<div class="file-head row">
      <div>
        <div class="file-title"><h2>${escapeHtml(title)}</h2></div>
        <p class="file-path">${escapeHtml(state.project?.name || "")} <span class="host-slug">${escapeHtml(state.project?.slug || "")}</span></p>
      </div>
      <button type="button" class="btn btn-secondary" id="mr-back-btn">Back</button>
    </div>`;
}

function bindBack(handler) {
  $("mr-back-btn").addEventListener("click", handler);
}

async function showList() {
  setBody(`${headerHTML("Merge requests")}
    <div class="team-toolbar">
      <button type="button" class="btn btn-primary" id="mr-new-btn">New merge request</button>
      <button type="button" class="btn btn-secondary" id="mr-refresh-btn">Refresh</button>
    </div>
    <div id="mr-list-body"><p class="team-hint">Loading…</p></div>`);
  bindBack(() => state.onBack && state.onBack());
  $("mr-new-btn").addEventListener("click", () => showNew());
  $("mr-refresh-btn").addEventListener("click", () => showList());

  const body = $("mr-list-body");
  try {
    const res = await ListHostMergeRequests(state.project.slug);
    const items = res.items || [];
    const notice = res.cached
      ? `<p class="team-hint">Offline: showing the last list this app received.</p>`
      : "";
    if (!items.length) {
      body.innerHTML = `${notice}<div class="history-empty">No merge requests yet.</div>`;
      return;
    }
    body.innerHTML = `${notice}<ul class="mr-list">${items
      .map(
        (mr) => `<li class="mr-item" data-mr="${mr.number}">
          <div class="mr-item-main">
            <span class="mr-number">!${mr.number}</span>
            <strong>${escapeHtml(mr.title)}</strong>
            <span class="mr-badge mr-${escapeHtml(mr.state)}">${escapeHtml(mr.state)}</span>
          </div>
          <div class="file-path">${escapeHtml(mr.sourceBranch)} → ${escapeHtml(mr.targetBranch)} · ${escapeHtml(mr.author)} · ${escapeHtml(formatWhen(mr.createdAt))}</div>
        </li>`
      )
      .join("")}</ul>`;
    body.querySelectorAll("[data-mr]").forEach((li) => {
      li.addEventListener("click", () => showDetail(Number(li.dataset.mr)));
    });
  } catch (err) {
    body.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}

function showNew(defaultSource = "") {
  const defaultTarget = state.project?.defaultBranch || "main";
  setBody(`${headerHTML("New merge request")}
    <form class="team-layout" id="mr-new-form">
      <label class="field">
        Title
        <input id="mr-title" type="text" required />
      </label>
      <label class="field">
        Source branch
        <input id="mr-source" type="text" required placeholder="feature" value="${escapeHtml(defaultSource)}" />
      </label>
      <label class="field">
        Target branch
        <input id="mr-target" type="text" required value="${escapeHtml(defaultTarget)}" />
      </label>
      <label class="field">
        Description
        <textarea id="mr-desc" rows="4"></textarea>
      </label>
      <div class="team-toolbar">
        <button type="submit" class="btn btn-primary">Open merge request</button>
        <button type="button" class="btn btn-secondary" id="mr-cancel-btn">Cancel</button>
      </div>
    </form>`);
  bindBack(() => leaveDetailOrList());
  $("mr-cancel-btn").addEventListener("click", () => leaveDetailOrList());
  $("mr-new-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    try {
      const mr = await CreateHostMergeRequest(
        state.project.slug,
        $("mr-source").value.trim(),
        $("mr-target").value.trim(),
        $("mr-title").value.trim(),
        $("mr-desc").value
      );
      state.toast(`Opened !${mr.number}`);
      showDetail(mr.number);
    } catch (err) {
      state.toast(String(err));
    }
  });
}

function showDetail(number) {
  closeConflictResolver();
  return openMRReview(view(), {
    project: state.project,
    number,
    toast: state.toast,
    onBack: () => leaveDetailOrList(),
    onResolveConflicts: () => showConflicts(number),
    onOpenPipeline: state.onOpenPipeline,
  });
}

/* ———————————————————— Conflict resolution (Screen 6) ———————————————————— */

let conflictToken = 0;

async function showConflicts(number) {
  const token = ++conflictToken;
  setBody(`<div class="mrr">
      <button type="button" class="mrr-back" id="mr-back-btn">‹ Merge request !${number}</button>
      <div class="mrr-loading" id="mr-conflict-body">Loading conflicts…</div>
    </div>`);
  bindBack(() => showDetail(number));
  try {
    const [mr, report] = await Promise.all([
      GetHostMergeRequest(state.project.slug, number),
      GetHostMergeRequestConflicts(state.project.slug, number),
    ]);
    if (token !== conflictToken || !$("mr-conflict-body")) return;
    if (report.clean || !(report.files || []).length) {
      state.toast("No conflicts left. You can merge now.");
      showDetail(number);
      return;
    }
    openConflictResolver(view(), {
      report,
      mr,
      toast: state.toast,
      onBack: () => showDetail(number),
      onAbort: () => {
        state.toast("Merge aborted. Nothing was changed.");
        showDetail(number);
      },
      onComplete: async (input) => {
        try {
          await ResolveHostMergeRequest(state.project.slug, number, input);
        } catch (err) {
          const msg = String(err);
          state.toast(msg);
          // If the branches moved, the choices no longer match; reload the conflicts.
          if (msg.includes("changed since")) showConflicts(number);
          throw err;
        }
        state.toast("Conflicts resolved. The merge request is ready to merge.");
        showDetail(number);
      },
    });
  } catch (err) {
    const body = $("mr-conflict-body");
    if (token !== conflictToken || !body) return;
    body.className = "mrr-error";
    body.textContent = String(err);
  }
}
