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

export function formatWhen(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
}

const state = {
  project: null, // { slug, name, defaultBranch }
  onBack: null,
  toast: () => {},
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
  view().classList.remove("hidden");
  return showList();
}

export function closeProjectMRs() {
  view().classList.add("hidden");
  setBody("");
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

function showNew() {
  const defaultTarget = state.project?.defaultBranch || "main";
  setBody(`${headerHTML("New merge request")}
    <form class="team-layout" id="mr-new-form">
      <label class="field">
        Title
        <input id="mr-title" type="text" required />
      </label>
      <label class="field">
        Source branch
        <input id="mr-source" type="text" required placeholder="feature" />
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
  bindBack(() => showList());
  $("mr-cancel-btn").addEventListener("click", () => showList());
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
  bindBack(() => showList());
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
    ? `<button type="button" class="btn btn-primary" id="mr-merge-btn" ${mr.mergeable ? "" : "disabled"}>Merge</button>`
    : "";
  return `
    <div class="mr-meta">
      <div class="mr-item-main">
        <strong>${escapeHtml(mr.title)}</strong>
        <span class="mr-badge mr-${escapeHtml(mr.state)}">${escapeHtml(mr.state)}</span>
        ${mergeHint}
      </div>
      <div class="file-path">${escapeHtml(mr.sourceBranch)} → ${escapeHtml(mr.targetBranch)} · ${escapeHtml(mr.author)} · ${escapeHtml(formatWhen(mr.createdAt))}</div>
      ${mr.description ? `<p class="mr-desc">${escapeHtml(mr.description)}</p>` : ""}
      <div class="team-toolbar">${mergeBtn}</div>
    </div>
    <h3 class="mr-section">Changes</h3>
    <div class="mr-diff">${renderDiffHTML(diff)}</div>
    <h3 class="mr-section">Comments</h3>
    <div class="mr-comments">${
      comments.length
        ? comments
            .map(
              (c) => `<div class="mr-comment">
                  <div class="file-path"><strong>${escapeHtml(c.author)}</strong> · ${escapeHtml(formatWhen(c.createdAt))}</div>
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
  const mergeBtn = $("mr-merge-btn");
  if (mergeBtn) {
    mergeBtn.addEventListener("click", async () => {
      if (!window.confirm(`Merge !${mr.number} into ${mr.targetBranch}?`)) return;
      mergeBtn.disabled = true;
      try {
        await MergeHostMergeRequest(state.project.slug, mr.number);
        state.toast(`Merged !${mr.number}`);
      } catch (err) {
        const msg = String(err);
        state.toast(msg.includes("merge conflict") ? "This merge has conflicts. Resolve them in your branch, then try again." : msg);
      }
      showDetail(number);
    });
  }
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
