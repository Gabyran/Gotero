import test from "node:test";
import assert from "node:assert/strict";
import "../src/runtime/snapshot.js";

const { capturePageSnapshot } = globalThis.__GOTERO_SNAPSHOT__;

function createMockElement(tagName, attrs = {}, children = []) {
  const attrMap = new Map(Object.entries(attrs));
  const el = {
    nodeType: 1,
    tagName: tagName.toUpperCase(),
    children,
    attributes: [],
    options: [],
    value: attrs.value || "",
    checked: Boolean(attrs.checked),
    width: attrs.width || 0,
    height: attrs.height || 0,
    textContent: attrs.textContent || "",
    _refreshAttributes() {
      this.attributes = Array.from(attrMap.entries()).map(([name, value]) => ({ name, value }));
    },
    hasAttribute(name) {
      return attrMap.has(name);
    },
    getAttribute(name) {
      return attrMap.has(name) ? attrMap.get(name) : null;
    },
    setAttribute(name, value) {
      attrMap.set(name, String(value));
      this._refreshAttributes();
    },
    removeAttribute(name) {
      attrMap.delete(name);
      this._refreshAttributes();
    },
    remove() {
      this._removed = true;
    },
    insertBefore(node) {
      this.children.unshift(node);
    },
    appendChild(node) {
      this.children.push(node);
    },
    replaceWith(node) {
      this._replacedWith = node;
    },
    querySelector(sel) {
      return this.querySelectorAll(sel)[0] || null;
    },
    querySelectorAll(sel) {
      const results = [];
      const visit = (node) => {
        if (!node || node._removed) return;
        for (const child of node.children || []) {
          if (child._removed) continue;
          if (matchesSimpleSelector(child, sel)) results.push(child);
          visit(child);
        }
      };
      visit(this);
      return results;
    },
    cloneNode() {
      const clonedChildren = this.children.map((c) => c.cloneNode(true));
      const copyAttrs = {};
      for (const [k, v] of attrMap.entries()) copyAttrs[k] = v;
      if (this.textContent) copyAttrs.textContent = this.textContent;
      return createMockElement(this.tagName, copyAttrs, clonedChildren);
    },
    get outerHTML() {
      if (this._removed) return "";
      const attrStr = Array.from(attrMap.entries())
        .map(([k, v]) => ` ${k}="${String(v).replace(/"/g, "&quot;")}"`)
        .join("");
      const inner = this.children.length > 0
        ? this.children.map((c) => c.outerHTML).join("")
        : (this.textContent || "");
      return `<${this.tagName.toLowerCase()}${attrStr}>${inner}</${this.tagName.toLowerCase()}>`;
    },
  };
  el._refreshAttributes();
  return el;
}

function matchesSimpleSelector(el, sel) {
  const parts = sel.split(",").map((s) => s.trim());
  return parts.some((part) => {
    if (part === "*") return true;
    if (part === "head") return el.tagName === "HEAD";
    if (part === "meta[charset]") return el.tagName === "META" && el.hasAttribute("charset");
    if (part === "script, link[rel='preload'][as='script']" || part === "script") return el.tagName === "SCRIPT";
    if (part.includes("link[rel='preload']")) {
      return el.tagName === "LINK" && el.getAttribute("rel") === "preload" && el.getAttribute("as") === "script";
    }
    if (part === "link[rel~='stylesheet']") {
      return el.tagName === "LINK" && String(el.getAttribute("rel") || "").split(/\s+/).includes("stylesheet");
    }
    if (part === "input, textarea, select") return ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName);
    if (part === "canvas") return el.tagName === "CANVAS";
    return el.tagName === part.toUpperCase();
  });
}

test("网页快照：清除 script/on* 事件、绝对化 URL、保留元信息与 single-file-core 适配", async () => {
  const scriptEl = createMockElement("script", { src: "/app.js" });
  const linkEl = createMockElement("a", { href: "/paper/123.pdf", onclick: "track()" });
  linkEl.textContent = "下载全文";
  const imgEl = createMockElement("img", { src: "../fig1.png" });
  const headEl = createMockElement("head", {}, [scriptEl]);
  const bodyEl = createMockElement("body", {}, [linkEl, imgEl]);
  const htmlEl = createMockElement("html", {}, [headEl, bodyEl]);

  const doc = {
    title: "测试文献页面",
    location: { href: "https://journal.example.edu/articles/2026/a1" },
    baseURI: "https://journal.example.edu/articles/2026/a1",
    documentElement: htmlEl,
    styleSheets: [],
    createElement: (tag) => createMockElement(tag),
    querySelectorAll: (sel) => htmlEl.querySelectorAll(sel),
  };

  delete globalThis.singlefile;
  const snap = await capturePageSnapshot(doc);
  assert.equal(snap.engine, "inline-dom");
  assert.equal(snap.mimeType, "text/html");
  assert.ok(!snap.html.includes("<script"));
  assert.ok(!snap.html.includes("onclick="));
  assert.ok(snap.html.includes('href="https://journal.example.edu/paper/123.pdf"'));
  assert.ok(snap.html.includes('src="https://journal.example.edu/articles/fig1.png"'));
  assert.ok(snap.html.includes('gotero-snapshot-url'));

  // 验证 single-file-core（AGPL-3.0）优先适配槽
  globalThis.singlefile = {
    async getPageData() {
      return { content: "<!DOCTYPE html><html><body>single-file-core</body></html>", title: "SF Title" };
    },
  };
  try {
    const sfSnap = await capturePageSnapshot(doc);
    assert.equal(sfSnap.engine, "single-file-core");
    assert.equal(sfSnap.title, "SF Title");
    assert.ok(sfSnap.html.includes("single-file-core"));
  } finally {
    delete globalThis.singlefile;
  }
});
