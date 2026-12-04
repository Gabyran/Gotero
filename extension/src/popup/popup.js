// Gotero 抓取弹层状态机（连接检测 -> 4 位码配对 -> 单条/多条文献识别与保存）

import { sendRuntimeMessage } from "../common/browser.js";
import { formatItemType, UI_TEXT } from "../common/i18n.js";
import { buildTargetEntries, filterTargetEntries } from "../common/targets.js";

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

const SVG_NS = "http://www.w3.org/2000/svg";

function $(id) {
  return document.getElementById(id);
}

function createTargetIcon(kind) {
  if (typeof document.createElementNS !== "function") {
    const span = document.createElement("span");
    span.textContent = kind === "library" ? "📚" : "📁";
    return span;
  }
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("width", "14");
  svg.setAttribute("height", "14");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("fill", "none");

  const path = document.createElementNS(SVG_NS, "path");
  if (kind === "library") {
    path.setAttribute(
      "d",
      "M2.5 3.2A1.2 1.2 0 0 1 3.7 2h2.6a1.2 1.2 0 0 1 1.2 1.2V14H3.7a1.2 1.2 0 0 1-1.2-1.2V3.2Zm5-0.2h2.2a1.2 1.2 0 0 1 1.2 1.2V14H7.5V3Zm3.9 1.1 1.9-.5a1 1 0 0 1 1.2.7l1.9 7.8a1 1 0 0 1-.7 1.2l-1.9.5-2.4-9.7Z",
    );
    path.setAttribute("stroke", "currentColor");
    path.setAttribute("stroke-width", "1.2");
    path.setAttribute("stroke-linejoin", "round");
  } else {
    path.setAttribute(
      "d",
      "M1.8 4.2A1.2 1.2 0 0 1 3 3h3.1l1.2 1.4H13A1.2 1.2 0 0 1 14.2 5.6v6.2A1.2 1.2 0 0 1 13 13H3a1.2 1.2 0 0 1-1.2-1.2V4.2Z",
    );
    path.setAttribute("stroke", "currentColor");
    path.setAttribute("stroke-width", "1.2");
    path.setAttribute("stroke-linejoin", "round");
  }
  svg.appendChild(path);
  return svg;
}

function createTargetPicker(prefix) {
  let entries = [];
  let selectedId = "";
  let query = "";
  let isOpen = false;
  const collapsed = new Set();

  const btn = () => $(`${prefix}-target-btn`);
  const btnIcon = () => $(`${prefix}-target-btn-icon`);
  const btnText = () => $(`${prefix}-target-btn-text`);
  const menu = () => $(`${prefix}-target-menu`);
  const searchWrap = () => $(`${prefix}-target-search-wrap`);
  const searchInput = () => $(`${prefix}-target-search`);
  const treeEl = () => $(`${prefix}-target-tree`);
  const pathEl = () => $(`${prefix}-target-path`);
  const rootEl = () => $(`${prefix}-target-picker`);

  function getSelectedEntry() {
    return entries.find((e) => e.id === selectedId) || entries[0] || null;
  }

  function updateTrigger() {
    const selected = getSelectedEntry();
    const iconBox = btnIcon();
    if (iconBox) {
      iconBox.innerHTML = "";
      iconBox.appendChild(createTargetIcon(selected?.level === 0 ? "library" : "collection"));
    }
    const textBox = btnText();
    if (textBox) {
      textBox.textContent = selected?.name || UI_TEXT.defaultLibraryName;
      textBox.title = selected?.pathText || UI_TEXT.defaultLibraryName;
    }
    const hint = pathEl();
    if (hint) {
      if (selected && selected.level > 0 && selected.pathText) {
        hint.textContent = `层级：${selected.pathText}`;
        hint.title = selected.pathText;
        hint.classList.remove("hidden");
      } else {
        hint.textContent = "";
        hint.title = "";
        hint.classList.add("hidden");
      }
    }
  }

  function isHiddenByCollapse(entry, byId) {
    if (query.trim()) return false;
    let curId = entry.parentId;
    while (curId) {
      if (collapsed.has(curId)) return true;
      curId = byId.get(curId)?.parentId || "";
    }
    return false;
  }

  function renderTree() {
    const listEl = treeEl();
    if (!listEl) return;
    listEl.innerHTML = "";

    const byId = new Map();
    for (const e of entries) {
      if (e.id) byId.set(e.id, e);
    }

    const filtered = filterTargetEntries(entries, query);
    const visible = filtered.filter((e) => !isHiddenByCollapse(e, byId));

    if (visible.length === 0) {
      const empty = document.createElement("li");
      empty.className = "target-empty";
      empty.textContent = "未找到匹配的分类";
      listEl.appendChild(empty);
      return;
    }

    for (const entry of visible) {
      const li = document.createElement("li");
      const isSelected = entry.id === selectedId;
      li.className = `target-node${isSelected ? " selected" : ""}${entry.level === 0 ? " is-library" : ""}`;
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", isSelected ? "true" : "false");
      li.dataset.id = entry.id;
      li.title = entry.pathText;

      if (entry.level > 0) {
        const guides = document.createElement("span");
        guides.className = "target-guides";
        for (const hasNext of entry.ancestorHasNext) {
          const g = document.createElement("span");
          g.className = hasNext ? "target-guide line" : "target-guide";
          guides.appendChild(g);
        }
        const branch = document.createElement("span");
        branch.className = `target-guide branch${entry.isLastSibling ? "" : " has-next"}`;
        guides.appendChild(branch);
        li.appendChild(guides);
      }

      if (entry.hasChildren && !query.trim()) {
        const foldBtn = document.createElement("button");
        foldBtn.type = "button";
        foldBtn.className = "target-fold";
        const isCollapsed = collapsed.has(entry.id);
        foldBtn.textContent = isCollapsed ? "▸" : "▾";
        foldBtn.setAttribute("aria-label", isCollapsed ? "展开子分类" : "收起子分类");
        foldBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          if (collapsed.has(entry.id)) {
            collapsed.delete(entry.id);
          } else {
            collapsed.add(entry.id);
          }
          renderTree();
        });
        li.appendChild(foldBtn);
      } else {
        const spacer = document.createElement("span");
        spacer.className = "target-fold-spacer";
        li.appendChild(spacer);
      }

      const icon = document.createElement("span");
      icon.className = "target-node-icon";
      icon.appendChild(createTargetIcon(entry.level === 0 ? "library" : "collection"));
      li.appendChild(icon);

      const nameSpan = document.createElement("span");
      nameSpan.className = "target-node-name";
      nameSpan.textContent = entry.name;
      li.appendChild(nameSpan);

      if (isSelected) {
        const check = document.createElement("span");
        check.className = "target-node-check";
        check.textContent = "✓";
        li.appendChild(check);
      }

      li.addEventListener("click", () => {
        selectedId = entry.id;
        updateTrigger();
        renderTree();
        close();
      });

      listEl.appendChild(li);
    }
  }

  function open() {
    isOpen = true;
    menu()?.classList.remove("hidden");
    btn()?.setAttribute("aria-expanded", "true");
    renderTree();
    const selectedNode = treeEl()?.querySelector?.(".target-node.selected");
    selectedNode?.scrollIntoView?.({ block: "nearest" });
    if (!searchWrap()?.classList.contains("hidden")) {
      searchInput()?.focus?.();
    }
  }

  function close() {
    isOpen = false;
    menu()?.classList.add("hidden");
    btn()?.setAttribute("aria-expanded", "false");
  }

  function setTargets(targets, preferredId) {
    entries = buildTargetEntries(targets, UI_TEXT.defaultLibraryName);
    const hasPreferred = preferredId && entries.some((e) => e.id === preferredId);
    selectedId = hasPreferred ? preferredId : entries[0]?.id || "L1";
    query = "";
    collapsed.clear();
    if (searchInput()) searchInput().value = "";
    searchWrap()?.classList.toggle("hidden", entries.length <= 8);
    close();
    updateTrigger();
    renderTree();
  }

  function bind() {
    btn()?.addEventListener("click", () => {
      if (isOpen) close();
      else open();
    });
    searchInput()?.addEventListener("input", (ev) => {
      query = ev.target?.value || "";
      renderTree();
    });
    document.addEventListener("click", (ev) => {
      if (!isOpen) return;
      const root = rootEl();
      if (root && typeof root.contains === "function" && !root.contains(ev.target)) {
        close();
      }
    });
    document.addEventListener("keydown", (ev) => {
      if (isOpen && ev.key === "Escape") {
        close();
        btn()?.focus?.();
      }
    });
  }

  return {
    bind,
    setTargets,
    open,
    close,
    getValue: () => getSelectedEntry()?.id || "",
    getDisplayName: () => getSelectedEntry()?.displayName || UI_TEXT.defaultLibraryName,
    getEntries: () => entries,
  };
}

const singleTargetPicker = createTargetPicker("single");
const multiTargetPicker = createTargetPicker("multi");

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
    multiTargetPicker.setTargets(currentTargets, currentSelectedTargetId);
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
  singleTargetPicker.setTargets(currentTargets, currentSelectedTargetId);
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
  const targetId = singleTargetPicker.getValue();
  const targetName = singleTargetPicker.getDisplayName();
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
  const targetId = multiTargetPicker.getValue();
  const targetName = multiTargetPicker.getDisplayName();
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
  singleTargetPicker.bind();
  multiTargetPicker.bind();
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
