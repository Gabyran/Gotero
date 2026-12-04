// Gotero 抓取弹层状态机（连接检测 -> 4 位码配对 -> 单条/多条文献识别与保存）

import { sendRuntimeMessage } from "../common/browser.js";
import { formatItemType, UI_TEXT } from "../common/i18n.js";

const VIEWS = [
  "view-loading",
  "view-offline",
  "view-unpaired",
  "view-pairing",
  "view-unsupported",
  "view-single",
  "view-multiple",
];

let pollTimer = null;
let currentDetect = null;
let currentTargets = [];
let currentSelectedTargetId = "";

function $(id) {
  return document.getElementById(id);
}

function showView(viewId, { paired = false } = {}) {
  for (const id of VIEWS) {
    $(id)?.classList.toggle("hidden", id !== viewId);
  }
  $("header-status")?.classList.toggle("hidden", !paired);
  $("footer")?.classList.toggle("hidden", !paired);
}

function setNotice(el, kind, message) {
  if (!el) return;
  if (!message) {
    el.className = "notice hidden";
    el.textContent = "";
    return;
  }
  el.className = `notice ${kind}`;
  el.textContent = message;
}

function populateTargetSelect(selectEl, targets, selectedId) {
  if (!selectEl) return;
  selectEl.innerHTML = "";
  const list = Array.isArray(targets) && targets.length > 0
    ? targets
    : [{ id: "L1", name: UI_TEXT.defaultLibraryName, level: 0 }];

  for (const t of list) {
    const opt = document.createElement("option");
    opt.value = t.id || "";
    const level = Number(t.level || 0);
    const indent = level > 0 ? "　".repeat(Math.min(level, 4)) + "└ " : "";
    opt.textContent = `${indent}${t.name || UI_TEXT.defaultLibraryName}`;
    if (selectedId && opt.value === selectedId) {
      opt.selected = true;
    }
    selectEl.appendChild(opt);
  }
}

function stopPolling() {
  if (pollTimer) {
    clearTimeout(pollTimer);
    pollTimer = null;
  }
}

function getSelectedMultipleIds() {
  const checks = $("multi-list")?.querySelectorAll('input[type="checkbox"]:checked') || [];
  return Array.from(checks).map((c) => c.value);
}

function updateMultipleSelectionCount() {
  const count = getSelectedMultipleIds().length;
  const countEl = $("multi-selected-count");
  const btn = $("btn-save-multi");
  if (countEl) countEl.textContent = `已选 ${count} 条`;
  if (btn) {
    btn.textContent = UI_TEXT.saveMultipleBtn(count);
    btn.disabled = count === 0;
  }
}

function renderMultipleList(items) {
  const listEl = $("multi-list");
  if (!listEl) return;
  listEl.innerHTML = "";

  for (const item of items) {
    const li = document.createElement("li");
    li.className = "multi-item";

    const label = document.createElement("label");
    const cb = document.createElement("input");
    cb.type = "checkbox";
    cb.value = item.id;
    cb.checked = true;
    cb.addEventListener("change", updateMultipleSelectionCount);

    const span = document.createElement("span");
    span.className = "multi-item-title";
    span.textContent = item.title || item.id;

    label.appendChild(cb);
    label.appendChild(span);
    li.appendChild(label);
    listEl.appendChild(li);
  }
  updateMultipleSelectionCount();
}

function formatHostAndPath(rawUrl) {
  try {
    const u = new URL(rawUrl);
    return `${u.host}${u.pathname === "/" ? "" : u.pathname}`;
  } catch {
    return rawUrl || "";
  }
}

async function detectAndRenderTab() {
  showView("view-loading", { paired: true });
  $("loading-text").textContent = UI_TEXT.detecting;

  const detect = await sendRuntimeMessage({ type: "GOTERO_DETECT_TAB" });
  currentDetect = detect;

  if (!detect || detect.unsupported) {
    showView("view-unsupported", { paired: true });
    return;
  }

  if (detect.itemType === "multiple" && Array.isArray(detect.items) && detect.items.length > 0) {
    $("multi-heading").textContent = UI_TEXT.multipleHeading(detect.items.length);
    $("multi-rule-label").textContent = detect.label
      ? `${UI_TEXT.rulePrefix}${detect.label}`
      : `${UI_TEXT.rulePrefix}${UI_TEXT.genericRuleLabel}`;
    renderMultipleList(detect.items);
    populateTargetSelect($("multi-target"), currentTargets, currentSelectedTargetId);
    $("multi-snapshot").checked = false;
    setNotice($("multi-feedback"), "", "");
    showView("view-multiple", { paired: true });
    return;
  }

  $("single-type-badge").textContent = formatItemType(detect.itemType);
  $("single-rule-label").textContent = detect.label
    ? `${UI_TEXT.rulePrefix}${detect.label}`
    : `${UI_TEXT.rulePrefix}${UI_TEXT.genericRuleLabel}`;
  $("single-title").textContent = detect.title || detect.url || "未命名网页";
  $("single-url").textContent = formatHostAndPath(detect.url);
  populateTargetSelect($("single-target"), currentTargets, currentSelectedTargetId);
  $("single-snapshot").checked = !detect.matched;
  setNotice($("single-feedback"), "", "");
  showView("view-single", { paired: true });
}

async function initialize() {
  stopPolling();
  showView("view-loading");
  $("loading-text").textContent = "正在连接 Gotero…";

  const status = await sendRuntimeMessage({ type: "GOTERO_GET_STATUS" });
  if (!status || status.state === "offline") {
    showView("view-offline");
    return;
  }
  if (status.state === "unpaired") {
    setNotice($("unpaired-notice"), "", "");
    showView("view-unpaired");
    return;
  }

  currentTargets = status.targets || [];
  currentSelectedTargetId = status.selectedTargetId || "";
  await detectAndRenderTab();
}

async function beginPairing() {
  stopPolling();
  showView("view-pairing");
  $("pair-code-box").textContent = "----";
  $("pair-polling").classList.remove("hidden");
  $("pair-status-text").textContent = UI_TEXT.pairingWaiting;
  $("btn-repair").classList.add("hidden");

  let start;
  try {
    start = await sendRuntimeMessage({ type: "GOTERO_PAIR_START" });
  } catch (err) {
    $("pair-polling").classList.add("hidden");
    $("pair-status-text").textContent = err?.message || "获取配对码失败";
    $("btn-repair").classList.remove("hidden");
    return;
  }

  const pairID = start?.pairID || start?.pairId;
  if (!start?.code || !pairID) {
    showView("view-offline");
    return;
  }

  $("pair-code-box").textContent = String(start.code);

  const poll = async () => {
    try {
      const res = await sendRuntimeMessage({
        type: "GOTERO_PAIR_POLL",
        pairID,
      });
      if (res?.status === "approved") {
        await initialize();
        return;
      }
      if (res?.status === "expired" || res?.status === "rejected") {
        $("pair-polling").querySelector(".spinner")?.classList.add("hidden");
        $("pair-status-text").textContent =
          res.status === "rejected" ? UI_TEXT.pairingRejected : UI_TEXT.pairingExpired;
        $("btn-repair").classList.remove("hidden");
        return;
      }
      pollTimer = setTimeout(poll, 1200);
    } catch {
      showView("view-offline");
    }
  };

  pollTimer = setTimeout(poll, 1000);
}

async function handleSaveSingle() {
  if (!currentDetect) return;
  const btn = $("btn-save-single");
  const feedback = $("single-feedback");
  const targetSelect = $("single-target");
  const targetId = targetSelect?.value || "";
  const targetName = targetSelect?.selectedOptions?.[0]?.textContent?.replace(/^[\s\u3000└]+/, "") || UI_TEXT.defaultLibraryName;
  const saveSnapshot = Boolean($("single-snapshot")?.checked);

  btn.disabled = true;
  setNotice(feedback, "info", UI_TEXT.savingProgress);

  try {
    const res = await sendRuntimeMessage({
      type: "GOTERO_SAVE_TAB",
      tabId: currentDetect.tabId,
      url: currentDetect.url,
      translatorId: currentDetect.translatorId || "",
      targetId,
      saveSnapshot,
    });
    if (res?.unauthorized) {
      setNotice($("unpaired-notice"), "error", res.error || "配对已失效，请重新配对");
      showView("view-unpaired");
      return;
    }
    if (!res?.ok) {
      setNotice(feedback, "error", res?.error || "保存失败，请检查 Gotero 状态");
      return;
    }
    if (res.attachmentsSaved > 0) {
      setNotice(feedback, "success", UI_TEXT.saveSuccessSingleWithAttachments(targetName, res.attachmentsSaved));
    } else if (res.attachmentsRequested > 0 && res.attachmentsFailed > 0) {
      setNotice(feedback, "info", UI_TEXT.saveSuccessSingleAttachmentMissing(targetName));
    } else {
      setNotice(feedback, "success", UI_TEXT.saveSuccessSingle(targetName));
    }
  } catch (err) {
    setNotice(feedback, "error", err?.message || "保存失败");
  } finally {
    btn.disabled = false;
  }
}

async function handleSaveMultiple() {
  if (!currentDetect) return;
  const selectedIds = getSelectedMultipleIds();
  const feedback = $("multi-feedback");
  if (selectedIds.length === 0) {
    setNotice(feedback, "error", UI_TEXT.saveEmptySelection);
    return;
  }

  const btn = $("btn-save-multi");
  const targetSelect = $("multi-target");
  const targetId = targetSelect?.value || "";
  const targetName = targetSelect?.selectedOptions?.[0]?.textContent?.replace(/^[\s\u3000└]+/, "") || UI_TEXT.defaultLibraryName;
  const saveSnapshot = Boolean($("multi-snapshot")?.checked);

  btn.disabled = true;
  setNotice(feedback, "info", UI_TEXT.savingProgress);

  try {
    const res = await sendRuntimeMessage({
      type: "GOTERO_SAVE_TAB",
      tabId: currentDetect.tabId,
      url: currentDetect.url,
      translatorId: currentDetect.translatorId || "",
      selectedIds,
      targetId,
      saveSnapshot,
    });
    if (res?.unauthorized) {
      setNotice($("unpaired-notice"), "error", res.error || "配对已失效，请重新配对");
      showView("view-unpaired");
      return;
    }
    if (!res?.ok) {
      setNotice(feedback, "error", res?.error || "批量保存失败");
      return;
    }
    const savedCount = res.count || selectedIds.length;
    if (res.attachmentsSaved > 0) {
      setNotice(
        feedback,
        "success",
        UI_TEXT.saveSuccessMultipleWithAttachments(savedCount, targetName, res.attachmentsSaved)
      );
    } else {
      setNotice(feedback, "success", UI_TEXT.saveSuccessMultiple(savedCount, targetName));
    }
  } catch (err) {
    setNotice(feedback, "error", err?.message || "批量保存失败");
  } finally {
    btn.disabled = false;
    updateMultipleSelectionCount();
  }
}

function bindEvents() {
  $("btn-retry-connect")?.addEventListener("click", initialize);
  $("btn-start-pair")?.addEventListener("click", beginPairing);
  $("btn-repair")?.addEventListener("click", beginPairing);
  $("btn-save-single")?.addEventListener("click", handleSaveSingle);
  $("btn-save-multi")?.addEventListener("click", handleSaveMultiple);

  $("btn-select-all")?.addEventListener("click", () => {
    const boxes = $("multi-list")?.querySelectorAll('input[type="checkbox"]') || [];
    for (const box of boxes) box.checked = true;
    updateMultipleSelectionCount();
  });

  $("btn-invert-select")?.addEventListener("click", () => {
    const boxes = $("multi-list")?.querySelectorAll('input[type="checkbox"]') || [];
    for (const box of boxes) box.checked = !box.checked;
    updateMultipleSelectionCount();
  });

  $("btn-disconnect")?.addEventListener("click", async () => {
    await sendRuntimeMessage({ type: "GOTERO_DISCONNECT" });
    setNotice($("unpaired-notice"), "info", UI_TEXT.pairConfirmDisconnect);
    showView("view-unpaired");
  });
}

document.addEventListener("DOMContentLoaded", () => {
  bindEvents();
  initialize();
});
