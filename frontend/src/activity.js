/**
 * Activity feed for the Team tab — pushes, MRs, comments, and check results.
 */
import { ListHostActivity } from "../wailsjs/go/main/App.js";

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function formatWhen(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
}

const KIND_LABEL = {
  push: "push",
  mr_opened: "opened",
  mr_commented: "comment",
  mr_merged: "merged",
  check_passed: "passed",
  check_failed: "failed",
};

export async function renderActivityFeed(container) {
  if (!container) return;
  container.innerHTML = `<p class="team-hint">Loading activity…</p>`;
  try {
    const events = (await ListHostActivity("", 40)) || [];
    if (!events.length) {
      container.innerHTML = `<div class="history-empty">No activity yet — push a branch or open a merge request.</div>`;
      return;
    }
    container.innerHTML = `<ul class="activity-list">${events
      .map(
        (e) => `<li class="activity-item">
          <span class="mr-badge activity-${escapeHtml(e.kind)}">${escapeHtml(KIND_LABEL[e.kind] || e.kind)}</span>
          <div class="activity-main">
            <div class="activity-summary">${escapeHtml(e.summary)}</div>
            <div class="file-path">${escapeHtml(e.project)}${e.ref ? ` · ${escapeHtml(e.ref)}` : ""} · ${escapeHtml(formatWhen(e.createdAt))}</div>
          </div>
        </li>`
      )
      .join("")}</ul>`;
  } catch (err) {
    container.innerHTML = `<div class="history-empty">${escapeHtml(String(err))}</div>`;
  }
}
