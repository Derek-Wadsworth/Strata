/**
 * Screen 6: merge conflict resolver. Renders into a container (the shared #mr-view
 * overlay for merge requests) and walks the user through each conflicted file.
 *
 * "Yours" is the branch receiving the merge (the MR source); "Theirs" is the branch
 * coming in (the MR target). Nothing is written until Complete merge, which hands a
 * host.ResolveInput to opts.onComplete.
 */
import { emptyPicks, countUnresolved, countChoices, buildResolveInput } from "./mergeRequests.js";

const WHOLE_REASONS = {
  binary: "This is a binary file that changed on both branches, so it can't be merged line by line.",
  "delete-vs-modify": "This file was deleted on one branch and changed on the other.",
  other: "This file can't be merged line by line.",
};

const LOCK_IDS = ["top-fetch", "top-pull", "top-push", "top-branch-select"];
const LOCK_TITLE = "Finish or abort the merge first";

let cf = null;

function escapeHtml(text) {
  return String(text ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function plural(n, word) {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

/* ———————————————————— Merge-in-progress lock ———————————————————— */

export function isMergeInProgress() {
  return document.documentElement.classList.contains("merge-in-progress");
}

/** Disables branch switching and sync in the top bar while a merge is open. */
export function applyMergeLockToTopBar() {
  const on = isMergeInProgress();
  document.getElementById("top-sync")?.classList.toggle("is-merging", on);
  for (const id of LOCK_IDS) {
    const el = document.getElementById(id);
    if (!el) continue;
    if (on) {
      el.disabled = true;
      el.title = LOCK_TITLE;
    } else if (el.title === LOCK_TITLE) {
      el.removeAttribute("title");
    }
  }
  if (!on) return;
  const text = document.getElementById("top-sync-text");
  if (text) text.textContent = "Merge in progress";
  const sync = document.getElementById("top-sync");
  if (sync) sync.title = "Resolve or abort the merge to sync again";
}

function setMergeInProgress(on) {
  document.documentElement.classList.toggle("merge-in-progress", on);
  applyMergeLockToTopBar();
  window.dispatchEvent(new CustomEvent("strata:merge-state", { detail: { active: on } }));
}

/* ———————————————————— Pure helpers ———————————————————— */

/** Mine-then-theirs text for "Use both" (source = yours, target = theirs). */
export function bothMineFirst(hunk) {
  return [hunk?.source ?? "", hunk?.target ?? ""].filter((s) => s !== "").join("\n");
}

/** The text a hunk pick produces. "both" is mine then theirs. */
export function pickText(hunk, pick) {
  if (!pick) return "";
  switch (pick.choice) {
    case "source":
      return hunk.source;
    case "target":
      return hunk.target;
    case "both":
      return bothMineFirst(hunk);
    default:
      return pick.text || "";
  }
}

function fileComplete(file, pick) {
  if (file.kind === "text") return Array.isArray(pick) && pick.every((p) => p != null);
  return pick != null;
}

function fileSubtitle(file, done) {
  if (done) return "done";
  if (file.kind === "text") return plural((file.hunks || []).length, "hunk");
  if (file.reason === "binary") return "binary";
  if (file.reason === "delete-vs-modify") return "deleted";
  return "whole file";
}

/* ———————————————————— Entry ———————————————————— */

/**
 * Opens the resolver inside container.
 * opts: { report, mr, toast, onAbort, onComplete, onBack? }
 * onComplete(input) may return a promise; if it rejects the resolver stays open.
 */
export function openConflictResolver(container, opts) {
  closeConflictResolver();
  const report = opts.report || { files: [] };
  const files = report.files || [];
  cf = {
    container,
    report,
    files,
    mr: opts.mr || {},
    toast: opts.toast || (() => {}),
    onAbort: opts.onAbort || (() => {}),
    onComplete: opts.onComplete || (() => {}),
    onBack: opts.onBack || null,
    picks: emptyPicks(report),
    done: files.map(() => false),
    hunkAt: files.map(() => 0),
    sel: 0,
    busy: false,
    root: null,
  };
  setMergeInProgress(true);

  const mr = cf.mr;
  const backLabel = mr.number ? `‹ !${mr.number} ${mr.title || ""}` : "‹ Back";
  container.innerHTML = `<div class="cfr" role="region" aria-label="Merge conflict resolver">
      <button type="button" class="cfr-back" data-action="back">${escapeHtml(backLabel)}</button>
      <div class="cfr-banner">
        <p class="cfr-banner-text" data-slot="banner" role="status"></p>
        <button type="button" class="cfr-abort" data-action="abort">Abort merge</button>
      </div>
      <div class="cfr-body">
        <aside class="cfr-list" aria-label="Conflicted files">
          <div class="cfr-list-head">Conflicts</div>
          <ul class="cfr-list-rows" data-slot="list"></ul>
        </aside>
        <section class="cfr-main" data-slot="main"></section>
      </div>
      <footer class="cfr-foot">
        <span class="cfr-foot-hint" data-slot="hint"></span>
        <button type="button" class="cfr-btn cfr-btn-secondary" data-action="skip">Skip file</button>
        <button type="button" class="cfr-btn cfr-btn-primary" data-action="primary" data-slot="primary">Mark as resolved</button>
      </footer>
    </div>`;
  cf.root = container.querySelector(".cfr");
  bind(cf.root);
  renderAll();
}

/** Drops resolver state and the merge lock. Leaves the container's markup alone. */
export function closeConflictResolver() {
  if (!cf) return;
  cf = null;
  setMergeInProgress(false);
}

/* ———————————————————— Rendering ———————————————————— */

function slot(name) {
  return cf.root.querySelector(`[data-slot="${name}"]`);
}

function doneCount() {
  return cf.done.filter(Boolean).length;
}

function allDone() {
  return cf.files.length > 0 && cf.done.every(Boolean);
}

function renderAll() {
  renderBanner();
  renderList();
  renderMain();
  renderFoot();
}

function renderBanner() {
  const n = cf.files.length;
  const k = doneCount();
  const target = escapeHtml(cf.mr.targetBranch || "target");
  const source = escapeHtml(cf.mr.sourceBranch || "source");
  slot("banner").innerHTML = `<strong>Merging ${target} into ${source}.</strong>
    ${n === 1 ? "1 file has" : `${n} files have`} conflicts, ${k} of ${n} resolved.
    A snapshot was saved first, so you can always go back.`;
}

function renderList() {
  slot("list").innerHTML = cf.files
    .map((f, i) => {
      const done = cf.done[i];
      const sel = i === cf.sel;
      return `<li>
          <button type="button" class="cfr-row${sel ? " is-selected" : ""}${done ? " is-done" : ""}" data-file="${i}"
            ${sel ? 'aria-current="true"' : ""} title="${escapeHtml(f.path)}">
            <span class="cfr-mark" aria-label="${done ? "Resolved" : "Unresolved"}">${done ? "✓" : "●"}</span>
            <span class="cfr-row-path">${escapeHtml(f.path)}</span>
            <span class="cfr-row-sub">${escapeHtml(fileSubtitle(f, done))}</span>
          </button>
        </li>`;
    })
    .join("");
}

function codeLinesHTML(text) {
  if (text === "") return `<div class="cfr-code-empty">No lines here. This side removed them.</div>`;
  return text
    .split("\n")
    .map(
      (line, i) =>
        `<div class="cfr-ln"><span class="cfr-num">${i + 1}</span><span class="cfr-txt">${escapeHtml(line) || " "}</span></div>`
    )
    .join("");
}

function paneHead(who, branch) {
  return `<div class="cfr-pane-head"><span class="cfr-pane-who">${who}</span> · <span class="cfr-pane-branch">${escapeHtml(
    branch
  )}</span></div>`;
}

function renderMain() {
  const main = slot("main");
  const file = cf.files[cf.sel];
  if (!file) {
    main.innerHTML = `<div class="cfr-empty-state">No conflicts left.</div>`;
    return;
  }
  main.innerHTML = file.kind === "text" ? textFileHTML(file) : wholeFileHTML(file);
  if (file.kind !== "text") return;
  // Assigned rather than templated: the HTML parser drops a textarea's leading newline.
  const at = cf.hunkAt[cf.sel];
  main.querySelector(".cfr-textarea").value = pickText(file.hunks[at], cf.picks[cf.sel][at]);
  syncEditor();
}

function textFileHTML(file) {
  const hunks = file.hunks || [];
  const at = cf.hunkAt[cf.sel];
  const hunk = hunks[at];
  const pick = cf.picks[cf.sel][at];
  // "Use both" is stored as custom with bothOrder so the host gets mine-then-theirs.
  const choice = pick?.bothOrder === "mine-theirs" ? "both" : pick?.choice || "";
  const bothActive = choice === "both";
  const stepper =
    hunks.length > 1
      ? `<div class="cfr-stepper">
          <button type="button" class="cfr-step" data-action="prev" ${at === 0 ? "disabled" : ""} aria-label="Previous conflict">‹ Prev</button>
          <span class="cfr-step-label">Conflict ${at + 1} of ${hunks.length}</span>
          <span class="cfr-step-dots" aria-hidden="true">${hunks
            .map(
              (_, j) =>
                `<i class="cfr-dot${cf.picks[cf.sel][j] ? " is-picked" : ""}${j === at ? " is-current" : ""}" data-hunk="${j}"></i>`
            )
            .join("")}</span>
          <button type="button" class="cfr-step" data-action="next" ${at === hunks.length - 1 ? "disabled" : ""} aria-label="Next conflict">Next ›</button>
        </div>`
      : "";
  const btn = (c, label) =>
    `<button type="button" class="cfr-choice${choice === c ? " is-active" : ""}" data-choice="${c}" aria-pressed="${
      choice === c
    }">${label}</button>`;
  return `${stepper}
    <div class="cfr-sides">
      <div class="cfr-pane cfr-yours${choice === "source" || bothActive ? " is-picked" : ""}">
        ${paneHead("Yours", cf.mr.sourceBranch || "source")}
        <div class="cfr-code">${codeLinesHTML(hunk.source)}</div>
      </div>
      <div class="cfr-pane cfr-theirs${choice === "target" || bothActive ? " is-picked" : ""}">
        ${paneHead("Theirs", cf.mr.targetBranch || "target")}
        <div class="cfr-code">${codeLinesHTML(hunk.target)}</div>
      </div>
    </div>
    <div class="cfr-choices" role="group" aria-label="Resolve this conflict">
      ${btn("source", "Use mine")}
      ${btn("target", "Use theirs")}
      ${btn("both", "Use both")}
      <span class="cfr-choices-hint">Or edit the result below</span>
    </div>
    <div class="cfr-result">
      <div class="cfr-result-head">
        <span class="cfr-result-label">Result</span>
        <span class="cfr-result-meta" data-slot="result-meta"></span>
      </div>
      <div class="cfr-editor${pick ? " is-picked" : ""}">
        <div class="cfr-gutter" aria-hidden="true"><div class="cfr-gutter-inner"></div></div>
        <div class="cfr-edit-wrap">
          <div class="cfr-backdrop" aria-hidden="true"><div class="cfr-backdrop-inner"></div></div>
          <textarea class="cfr-textarea" wrap="off" spellcheck="false" autocomplete="off"
            aria-label="Result for conflict ${at + 1}"
            placeholder="Pick a side above, or type the result here"></textarea>
        </div>
      </div>
    </div>`;
}

function resultMeta(pick) {
  if (!pick) return "Not chosen yet";
  const src = cf.mr.sourceBranch || "yours";
  const tgt = cf.mr.targetBranch || "theirs";
  switch (pick.choice) {
    case "source":
      return `Your lines from ${src}`;
    case "target":
      return `Their lines from ${tgt}`;
    case "both":
      return `Both: ${src}'s lines, then ${tgt}'s`;
    default:
      return pick.bothOrder === "mine-theirs"
        ? `Both: ${src}'s lines, then ${tgt}'s`
        : "Edited by hand";
  }
}

/** Refreshes the gutter, row tint and meta to match the textarea without touching it. */
function syncEditor() {
  const ta = cf.root.querySelector(".cfr-textarea");
  if (!ta) return;
  const pick = cf.picks[cf.sel][cf.hunkAt[cf.sel]];
  const lines = ta.value === "" ? 0 : ta.value.split("\n").length;
  const shown = Math.max(1, lines);
  const nums = [];
  const rows = [];
  for (let i = 0; i < shown; i++) {
    nums.push(`<div>${i + 1}</div>`);
    rows.push(`<div class="cfr-bd-row${pick && i < lines ? " is-on" : ""}"></div>`);
  }
  cf.root.querySelector(".cfr-gutter-inner").innerHTML = nums.join("");
  cf.root.querySelector(".cfr-backdrop-inner").innerHTML = rows.join("");
  cf.root.querySelector(".cfr-editor").classList.toggle("is-picked", !!pick);
  const meta = slot("result-meta");
  if (meta) {
    meta.textContent =
      pick && lines === 0 ? `${resultMeta(pick)} · these lines will be removed` : resultMeta(pick);
  }
  syncScroll(ta);
}

function syncScroll(ta) {
  const y = `translateY(${-ta.scrollTop}px)`;
  cf.root.querySelector(".cfr-gutter-inner").style.transform = y;
  cf.root.querySelector(".cfr-backdrop-inner").style.transform = `translate(${-ta.scrollLeft}px, ${-ta.scrollTop}px)`;
}

function wholeSideHTML(cls, who, branch, has, picked) {
  const status = has ? "Has its own version of this file" : "Deleted this file";
  return `<div class="cfr-pane ${cls}${picked ? " is-picked" : ""}">
      ${paneHead(who, branch)}
      <div class="cfr-whole-side"><span class="cfr-whole-glyph" aria-hidden="true">${has ? "▣" : "⌫"}</span>${status}</div>
    </div>`;
}

function wholeFileHTML(file) {
  const side = cf.picks[cf.sel];
  const src = cf.mr.sourceBranch || "source";
  const tgt = cf.mr.targetBranch || "target";
  const btn = (s, has, keepLabel) =>
    `<button type="button" class="cfr-choice${side === s ? " is-active" : ""}" data-side="${s}" aria-pressed="${side === s}">${
      has ? keepLabel : "Delete file"
    }</button>`;
  let outcome = "Not chosen yet";
  if (side === "source") outcome = file.sourceHasFile ? `Keeps your version from ${src}` : "The file will be deleted";
  if (side === "target") outcome = file.targetHasFile ? `Keeps their version from ${tgt}` : "The file will be deleted";
  return `<div class="cfr-whole">
      <div class="cfr-whole-path">${escapeHtml(file.path)}</div>
      <p class="cfr-whole-reason">${escapeHtml(WHOLE_REASONS[file.reason] || WHOLE_REASONS.other)} Pick which version to keep.</p>
    </div>
    <div class="cfr-sides">
      ${wholeSideHTML("cfr-yours", "Yours", src, file.sourceHasFile, side === "source")}
      ${wholeSideHTML("cfr-theirs", "Theirs", tgt, file.targetHasFile, side === "target")}
    </div>
    <div class="cfr-choices" role="group" aria-label="Pick a version">
      ${btn("source", file.sourceHasFile, "Keep mine")}
      ${btn("target", file.targetHasFile, "Keep theirs")}
    </div>
    <div class="cfr-result cfr-result-whole">
      <div class="cfr-result-head">
        <span class="cfr-result-label">Result</span>
        <span class="cfr-result-meta">${escapeHtml(outcome)}</span>
      </div>
    </div>`;
}

function renderFoot() {
  const file = cf.files[cf.sel];
  const primary = slot("primary");
  const hint = slot("hint");
  const finished = allDone();
  primary.textContent = finished ? "Complete merge" : cf.done[cf.sel] ? "Next unresolved file" : "Mark as resolved";
  primary.disabled = cf.busy;
  cf.root.querySelector('[data-action="skip"]').disabled = cf.busy || finished;
  cf.root.querySelector('[data-action="abort"]').disabled = cf.busy;

  if (cf.busy) {
    hint.textContent = "Committing the merge…";
  } else if (finished) {
    hint.textContent = "Every file is resolved.";
  } else if (file?.kind === "text") {
    const picks = cf.picks[cf.sel];
    const chosen = picks.filter(Boolean).length;
    hint.textContent = picks.length > 1 ? `${chosen} of ${picks.length} conflicts in this file chosen` : "";
  } else {
    hint.textContent = "";
  }
}

/* ———————————————————— Actions ———————————————————— */

function selectFile(i) {
  if (i < 0 || i >= cf.files.length) return;
  cf.sel = i;
  renderList();
  renderMain();
  renderFoot();
}

function nextOpenFile(from) {
  const n = cf.files.length;
  for (let step = 1; step <= n; step++) {
    const i = (from + step) % n;
    if (!cf.done[i]) return i;
  }
  return -1;
}

function setHunk(j) {
  const hunks = cf.files[cf.sel].hunks || [];
  if (j < 0 || j >= hunks.length) return;
  cf.hunkAt[cf.sel] = j;
  renderMain();
  renderFoot();
}

function chooseHunk(choice) {
  const at = cf.hunkAt[cf.sel];
  const hunk = cf.files[cf.sel].hunks[at];
  // Host "both" writes theirs-then-mine; send custom with mine-then-theirs instead.
  if (choice === "both") {
    cf.picks[cf.sel][at] = {
      choice: "custom",
      text: bothMineFirst(hunk),
      bothOrder: "mine-theirs",
    };
  } else {
    cf.picks[cf.sel][at] = { choice, text: "" };
  }
  renderMain();
  renderFoot();
}

function chooseSide(side) {
  cf.picks[cf.sel] = side;
  renderMain();
  renderFoot();
}

function onEdit(ta) {
  const at = cf.hunkAt[cf.sel];
  cf.picks[cf.sel][at] = { choice: "custom", text: ta.value };
  cf.root.querySelectorAll(".cfr-choice").forEach((b) => {
    b.classList.remove("is-active");
    b.setAttribute("aria-pressed", "false");
  });
  cf.root.querySelectorAll(".cfr-pane").forEach((p) => p.classList.remove("is-picked"));
  cf.root.querySelector(`.cfr-dot[data-hunk="${at}"]`)?.classList.add("is-picked");
  syncEditor();
  renderFoot();
}

function markResolved() {
  const i = cf.sel;
  const file = cf.files[i];
  if (!cf.done[i]) {
    if (file.kind === "text") {
      const missing = cf.picks[i].findIndex((p) => p == null);
      if (missing >= 0) {
        cf.toast(`Choose a result for conflict ${missing + 1} of ${cf.picks[i].length} first`);
        setHunk(missing);
        return;
      }
    } else if (cf.picks[i] == null) {
      cf.toast("Pick which version of this file to keep first");
      return;
    }
    cf.done[i] = true;
  }
  renderBanner();
  const next = nextOpenFile(i);
  if (next >= 0) selectFile(next);
  else {
    renderList();
    renderFoot();
  }
}

function skipFile() {
  const next = nextOpenFile(cf.sel);
  if (next < 0 || next === cf.sel) {
    cf.toast("This is the only file left to resolve");
    return;
  }
  selectFile(next);
}

async function completeMerge() {
  const input = countUnresolved(cf.picks) === 0 ? buildResolveInput(cf.report, cf.picks) : null;
  if (!input) {
    const i = cf.files.findIndex((f, j) => !fileComplete(f, cf.picks[j]));
    if (i >= 0) {
      cf.done[i] = false;
      renderBanner();
      selectFile(i);
    }
    cf.toast("Some conflicts still need a choice");
    return;
  }
  const n = cf.files.length;
  const ok = window.confirm(
    `Complete the merge?\n\nThis commits ${plural(n, "resolved file")} to ${cf.mr.sourceBranch}, merging in ${cf.mr.targetBranch}.`
  );
  if (!ok) return;
  const me = cf;
  me.busy = true;
  renderFoot();
  try {
    await me.onComplete(input);
    if (cf === me) closeConflictResolver();
  } catch {
    if (cf === me) {
      me.busy = false;
      renderFoot();
    }
  }
}

function hasProgress() {
  return doneCount() > 0 || countUnresolved(cf.picks) < countChoices(cf.picks);
}

function abortMerge() {
  const ok = window.confirm(
    "Abort this merge?\n\nYour choices will be discarded. Nothing is committed and the merge request stays as it is."
  );
  if (!ok) return;
  const onAbort = cf.onAbort;
  closeConflictResolver();
  onAbort();
}

function goBack() {
  if (hasProgress() && !window.confirm("Leave the conflict resolver? Your choices so far will be lost.")) return;
  const handler = cf.onBack || cf.onAbort;
  closeConflictResolver();
  handler();
}

function bind(root) {
  root.addEventListener("click", (e) => {
    if (!cf || cf.root !== root) return;
    const row = e.target.closest(".cfr-row");
    if (row) {
      selectFile(Number(row.dataset.file));
      return;
    }
    const choice = e.target.closest("[data-choice]");
    if (choice) {
      chooseHunk(choice.dataset.choice);
      return;
    }
    const side = e.target.closest("[data-side]");
    if (side) {
      chooseSide(side.dataset.side);
      return;
    }
    const dot = e.target.closest(".cfr-dot");
    if (dot) {
      setHunk(Number(dot.dataset.hunk));
      return;
    }
    const act = e.target.closest("[data-action]");
    if (!act || act.disabled || cf.busy) return;
    switch (act.dataset.action) {
      case "back":
        goBack();
        break;
      case "abort":
        abortMerge();
        break;
      case "prev":
        setHunk(cf.hunkAt[cf.sel] - 1);
        break;
      case "next":
        setHunk(cf.hunkAt[cf.sel] + 1);
        break;
      case "skip":
        skipFile();
        break;
      case "primary":
        if (allDone()) completeMerge();
        else markResolved();
        break;
    }
  });

  root.addEventListener("input", (e) => {
    if (!cf || cf.root !== root) return;
    if (e.target.classList.contains("cfr-textarea")) onEdit(e.target);
  });

  root.addEventListener(
    "scroll",
    (e) => {
      if (cf && e.target.classList?.contains("cfr-textarea")) syncScroll(e.target);
    },
    true
  );

  root.addEventListener("keydown", (e) => {
    if (!cf || cf.root !== root || e.target.closest("textarea")) return;
    const file = cf.files[cf.sel];
    if (file?.kind === "text" && (file.hunks || []).length > 1) {
      if (e.key === "[") setHunk(cf.hunkAt[cf.sel] - 1);
      else if (e.key === "]") setHunk(cf.hunkAt[cf.sel] + 1);
    }
    if (e.target.closest(".cfr-row") && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
      e.preventDefault();
      selectFile(cf.sel + (e.key === "ArrowDown" ? 1 : -1));
      root.querySelector(".cfr-row.is-selected")?.focus();
    }
  });
}
