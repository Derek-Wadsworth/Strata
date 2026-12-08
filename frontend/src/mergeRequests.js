/**
 * Merge requests inside the Team tab. Everything here talks to the Strata host
 * through the desktop app's Go bindings; there is no web view of a project.
 */
import {
  ListHostMergeRequests,
  CreateHostMergeRequest,
  GetHostMergeRequest,
  GetHostMergeRequestDiff,
  ListHostMRComments,
  AddHostMRComment,
  MergeHostMergeRequest,
  GetHostMergeRequestConflicts,
  ResolveHostMergeRequest,
} from "../wailsjs/go/main/App.js";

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

const WHOLE_REASONS = {
  binary: "Binary file changed on both branches.",
  "delete-vs-modify": "Deleted on one branch and changed on the other.",
  other: "This file can't be merged line by line.",
};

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
};

function view() {
  return $("mr-view");
}

function setBody(html) {
  view().innerHTML = html;
}

/**
 * Opens the merge request screens for a project. The caller hides the project list
 * and provides onBack, which should restore it.
 */
export function openProjectMRs(project, { onBack, toast }) {
  state.project = project;
  state.onBack = onBack;
  state.toast = toast || (() => {});
  state.externalShell = false;
  view().classList.remove("hidden");
  return showList();
}

/** Open one MR's detail from Screen 4. Back returns via onBack. */
export function openMRDetail(project, number, { onBack, toast } = {}) {
  state.project = project;
  state.onBack = onBack || null;
  state.toast = toast || (() => {});
  state.externalShell = true;
  view().classList.remove("hidden");
  return showDetail(number);
}

/** Open the create form from Screen 4. */
export function openNewMR(project, { onBack, toast, defaultSource } = {}) {
  state.project = project;
  state.onBack = onBack || null;
  state.toast = toast || (() => {});
  state.externalShell = true;
  view().classList.remove("hidden");
  return showNew(defaultSource || "");
}

export function closeProjectMRs() {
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
    <div id="mr-list-body"><p class="team-hint">Loadingâ€¦</p></div>`);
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
          <div class="file-path">${escapeHtml(mr.sourceBranch)} â†’ ${escapeHtml(mr.targetBranch)} Â· ${escapeHtml(mr.author)} Â· ${escapeHtml(formatWhen(mr.createdAt))}</div>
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

async function showDetail(number) {
  setBody(`${headerHTML(`!${number}`)}<div id="mr-detail-body"><p class="team-hint">Loading…</p></div>`);
  bindBack(() => leaveDetailOrList());
  const body = $("mr-detail-body");
  try {
    const [mr, diff, comments] = await Promise.all([
      GetHostMergeRequest(state.project.slug, number),
      GetHostMergeRequestDiff(state.project.slug, number),
      ListHostMRComments(state.project.slug, number),
    ]);
    body.innerHTML = detailHTML(mr, diff, comments || []);
    bindDetail(mr, number);
  } catch (err) {
    body.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}

function detailHTML(mr, diff, comments) {
  const open = mr.state === "open";
  const mergeHint = open
    ? mr.mergeable
      ? `<span class="mr-badge mr-ok">clean merge</span>`
      : `<span class="mr-badge mr-conflict">conflicts</span>`
    : "";
  const mergeBtn = open
    ? `<button type="button" class="btn btn-primary" id="mr-merge-btn" ${mr.mergeable ? "" : "disabled"}>Merge</button>
       <button type="button" class="btn btn-secondary" id="mr-squash-btn" ${mr.mergeable ? "" : "disabled"}>Squash and merge</button>`
    : "";
  const resolveBtn =
    open && !mr.mergeable
      ? `<button type="button" class="btn btn-secondary" id="mr-resolve-btn">Resolve conflicts</button>`
      : "";
  return `
    <div class="mr-meta">
      <div class="mr-item-main">
        <strong>${escapeHtml(mr.title)}</strong>
        <span class="mr-badge mr-${escapeHtml(mr.state)}">${escapeHtml(mr.state)}</span>
        ${mergeHint}
      </div>
      <div class="file-path">${escapeHtml(mr.sourceBranch)} â†’ ${escapeHtml(mr.targetBranch)} Â· ${escapeHtml(mr.author)} Â· ${escapeHtml(formatWhen(mr.createdAt))}</div>
      ${mr.description ? `<p class="mr-desc">${escapeHtml(mr.description)}</p>` : ""}
      <div class="team-toolbar">${mergeBtn}${resolveBtn}</div>
    </div>
    <h3 class="mr-section">Changes</h3>
    <div class="mr-diff">${renderDiffHTML(diff)}</div>
    <h3 class="mr-section">Comments</h3>
    <div class="mr-comments">${
      comments.length
        ? comments
            .map(
              (c) => `<div class="mr-comment">
                  <div class="file-path"><strong>${escapeHtml(c.author)}</strong> Â· ${escapeHtml(formatWhen(c.createdAt))}</div>
                  <div class="mr-comment-body">${escapeHtml(c.body)}</div>
                </div>`
            )
            .join("")
        : `<div class="history-empty">No comments yet.</div>`
    }</div>
    <form class="mr-composer" id="mr-comment-form">
      <textarea id="mr-comment-body" rows="3" placeholder="Leave a comment"></textarea>
      <div class="team-toolbar">
        <button type="submit" class="btn btn-primary">Comment</button>
      </div>
    </form>`;
}

function bindDetail(mr, number) {
  const resolveBtn = $("mr-resolve-btn");
  if (resolveBtn) resolveBtn.addEventListener("click", () => showConflicts(number));
  const doMerge = async (squash) => {
    const label = squash ? "Squash-merge" : "Merge";
    if (!window.confirm(`${label} !${mr.number} into ${mr.targetBranch}?`)) return;
    const mergeBtn = $("mr-merge-btn");
    const squashBtn = $("mr-squash-btn");
    if (mergeBtn) mergeBtn.disabled = true;
    if (squashBtn) squashBtn.disabled = true;
    try {
      await MergeHostMergeRequest(state.project.slug, mr.number, squash);
      state.toast(squash ? `Squash-merged !${mr.number}` : `Merged !${mr.number}`);
    } catch (err) {
      const msg = String(err);
      state.toast(msg.includes("merge conflict") ? "This merge has conflicts. Resolve them in your branch, then try again." : msg);
    }
    showDetail(number);
  };
  const mergeBtn = $("mr-merge-btn");
  if (mergeBtn) mergeBtn.addEventListener("click", () => doMerge(false));
  const squashBtn = $("mr-squash-btn");
  if (squashBtn) squashBtn.addEventListener("click", () => doMerge(true));
  $("mr-comment-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const box = $("mr-comment-body");
    const text = box.value.trim();
    if (!text) return;
    try {
      const res = await AddHostMRComment(state.project.slug, number, text);
      state.toast(res.queued ? "Offline: comment saved and will post when connected" : "Comment posted");
      showDetail(number);
    } catch (err) {
      state.toast(String(err));
    }
  });
}

/* ———————————————————— Conflict resolution ———————————————————— */

async function showConflicts(number) {
  setBody(`${headerHTML(`Resolve conflicts · !${number}`)}<div id="mr-conflict-body"><p class="team-hint">Loading…</p></div>`);
  bindBack(() => showDetail(number));
  const body = $("mr-conflict-body");
  try {
    const [mr, report] = await Promise.all([
      GetHostMergeRequest(state.project.slug, number),
      GetHostMergeRequestConflicts(state.project.slug, number),
    ]);
    if (report.clean || !(report.files || []).length) {
      body.innerHTML = `<div class="history-empty">No conflicts left. You can merge now.</div>`;
      return;
    }
    renderConflicts(body, number, mr, report);
  } catch (err) {
    body.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}

function sideText(text) {
  return text === "" ? `<span class="mr-hunk-empty">(no lines on this side)</span>` : escapeHtml(text);
}

function hunkHTML(fileIdx, hunkIdx, hunk, mr) {
  return `<div class="mr-hunk" data-file="${fileIdx}" data-hunk="${hunkIdx}">
      <div class="mr-hunk-sides">
        <div class="mr-hunk-side mr-hunk-target">
          <div class="mr-hunk-label">${escapeHtml(mr.targetBranch)} (target)</div>
          <pre>${sideText(hunk.target)}</pre>
        </div>
        <div class="mr-hunk-side mr-hunk-source">
          <div class="mr-hunk-label">${escapeHtml(mr.sourceBranch)} (source)</div>
          <pre>${sideText(hunk.source)}</pre>
        </div>
      </div>
      <div class="mr-hunk-actions">
        <button type="button" class="btn btn-secondary btn-sm" data-choice="target">Keep target</button>
        <button type="button" class="btn btn-secondary btn-sm" data-choice="source">Keep source</button>
        <button type="button" class="btn btn-secondary btn-sm" data-choice="both">Keep both</button>
        <button type="button" class="btn btn-secondary btn-sm" data-choice="custom">Edit…</button>
      </div>
      <textarea class="mr-hunk-edit hidden" rows="4" spellcheck="false"></textarea>
    </div>`;
}

function wholeFileHTML(fileIdx, file) {
  const targetLabel = file.targetHasFile ? "Keep target's version" : "Delete the file (target has none)";
  const sourceLabel = file.sourceHasFile ? "Keep source's version" : "Delete the file (source has none)";
  return `<div class="mr-hunk" data-file="${fileIdx}">
      <p class="team-hint">${escapeHtml(WHOLE_REASONS[file.reason] || WHOLE_REASONS.other)}</p>
      <div class="mr-hunk-actions">
        <button type="button" class="btn btn-secondary btn-sm" data-choice="target">${escapeHtml(targetLabel)}</button>
        <button type="button" class="btn btn-secondary btn-sm" data-choice="source">${escapeHtml(sourceLabel)}</button>
      </div>
    </div>`;
}

function renderConflicts(body, number, mr, report) {
  const picks = emptyPicks(report);
  const total = countChoices(picks);

  body.innerHTML = `
    <p class="team-hint">Choose how to resolve each conflict. Saving adds a commit to
      <strong>${escapeHtml(mr.sourceBranch)}</strong> that merges in <strong>${escapeHtml(mr.targetBranch)}</strong>,
      and then the merge request can be merged.</p>
    ${report.files
      .map((file, i) => {
        const inner =
          file.kind === "text"
            ? file.hunks.map((h, j) => hunkHTML(i, j, h, mr)).join("")
            : wholeFileHTML(i, file);
        return `<div class="mr-conflict-file"><h3 class="mr-conflict-path">${escapeHtml(file.path)}</h3>${inner}</div>`;
      })
      .join("")}
    <div class="team-toolbar">
      <button type="button" class="btn btn-primary" id="mr-resolve-save" disabled>Resolve and commit</button>
      <span class="team-hint" id="mr-resolve-progress"></span>
    </div>`;

  const saveBtn = $("mr-resolve-save");
  const progress = $("mr-resolve-progress");
  const refresh = () => {
    const left = countUnresolved(picks);
    saveBtn.disabled = left > 0;
    progress.textContent = left > 0 ? `${total - left} of ${total} chosen` : "All conflicts chosen";
  };
  refresh();

  const locate = (el) => {
    const box = el.closest(".mr-hunk");
    return {
      box,
      file: Number(box.dataset.file),
      hunk: box.dataset.hunk === undefined ? null : Number(box.dataset.hunk),
    };
  };

  body.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-choice]");
    if (!btn) return;
    const { box, file, hunk } = locate(btn);
    const choice = btn.dataset.choice;
    box.querySelectorAll("[data-choice]").forEach((b) => {
      b.classList.toggle("active", b === btn);
    });
    if (hunk === null) {
      picks[file] = choice;
    } else {
      const edit = box.querySelector(".mr-hunk-edit");
      const prev = picks[file][hunk];
      if (choice === "custom") {
        // Start the editor from the target's lines unless the user already typed something.
        if (!prev || prev.choice !== "custom") edit.value = report.files[file].hunks[hunk].target;
        picks[file][hunk] = { choice, text: edit.value };
      } else {
        picks[file][hunk] = { choice, text: "" };
      }
      edit.classList.toggle("hidden", choice !== "custom");
    }
    refresh();
  });

  body.addEventListener("input", (e) => {
    if (!e.target.classList.contains("mr-hunk-edit")) return;
    const { file, hunk } = locate(e.target);
    picks[file][hunk] = { choice: "custom", text: e.target.value };
  });

  saveBtn.addEventListener("click", async () => {
    const input = buildResolveInput(report, picks);
    if (!input) {
      state.toast("Choose a resolution for every conflict first");
      return;
    }
    saveBtn.disabled = true;
    try {
      await ResolveHostMergeRequest(state.project.slug, number, input);
      state.toast("Conflicts resolved. The merge request is ready to merge.");
      showDetail(number);
    } catch (err) {
      const msg = String(err);
      state.toast(msg);
      // If the branches moved, the choices no longer match; reload the conflicts.
      if (msg.includes("changed since")) showConflicts(number);
      else saveBtn.disabled = false;
    }
  });
}
