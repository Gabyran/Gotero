import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

import "../src/runtime/zotero-shim.js";
import "../src/runtime/snapshot.js";
import "../src/runtime/content-runner.js";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_TRANSLATORS = path.resolve(__dirname, "../dist/chrome/translators");

function loadCompiledTranslatorIntoRegistry(translatorId) {
  const filePath = path.join(DIST_TRANSLATORS, `${translatorId}.js`);
  const source = fs.readFileSync(filePath, "utf8");
  vm.runInThisContext(source, { filename: filePath });
}

// 轻量 DOM + XPath 测试夹具，模拟浏览器已渲染页面
function createMiniDom(rootSpecs, { url, title }) {
  class MiniNode {
    constructor(tagName, attrs = {}, textContent = "", children = []) {
      this.nodeType = 1;
      this.tagName = tagName.toUpperCase();
      this.namespaceURI = "http://www.w3.org/1999/xhtml";
      this._attrs = new Map(Object.entries(attrs));
      this._text = textContent;
      this.children = [];
      this.parentNode = null;
      this.dataset = {};
      for (const [k, v] of this._attrs.entries()) {
        if (k.startsWith("data-")) {
          const camel = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
          this.dataset[camel] = v;
        }
      }
      for (const c of children) {
        c.parentNode = this;
        this.children.push(c);
      }
    }
    get id() { return this._attrs.get("id") || ""; }
    get className() { return this._attrs.get("class") || ""; }
    get href() {
      const h = this._attrs.get("href");
      if (!h) return "";
      try { return new URL(h, url).href; } catch { return h; }
    }
    get src() {
      const s = this._attrs.get("src");
      if (!s) return "";
      try { return new URL(s, url).href; } catch { return s; }
    }
    get title() { return this._attrs.get("title") || ""; }
    get value() { return this._attrs.get("value") || ""; }
    get textContent() {
      if (this.children.length === 0) return this._text;
      return this._text + this.children.map((c) => c.textContent).join("");
    }
    get innerHTML() {
      return this.children.map((c) => c.outerHTML).join("") || this._text;
    }
    get outerHTML() {
      const attrs = Array.from(this._attrs.entries()).map(([k, v]) => ` ${k}="${v}"`).join("");
      return `<${this.tagName.toLowerCase()}${attrs}>${this.innerHTML}</${this.tagName.toLowerCase()}>`;
    }
    get attributes() {
      return Array.from(this._attrs.entries()).map(([name, value]) => ({ name, value }));
    }
    hasAttribute(k) { return this._attrs.has(k); }
    getAttribute(k) { return this._attrs.has(k) ? this._attrs.get(k) : null; }
    setAttribute(k, v) { this._attrs.set(k, String(v)); }
    removeAttribute(k) { this._attrs.delete(k); }
    remove() {}
    insertBefore(n) { this.children.unshift(n); }
    appendChild(n) { this.children.push(n); }
    cloneNode() {
      return new MiniNode(
        this.tagName,
        Object.fromEntries(this._attrs.entries()),
        this._text,
        this.children.map((c) => c.cloneNode(true))
      );
    }
    getElementById(id) {
      return this.querySelector(`#${id}`);
    }
    querySelector(sel) {
      return this.querySelectorAll(sel)[0] || null;
    }
    querySelectorAll(sel) {
      const out = [];
      const selectors = sel.split(",").map((s) => s.trim());
      const visit = (node) => {
        for (const child of node.children) {
          if (selectors.some((s) => matchCss(child, s))) out.push(child);
          visit(child);
        }
      };
      visit(this);
      return out;
    }
  }

  function matchCss(node, sel) {
    if (sel === "*") return true;
    const tokens = sel.trim().replace(/\s*>\s*/g, " > ").split(/\s+/);
    const leaf = tokens[tokens.length - 1];
    if (!matchSimple(node, leaf)) return false;
    if (tokens.length === 1) return true;
    let cur = node.parentNode;
    for (let i = tokens.length - 2; i >= 0; i--) {
      if (tokens[i] === ">") {
        i--;
        if (!cur || !matchSimple(cur, tokens[i])) return false;
        cur = cur.parentNode;
      } else {
        while (cur && !matchSimple(cur, tokens[i])) cur = cur.parentNode;
        if (!cur) return false;
        cur = cur.parentNode;
      }
    }
    return true;
  }

  function matchSimple(node, token) {
    let rest = token;
    const tagMatch = rest.match(/^[a-zA-Z0-9]+/);
    if (tagMatch) {
      if (node.tagName !== tagMatch[0].toUpperCase()) return false;
      rest = rest.slice(tagMatch[0].length);
    }
    while (rest.length > 0) {
      if (rest.startsWith("#")) {
        const m = rest.match(/^#([a-zA-Z0-9_-]+)/);
        rest = rest.slice(m[0].length);
        if (node.id !== m[1]) return false;
      } else if (rest.startsWith(".")) {
        const m = rest.match(/^\.([a-zA-Z0-9_-]+)/);
        rest = rest.slice(m[0].length);
        const classes = node.className.split(/\s+/);
        if (!classes.includes(m[1])) return false;
      } else if (rest.startsWith("[")) {
        const m = rest.match(/^\[([^=$~\]]+)([$~]?=)?(?:["']?([^"'\]]*)["']?)?\]/);
        if (!m) return false;
        rest = rest.slice(m[0].length);
        const attrVal = node.getAttribute(m[1]);
        if (m[2] === "$=") {
          if (!attrVal || !attrVal.endsWith(m[3])) return false;
        } else if (m[2] === "~=") {
          if (!attrVal || !attrVal.split(/\s+/).includes(m[3])) return false;
        } else if (m[2] === "=") {
          if (attrVal !== m[3]) return false;
        } else if (!node.hasAttribute(m[1])) {
          return false;
        }
      } else {
        return false;
      }
    }
    return true;
  }

  const el = (tag, attrs, text, children) => new MiniNode(tag, attrs, text, children);
  const root = rootSpecs(el);
  root.ownerDocument = null;

  const doc = {
    nodeType: 9,
    title,
    URL: url,
    baseURI: url,
    location: new URL(url),
    documentElement: root,
    head: root.querySelector("head"),
    body: root.querySelector("body"),
    styleSheets: [],
    createElement: (tag) => new MiniNode(tag),
    getElementById: (id) => root.querySelector(`#${id}`),
    getElementsByClassName: (cls) => root.querySelectorAll(`.${cls}`),
    getElementsByTagName: (tag) => root.querySelectorAll(tag),
    querySelector: (sel) => root.querySelector(sel),
    querySelectorAll: (sel) => root.querySelectorAll(sel),
    evaluate(xpathExpr, contextNode) {
      const ctx = contextNode?.nodeType === 9 ? contextNode.documentElement : contextNode;
      let matched = [];
      // 覆盖测试用到的常见 Zotero XPath 模式
      if (xpathExpr === '//span[@class="Z3988"]') {
        matched = ctx.querySelectorAll("span.Z3988");
      } else if (xpathExpr === '//a[@class="gsc_oci_title_link"]/@href') {
        const a = ctx.querySelector("a.gsc_oci_title_link");
        if (a) matched = [{ nodeType: 2, nodeValue: a.getAttribute("href"), textContent: a.getAttribute("href") }];
      } else if (xpathExpr === '//tr[not(.//tr) and .//a[@class="fz14"]]') {
        matched = ctx.querySelectorAll("tr").filter((tr) => tr.querySelector("a.fz14"));
      } else if (xpathExpr === './/a[@class="fz14"]') {
        matched = ctx.querySelectorAll("a.fz14");
      } else if (xpathExpr === './node()[not(name()="SCRIPT")]') {
        matched = [{ nodeType: 3, textContent: ctx.textContent }];
      } else if (xpathExpr === "//a[@name='pdfDown']" || xpathExpr === '//a[@name="pdfDown"]') {
        matched = ctx.querySelectorAll('a[name="pdfDown"]');
      } else if (xpathExpr === "//input[@id='loginuserid']" || xpathExpr === '//input[@id="loginuserid"]') {
        matched = ctx.querySelectorAll("#loginuserid");
      } else if (xpathExpr.includes("citation_")) {
        const m = xpathExpr.match(/citation_[a-z_]+/);
        if (m) {
          for (const meta of ctx.querySelectorAll(`meta[name="${m[0]}"]`)) {
            matched.push({ nodeType: 2, nodeValue: meta.getAttribute("content"), textContent: meta.getAttribute("content") });
          }
        }
      }
      return {
        snapshotLength: matched.length,
        snapshotItem: (i) => matched[i],
      };
    },
  };

  const attachDoc = (node) => {
    node.ownerDocument = doc;
    for (const c of node.children) attachDoc(c);
  };
  attachDoc(root);
  return doc;
}

test("静态打包规则运行时：Embedded Metadata 单条文献抓取", async () => {
  const EMBEDDED_ID = "951c027d-74ac-47d4-a107-9c3069ab7b48";
  loadCompiledTranslatorIntoRegistry(EMBEDDED_ID);

  const doc = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, "", [
          el("meta", { name: "citation_title", content: "Deep Residual Learning for Image Recognition" }),
          el("meta", { name: "citation_author", content: "He, Kaiming" }),
          el("meta", { name: "citation_author", content: "Zhang, Xiangyu" }),
          el("meta", { name: "citation_journal_title", content: "CVPR" }),
          el("meta", { name: "citation_publication_date", content: "2016-06-01" }),
          el("meta", { name: "citation_doi", content: "10.1109/CVPR.2016.90" }),
          el("meta", { name: "citation_pdf_url", content: "https://example.edu/resnet.pdf" }),
        ]),
        el("body", {}, "", [el("h1", {}, "Deep Residual Learning")]),
      ]),
    { url: "https://example.edu/papers/resnet", title: "ResNet Paper" }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({
    candidateIds: [EMBEDDED_ID],
    doc,
    url: doc.URL,
  });
  assert.equal(detected.matched, true);
  assert.equal(detected.translatorId, EMBEDDED_ID);
  assert.equal(detected.label, "Embedded Metadata");
  assert.equal(detected.itemType, "journalArticle");

  const captured = await runner.executeCapture({
    translatorId: EMBEDDED_ID,
    doc,
    url: doc.URL,
    saveSnapshot: true,
  });
  assert.equal(captured.mode, "items");
  assert.equal(captured.items.length, 1);
  assert.equal(captured.items[0].title, "Deep Residual Learning for Image Recognition");
  assert.equal(captured.items[0].DOI, "10.1109/CVPR.2016.90");
  assert.equal(captured.items[0].creators.length, 2);
  assert.ok(captured.snapshot?.html.includes("Deep Residual Learning"));
});

test("静态打包规则运行时：COinS 识别与抓取", async () => {
  const COINS_ID = "05d07af9-105a-4572-99f6-a8e231c0daef";
  loadCompiledTranslatorIntoRegistry(COINS_ID);

  const doc = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("span", {
            class: "Z3988",
            title:
              "ctx_ver=Z39.88-2004&rft_val_fmt=info%3Aofi%2Ffmt%3Akev%3Amtx%3Ajournal&rft.genre=article&rft.atitle=Attention+Is+All+You+Need&rft.au=Ashish+Vaswani&rft.jtitle=NeurIPS&rft.date=2017",
          }),
        ]),
      ]),
    { url: "https://example.org/coins-demo", title: "COinS Demo" }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({ candidateIds: [COINS_ID], doc, url: doc.URL });
  assert.equal(detected.matched, true);
  assert.equal(detected.itemType, "journalArticle");

  const captured = await runner.executeCapture({ translatorId: COINS_ID, doc, url: doc.URL });
  assert.equal(captured.mode, "items");
  assert.equal(captured.items[0].title, "Attention Is All You Need");
  assert.equal(captured.items[0].publicationTitle, "NeurIPS");
});

test("静态打包规则运行时：CNKI 单篇抓取（含 RefWorks 桥接 /gotero/v1/import 与 PDF 链接）", async () => {
  const CNKI_ID = "5c95b67b-41c5-4f55-b71a-48d5d7183063";
  loadCompiledTranslatorIntoRegistry(CNKI_ID);

  const doc = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("h1", {}, "大语言模型文献计量分析"),
          el("input", { id: "loginuserid", value: "user123" }),
          el("a", { name: "pdfDown", href: "https://kns.cnki.net/kcms/download.aspx?filename=TEST001" }, "PDF下载"),
        ]),
      ]),
    {
      url: "https://kns.cnki.net/kcms2/article/abstract?dbname=CJFDLAST2023&filename=TEST001",
      title: "大语言模型文献计量分析 - 中国知网",
    }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({ candidateIds: [CNKI_ID], doc, url: doc.URL });
  assert.equal(detected.matched, true);
  assert.equal(detected.label, "CNKI");
  assert.equal(detected.itemType, "journalArticle");

  let importCalled = false;
  const captured = await runner.executeCapture({
    translatorId: CNKI_ID,
    doc,
    url: doc.URL,
    transport: {
      async fetchText(reqUrl) {
        assert.ok(reqUrl.includes("cnki.net/dm/api/ShowExport"));
        return {
          status: 200,
          responseURL: reqUrl,
          body: "RT Journal Article\nT1 大语言模型文献计量分析\nA1 张三\nJF 情报学报\nYR 2023\n",
        };
      },
      async importData(payload) {
        importCalled = true;
        assert.equal(payload.translatorID, "1a3506da-a303-4b0a-a1cd-f216e6138d86");
        assert.ok(payload.data.includes("T1 大语言模型文献计量分析"));
        return {
          items: [
            {
              itemType: "journalArticle",
              title: "大语言模型文献计量分析",
              creators: [{ lastName: "张三", firstName: "", creatorType: "author" }],
              publicationTitle: "情报学报",
              date: "2023",
              tags: ["大模型:12"],
            },
          ],
        };
      },
    },
  });

  assert.equal(importCalled, true);
  assert.equal(captured.mode, "items");
  assert.equal(captured.items.length, 1);
  assert.equal(captured.items[0].creators[0].lastName, "张");
  assert.equal(captured.items[0].creators[0].firstName, "三");
  assert.equal(captured.items[0].attachments[0].mimeType, "application/pdf");
});

test("静态打包规则运行时：CNKI 新版 kcms2/article/abstract?v=...（无 #loginuserid，支持 .btn-dlpdf 与 a#pdfDown 与 CAJ 回退）", async () => {
  const CNKI_ID = "5c95b67b-41c5-4f55-b71a-48d5d7183063";
  loadCompiledTranslatorIntoRegistry(CNKI_ID);
  const articleUrl =
    "https://kns.cnki.net/kcms2/article/abstract?v=12-QoRTU8Tdy7hWmmHDwIeOzFki_nGll1HWm3AJc9ixP0et5fKdCQBgzIeq7foUSjTyd8Pg5I_ZOMOl3CV9GA91pCX2fpZCHlYTxElIyz1hxHBHxiXnJA008kr5M_Vsg_iFfpmwHkV6qi8oAoSwsjQjIKXN6de3KJGyUPiFBn18Im7U0Q7CCnRoh08VcWHrc";

  // 场景 1：典型新版页面（无 #loginuserid、无 #paramdbcode，依赖 .btn-note 与 .btn-dlpdf/.btn-dlcaj）
  const docModern = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("input", { id: "param-filename", value: "JSJX202601001" }),
          el("input", { id: "paramresource", value: "JOURNAL" }),
          el("div", { class: "doc-top" }, "", [
            el("div", { class: "top-tip" }, "计算机学报. 2026,49(01):1-15"),
            el("li", { class: "btn-note" }, "", [
              el("a", { href: "https://x.cnki.net/read/index?dbcode=CJFD&tablename=CJFDLAST2026&filename=JSJX202601001" }, "笔记"),
            ]),
          ]),
          el("div", { class: "wx-tit" }, "", [el("h1", {}, "知网新版页面附件抓取测试")]),
          el("h3", { id: "authorpart" }, "", [
            el("span", {}, "", [el("a", {}, "张三")]),
            el("span", {}, "", [el("a", {}, "李四")]),
          ]),
          el("span", { class: "abstract-text" }, "这是摘要内容。"),
          el("p", { class: "keywords" }, "", [el("a", {}, "知网;"), el("a", {}, "PDF附件")]),
          el("li", { class: "btn-dlpdf" }, "", [
            el("a", { href: "https://bar.cnki.net/bar/download/order?id=pdf_001" }, "PDF下载"),
          ]),
          el("li", { class: "btn-dlcaj" }, "", [
            el("a", { href: "https://bar.cnki.net/bar/download/order?id=caj_001" }, "CAJ下载"),
          ]),
        ]),
      ]),
    { url: articleUrl, title: "知网新版页面附件抓取测试 - 中国知网" }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({ candidateIds: [CNKI_ID], doc: docModern, url: articleUrl });
  assert.equal(detected.matched, true);
  assert.equal(detected.itemType, "journalArticle");

  const captured = await runner.executeCapture({
    translatorId: CNKI_ID,
    doc: docModern,
    url: articleUrl,
  });
  assert.equal(captured.mode, "items");
  assert.equal(captured.items.length, 1);
  assert.equal(captured.items[0].title, "知网新版页面附件抓取测试");
  assert.equal(captured.items[0].publicationTitle, "计算机学报");
  assert.equal(captured.items[0].attachments.length, 1);
  assert.equal(captured.items[0].attachments[0].mimeType, "application/pdf");
  assert.equal(captured.items[0].attachments[0].url, "https://bar.cnki.net/bar/download/order?id=pdf_001");
  assert.equal(captured.items[0].attachments[0].fallbackUrl, "https://bar.cnki.net/bar/download/order?id=caj_001");
  assert.equal(captured.items[0].attachments[0].fallbackMimeType, "application/caj");

  // 场景 2：无 .btn-dlpdf 包装，使用 a#pdfDown（且跳过无效 javascript:void(0) 链接）
  const docIdSelector = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("input", { id: "paramresource", value: "DISSERTATION" }),
          el("div", { class: "wx-tit" }, "", [el("h1", {}, "某博士学位论文")]),
          el("h3", { id: "authorpart" }, "王五"),
          el("a", { id: "pdfDown", href: "https://bar.cnki.net/bar/download/order?id=thesis_pdf" }, "PDF下载"),
        ]),
      ]),
    { url: articleUrl, title: "某博士学位论文 - 中国知网" }
  );

  const det2 = await runner.detectCurrentPage({ candidateIds: [CNKI_ID], doc: docIdSelector, url: articleUrl });
  assert.equal(det2.matched, true);
  assert.equal(det2.itemType, "thesis");

  const cap2 = await runner.executeCapture({
    translatorId: CNKI_ID,
    doc: docIdSelector,
    url: articleUrl,
  });
  assert.equal(cap2.items.length, 1);
  assert.equal(cap2.items[0].attachments.length, 1);
  assert.equal(cap2.items[0].attachments[0].url, "https://bar.cnki.net/bar/download/order?id=thesis_pdf");

  // 场景 3：PDF 按钮为 javascript:void(0) 时跳过并取到 CAJ 下载链接
  const docCajOnly = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("div", { class: "wx-tit" }, "", [el("h1", {}, "仅含CAJ的文献")]),
          el("a", { id: "pdfDown", href: "javascript:void(0)" }, "PDF下载"),
          el("a", { id: "cajDown", href: "/kcms2/article/download?id=caj_rel" }, "CAJ下载"),
        ]),
      ]),
    { url: articleUrl, title: "仅含CAJ的文献 - 中国知网" }
  );

  const det3 = await runner.detectCurrentPage({ candidateIds: [CNKI_ID], doc: docCajOnly, url: articleUrl });
  assert.equal(det3.matched, true);
  const cap3 = await runner.executeCapture({
    translatorId: CNKI_ID,
    doc: docCajOnly,
    url: articleUrl,
  });
  assert.equal(cap3.items.length, 1);
  assert.equal(cap3.items[0].attachments.length, 1);
  assert.equal(cap3.items[0].attachments[0].mimeType, "application/caj");
  assert.equal(cap3.items[0].attachments[0].url, "https://kns.cnki.net/kcms2/article/download?id=caj_rel");

  // 场景 4：知网学位论文 CAJ 与 PDF 按钮重复使用 id="pdfDown" 时优先命中真正 PDF（.btn-dlpdf > a）
  const docDupIdThesis = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("input", { id: "paramresource", value: "DISSERTATION" }),
          el("div", { class: "wx-tit" }, "", [el("h1", {}, "学位论文重复pdfDown测试")]),
          el("li", { class: "btn-dlcaj" }, "", [
            el("a", { id: "pdfDown", href: "https://bar.cnki.net/bar/download/order?id=thesis_caj_first" }, "CAJ下载"),
          ]),
          el("li", { class: "btn-dlpdf" }, "", [
            el("a", { id: "pdfDown", href: "https://bar.cnki.net/bar/download/order?id=thesis_pdf_real" }, "PDF下载"),
          ]),
        ]),
      ]),
    { url: articleUrl, title: "学位论文重复pdfDown测试 - 中国知网" }
  );

  const cap4 = await runner.executeCapture({
    translatorId: CNKI_ID,
    doc: docDupIdThesis,
    url: articleUrl,
  });
  assert.equal(cap4.items.length, 1);
  assert.equal(cap4.items[0].attachments.length, 1);
  assert.equal(cap4.items[0].attachments[0].mimeType, "application/pdf");
  assert.equal(cap4.items[0].attachments[0].url, "https://bar.cnki.net/bar/download/order?id=thesis_pdf_real");
  assert.equal(cap4.items[0].attachments[0].fallbackUrl, "https://bar.cnki.net/bar/download/order?id=thesis_caj_first");
});

test("静态打包规则运行时：Google Scholar 列表页多条文献检测与勾选批量保存", async () => {
  const GS_ID = "57a00950-f0d1-4b41-b6ba-44ff0fc30289";
  loadCompiledTranslatorIntoRegistry(GS_ID);

  const doc = createMiniDom(
    (el) =>
      el("html", {}, "", [
        el("head", {}, ""),
        el("body", {}, "", [
          el("div", { class: "gs_r", "data-cid": "cid_001" }, "", [
            el("h3", { class: "gs_rt" }, "", [el("a", { href: "https://example.org/p1" }, "Paper One: Neural Retrieval")]),
          ]),
          el("div", { class: "gs_r", "data-cid": "cid_002" }, "", [
            el("h3", { class: "gs_rt" }, "", [el("a", { href: "https://example.org/p2" }, "Paper Two: Graph Indexing")]),
          ]),
        ]),
      ]),
    {
      url: "https://scholar.google.com/scholar?q=neural+retrieval",
      title: "neural retrieval - Google Scholar",
    }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({ candidateIds: [GS_ID], doc, url: doc.URL });
  assert.equal(detected.matched, true);
  assert.equal(detected.itemType, "multiple");
  assert.equal(detected.items.length, 2);
  assert.deepEqual(
    detected.items.map((i) => i.id),
    ["cid_001", "cid_002"]
  );

  // 仅勾选第 2 条保存
  const fetchedUrls = [];
  const captured = await runner.executeCapture({
    translatorId: GS_ID,
    selectedIds: ["cid_002"],
    doc,
    url: doc.URL,
    transport: {
      async fetchText(reqUrl) {
        fetchedUrls.push(reqUrl);
        if (reqUrl.includes("output=cite")) {
          return {
            status: 200,
            responseURL: reqUrl,
            body: '<a class="gs_citi" href="https://scholar.googleusercontent.com/scholar.bib?q=info:cid_002">BibTeX</a>',
          };
        }
        return {
          status: 200,
          responseURL: reqUrl,
          body: "@article{paper2, title={Paper Two: Graph Indexing}, year={2025}}",
        };
      },
      async importData(payload) {
        assert.ok(payload.data.includes("Paper Two"));
        return {
          items: [
            {
              itemType: "journalArticle",
              title: "Paper Two: Graph Indexing",
              date: "2025",
            },
          ],
        };
      },
    },
  });

  assert.equal(captured.mode, "items");
  assert.equal(captured.items.length, 1);
  assert.equal(captured.items[0].title, "Paper Two: Graph Indexing");
  assert.ok(fetchedUrls.some((u) => u.includes("cid_002")));
  assert.ok(!fetchedUrls.some((u) => u.includes("cid_001")));
});

test("无匹配识别规则时降级为 webcapture 上传 HTML + URL", async () => {
  const doc = createMiniDom(
    (el) => el("html", {}, "", [el("head", {}, ""), el("body", {}, "", [el("h1", {}, "普通文章标题")])]),
    { url: "https://blog.example.com/2026/post", title: "普通博客文章" }
  );

  const runner = globalThis.__GOTERO_RUNNER__;
  const detected = await runner.detectCurrentPage({ candidateIds: [], doc, url: doc.URL });
  assert.equal(detected.matched, false);
  assert.equal(detected.itemType, "webpage");

  const captured = await runner.executeCapture({
    translatorId: "",
    doc,
    url: doc.URL,
    saveSnapshot: true,
  });
  assert.equal(captured.mode, "webcapture");
  assert.equal(captured.url, "https://blog.example.com/2026/post");
  assert.ok(captured.html.includes("普通文章标题"));
  assert.ok(captured.snapshot?.html.includes("普通文章标题"));
});
