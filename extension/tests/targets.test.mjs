import test from "node:test";
import assert from "node:assert/strict";
import { buildTargetEntries, filterTargetEntries } from "../src/common/targets.js";

test("分类层级树：保留父子归属、支持深层嵌套与同名子分类区分", () => {
  const targets = [
    { id: "L1", libraryID: 1, name: "My Library", type: "library", level: 0, parentId: "" },
    { id: "C1", libraryID: 1, collectionKey: "ESP", name: "01 西班牙文学", type: "collection", level: 1, parentId: "L1" },
    { id: "C2", libraryID: 1, collectionKey: "SER", name: "01 Serranilla", type: "collection", level: 2, parentId: "C1" },
    { id: "C3", libraryID: 1, collectionKey: "E20", name: "20 世纪", type: "collection", level: 2, parentId: "C1" },
    { id: "C4", libraryID: 1, collectionKey: "LAT", name: "02 拉美文学", type: "collection", level: 1, parentId: "L1" },
    { id: "C5", libraryID: 1, collectionKey: "CIE", name: "01 Cien años de soledad", type: "collection", level: 2, parentId: "C4" },
    { id: "C6", libraryID: 1, collectionKey: "MAG", name: "魔幻现实主义", type: "collection", level: 3, parentId: "C5" },
    { id: "C7", libraryID: 1, collectionKey: "D4", name: "四级专题", type: "collection", level: 4, parentId: "C6" },
    { id: "C8", libraryID: 1, collectionKey: "D5", name: "五级专题", type: "collection", level: 5, parentId: "C7" },
    { id: "C9", libraryID: 1, collectionKey: "L20", name: "20 世纪", type: "collection", level: 2, parentId: "C4" },
  ];

  const entries = buildTargetEntries(targets, "我的文库");
  assert.deepEqual(
    entries.map((e) => e.optionLabel),
    [
      "My Library",
      "　├ 01 西班牙文学",
      "　│　├ 01 Serranilla",
      "　│　└ 20 世纪",
      "　└ 02 拉美文学",
      "　　　├ 01 Cien años de soledad",
      "　　　│　└ 魔幻现实主义",
      "　　　│　　　└ 四级专题",
      "　　　│　　　　　└ 五级专题",
      "　　　└ 20 世纪",
    ],
  );

  // 同名子分类「20 世纪」通过完整路径清晰区分
  const esp20 = entries.find((e) => e.id === "C3");
  const lat20 = entries.find((e) => e.id === "C9");
  assert.equal(esp20.displayName, "01 西班牙文学 / 20 世纪");
  assert.equal(esp20.pathText, "My Library / 01 西班牙文学 / 20 世纪");
  assert.equal(lat20.displayName, "02 拉美文学 / 20 世纪");
  assert.equal(lat20.pathText, "My Library / 02 拉美文学 / 20 世纪");

  // 过滤关键词时保留命中节点的完整父级链
  const filtered = filterTargetEntries(entries, "五级");
  assert.deepEqual(
    filtered.map((e) => e.id),
    ["L1", "C4", "C5", "C6", "C7", "C8"],
  );
});

test("分类层级树：即使服务端返回乱序（仅含 parentId），仍能按树形重构顺序", () => {
  const unordered = [
    { id: "L1", libraryID: 1, name: "My Library", type: "library", level: 0, parentId: "" },
    { id: "C3", libraryID: 1, name: "三级节点", type: "collection", level: 1, parentId: "C2" },
    { id: "C1", libraryID: 1, name: "一级节点", type: "collection", level: 1, parentId: "L1" },
    { id: "C2", libraryID: 1, name: "二级节点", type: "collection", level: 1, parentId: "C1" },
  ];

  const entries = buildTargetEntries(unordered);
  assert.deepEqual(
    entries.map((e) => [e.id, e.level, e.pathText]),
    [
      ["L1", 0, "My Library"],
      ["C1", 1, "My Library / 一级节点"],
      ["C2", 2, "My Library / 一级节点 / 二级节点"],
      ["C3", 3, "My Library / 一级节点 / 二级节点 / 三级节点"],
    ],
  );
});

test("分类层级树：兼容仅提供 level 的旧版响应与多文库场景", () => {
  const legacy = [
    { id: "L1", name: "我的文库", level: 0 },
    { id: "C1", name: "深度学习", level: 1 },
    { id: "C2", name: "论文精读", level: 2 },
    { id: "L2", name: "课题组文库", level: 0 },
    { id: "C3", name: "共享资料", level: 1 },
  ];

  const entries = buildTargetEntries(legacy);
  assert.deepEqual(
    entries.map((e) => [e.id, e.optionLabel, e.pathText]),
    [
      ["L1", "我的文库", "我的文库"],
      ["C1", "　└ 深度学习", "我的文库 / 深度学习"],
      ["C2", "　　　└ 论文精读", "我的文库 / 深度学习 / 论文精读"],
      ["L2", "课题组文库", "课题组文库"],
      ["C3", "　└ 共享资料", "课题组文库 / 共享资料"],
    ],
  );
});

test("Popup 脚本集成：渲染树形分类选择器、路径提示与折叠/选中交互", async () => {
  const elements = new Map();
  const makeEl = (id, tag = "div") => {
    const classes = new Set();
    const attrs = new Map();
    const listeners = {};
    const children = [];
    const el = {
      id,
      tagName: tag.toUpperCase(),
      dataset: {},
      textContent: "",
      title: "",
      value: "",
      checked: false,
      disabled: false,
      children,
      classList: {
        add: (...c) => c.forEach((x) => classes.add(x)),
        remove: (...c) => c.forEach((x) => classes.delete(x)),
        toggle: (c, force) => (force === undefined ? (classes.has(c) ? classes.delete(c) : classes.add(c)) : (force ? classes.add(c) : classes.delete(c))),
        contains: (c) => classes.has(c),
      },
      className: "",
      setAttribute: (k, v) => attrs.set(k, String(v)),
      getAttribute: (k) => attrs.get(k) ?? null,
      appendChild(child) {
        children.push(child);
        return child;
      },
      set innerHTML(v) {
        if (v === "") children.length = 0;
      },
      addEventListener(type, fn) {
        (listeners[type] ||= []).push(fn);
      },
      dispatch(type, ev = {}) {
        for (const fn of listeners[type] || []) {
          fn({ stopPropagation() {}, target: el, ...ev });
        }
      },
      contains(target) {
        return target === el || children.some((c) => c.contains?.(target));
      },
      querySelectorAll() {
        return [];
      },
      querySelector() {
        return null;
      },
    };
    return el;
  };

  for (const id of [
    "view-loading", "view-offline", "view-unpaired", "view-pairing",
    "view-unsupported", "view-single", "view-multiple", "header-status",
    "footer", "loading-text", "single-type-badge", "single-rule-label",
    "single-title", "single-url", "single-target-picker", "single-target-btn",
    "single-target-btn-icon", "single-target-btn-text", "single-target-menu",
    "single-target-search-wrap", "single-target-search", "single-target-tree",
    "single-target-path", "single-snapshot", "single-feedback", "btn-save-single",
    "multi-target-picker", "multi-target-btn", "multi-target-btn-icon",
    "multi-target-btn-text", "multi-target-menu", "multi-target-search-wrap",
    "multi-target-search", "multi-target-tree", "multi-target-path",
  ]) {
    elements.set(id, makeEl(id));
  }

  let domReadyCb = null;
  const prevDoc = globalThis.document;
  const prevBrowser = globalThis.browser;
  globalThis.document = {
    getElementById: (id) => elements.get(id) || null,
    createElement: (tag) => makeEl("", tag),
    addEventListener: (ev, cb) => {
      if (ev === "DOMContentLoaded") domReadyCb = cb;
    },
  };
  globalThis.browser = {
    runtime: {
      sendMessage: async (msg) => {
        if (msg.type === "GOTERO_GET_STATUS") {
          return {
            state: "ready",
            selectedTargetId: "C2",
            targets: [
              { id: "L1", libraryID: 1, name: "My Library", type: "library", level: 0, parentId: "" },
              { id: "C1", libraryID: 1, name: "01 西班牙文学", type: "collection", level: 1, parentId: "L1" },
              { id: "C2", libraryID: 1, name: "20 世纪", type: "collection", level: 2, parentId: "C1" },
            ],
          };
        }
        if (msg.type === "GOTERO_DETECT_TAB") {
          return {
            tabId: 1,
            url: "https://example.org/paper",
            title: "Test Paper",
            itemType: "journalArticle",
            matched: true,
          };
        }
        return { ok: true };
      },
    },
  };

  try {
    await import(`../src/popup/popup.js?t=${Date.now()}`);
    assert.ok(domReadyCb);
    await domReadyCb();
    await new Promise((r) => setTimeout(r, 20));

    assert.equal(elements.get("single-target-btn-text").textContent, "20 世纪");
    const pathEl = elements.get("single-target-path");
    assert.equal(pathEl.textContent, "层级：My Library / 01 西班牙文学 / 20 世纪");
    assert.equal(pathEl.classList.contains("hidden"), false);

    // 打开树形菜单并验证 3 个层级节点
    elements.get("single-target-btn").dispatch("click");
    const treeEl = elements.get("single-target-tree");
    assert.equal(treeEl.children.length, 3);
    assert.equal(treeEl.children[2].getAttribute("aria-selected"), "true");

    // 选中「01 西班牙文学」后更新按钮文本与层级提示
    treeEl.children[1].dispatch("click");
    assert.equal(elements.get("single-target-btn-text").textContent, "01 西班牙文学");
    assert.equal(pathEl.textContent, "层级：My Library / 01 西班牙文学");
    assert.equal(elements.get("single-target-menu").classList.contains("hidden"), true);
  } finally {
    globalThis.document = prevDoc;
    globalThis.browser = prevBrowser;
  }
});
