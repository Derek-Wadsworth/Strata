/**
 * Workflow runs (Strata CI) inside the Team tab.
 */
import {
  ListHostWorkflowRuns,
  GetHostWorkflowRun,
  GetHostWorkflowRunLog,
  RerunHostWorkflow,
} from "../wailsjs/go/main/App.js";

const $ = (id) => document.getElementById(id);

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function shortSHA(sha) {
  return sha && sha.length > 8 ? sha.slice(0, 8) : sha || "";
}

function formatWhen(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
}

const state = {
  project: null,
  onBack: null,
  toast: () => {},
};

function view() {
  return $("mr-view"); // reuse the Team detail pane
}

function setBody(html) {
  view().innerHTML = html;
}

export function openProjectRuns(project, { onBack, toast }) {
  state.project = project;
  state.onBack = onBack;
  state.toast = toast || (() => {});
  view().classList.remove("hidden");
  return showList();
}

export function closeProjectRuns() {
  // shared pane with MRs; only clear if we own the content
}

function headerHTML(title) {
  return `<div class="file-head row">
      <div>
        <div class="file-title"><h2>${escapeHtml(title)}</h2></div>
        <p class="file-path">${escapeHtml(state.project?.name || "")} <span class="host-slug">${escapeHtml(state.project?.slug || "")}</span></p>
      </div>
      <button type="button" class="btn btn-secondary" id="run-back-btn">Back</button>
    </div>`;
}

async function showList() {
  setBody(`${headerHTML("Workflow runs")}
    <div class="team-toolbar">
      <button type="button" class="btn btn-secondary" id="run-refresh-btn">Refresh</button>
    </div>
    <p class="team-hint">Runs come from <code>.strata/workflows/*.yml</code> in the repo. Push or open a merge request to start one.</p>
    <div id="run-list-body"><p class="team-hint">Loading…</p></div>`);
  $("run-back-btn").addEventListener("click", () => state.onBack && state.onBack());
  $("run-refresh-btn").addEventListener("click", () => showList());

  const body = $("run-list-body");
  try {
    const runs = (await ListHostWorkflowRuns(state.project.slug, "")) || [];
    if (!runs.length) {
      body.innerHTML = `<div class="history-empty">No workflow runs yet.</div>`;
      return;
    }
    body.innerHTML = `<ul class="mr-list">${runs
      .map(
        (r) => `<li class="mr-item" data-run="${r.id}">
          <div class="mr-item-main">
            <span class="mr-number">#${r.id}</span>
            <strong>${escapeHtml(r.workflow)}</strong>
            <span class="mr-badge mr-run-${escapeHtml(r.status)}">${escapeHtml(r.status)}</span>
            ${r.required ? `<span class="mr-badge">required</span>` : ""}
          </div>
          <div class="file-path">${escapeHtml(r.event)} · ${escapeHtml(r.ref)} · ${escapeHtml(shortSHA(r.commitSha))} · ${escapeHtml(formatWhen(r.createdAt))}</div>
        </li>`
      )
      .join("")}</ul>`;
    body.querySelectorAll("[data-run]").forEach((li) => {
      li.addEventListener("click", () => showDetail(Number(li.dataset.run)));
    });
  } catch (err) {
    body.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}

async function showDetail(id) {
  setBody(`${headerHTML(`Run #${id}`)}<div id="run-detail-body"><p class="team-hint">Loading…</p></div>`);
  $("run-back-btn").addEventListener("click", () => showList());
  const body = $("run-detail-body");
  try {
    const [run, log] = await Promise.all([
      GetHostWorkflowRun(state.project.slug, id),
      GetHostWorkflowRunLog(state.project.slug, id),
    ]);
    body.innerHTML = `
      <div class="mr-meta">
        <div class="mr-item-main">
          <strong>${escapeHtml(run.workflow)}</strong>
          <span class="mr-badge mr-run-${escapeHtml(run.status)}">${escapeHtml(run.status)}</span>
          ${run.required ? `<span class="mr-badge">required</span>` : ""}
        </div>
        <div class="file-path">${escapeHtml(run.event)} · ${escapeHtml(run.ref)} · ${escapeHtml(run.commitSha)}</div>
        <div class="team-toolbar">
          <button type="button" class="btn btn-secondary" id="run-rerun-btn">Re-run</button>
        </div>
      </div>
      <h3 class="mr-section">Log</h3>
      <pre class="run-log">${escapeHtml(log || "(empty)")}</pre>`;
    $("run-rerun-btn").addEventListener("click", async () => {
      try {
        const next = await RerunHostWorkflow(state.project.slug, id);
        state.toast(`Queued #${next.id}`);
        showDetail(next.id);
      } catch (err) {
        state.toast(String(err));
      }
    });
  } catch (err) {
    body.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}
