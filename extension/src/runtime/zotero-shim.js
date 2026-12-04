// Gotero 纯 JS Zotero 站点识别规则运行时垫片（静态编译方案 F，无动态代码求值）
// 通过 chrome.scripting.executeScript 注入真实页面隔离环境运行静态编译后的识别规则。

(function (root) {
  function defaultProxyFetch(url, options = {}) {
    const api = globalThis.browser || globalThis.chrome;
    if (!api?.runtime?.sendMessage) {
      return Promise.reject(new Error("扩展后台消息通道不可用"));
    }
    return api.runtime.sendMessage({
      type: "GOTERO_PROXY_FETCH",
      url,
      options,
    });
  }

  function defaultImportBridge(payload) {
    const api = globalThis.browser || globalThis.chrome;
    if (!api?.runtime?.sendMessage) {
      return Promise.reject(new Error("扩展后台消息通道不可用"));
    }
    return api.runtime.sendMessage({
      type: "GOTERO_IMPORT_BRIDGE",
      payload,
    });
  }

  function defaultEnsureTranslator(translatorID) {
    const api = globalThis.browser || globalThis.chrome;
    if (!api?.runtime?.sendMessage) {
      return Promise.resolve(false);
    }
    return api.runtime.sendMessage({
      type: "GOTERO_ENSURE_TRANSLATOR",
      translatorID,
    });
  }

  function trimInternal(str) {
    if (str === null || str === undefined) return "";
    return String(str).replace(/[\s\u00A0]+/g, " ").trim();
  }

  function trim(str) {
    if (str === null || str === undefined) return "";
    return String(str).trim();
  }

  function resolveURL(base, rel) {
    if (!rel) return base || "";
    try {
      return new URL(rel, base || "https://localhost/").href;
    } catch {
      return rel;
    }
  }

  function unescapeHTML(str) {
    if (!str) return "";
    return String(str)
      .replace(/&amp;/g, "&")
      .replace(/&lt;/g, "<")
      .replace(/&gt;/g, ">")
      .replace(/&quot;/g, '"')
      .replace(/&#39;|&apos;/g, "'")
      .replace(/&nbsp;/g, " ")
      .replace(/&#(\d+);/g, (_, d) => String.fromCodePoint(Number(d)))
      .replace(/&#x([0-9a-fA-F]+);/g, (_, h) => String.fromCodePoint(parseInt(h, 16)));
  }

  function text2html(str) {
    if (!str) return "";
    return String(str)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/\n/g, "<br>");
  }

  function cleanDOI(doi) {
    if (!doi) return "";
    const m = String(doi).match(/10\.\d{4,9}\/[^\s"'<>]+/);
    return m ? m[0].replace(/[.,;)\]]+$/, "") : "";
  }

  function cleanISBN(isbn) {
    if (!isbn) return "";
    const cleaned = String(isbn).replace(/[^0-9Xx]/g, "").toUpperCase();
    if (cleaned.length === 10 || cleaned.length === 13) return cleaned;
    return String(isbn).trim();
  }

  function cleanISSN(issn) {
    if (!issn) return "";
    const m = String(issn).match(/\d{4}-?\d{3}[\dXx]/);
    if (!m) return String(issn).trim();
    const raw = m[0].replace(/-/g, "").toUpperCase();
    return `${raw.slice(0, 4)}-${raw.slice(4)}`;
  }

  function cleanURL(url) {
    if (!url) return "";
    try {
      return new URL(String(url).trim()).href;
    } catch {
      return String(url).trim();
    }
  }

  function cleanTags(tags) {
    if (!tags) return [];
    const arr = Array.isArray(tags) ? tags : [tags];
    return arr
      .map((t) => (typeof t === "string" ? trimInternal(t) : t?.tag ? { ...t, tag: trimInternal(t.tag) } : t))
      .filter((t) => (typeof t === "string" ? t.length > 0 : Boolean(t?.tag)));
  }

  function cleanAuthor(author, type = "author", useComma = false) {
    const raw = trimInternal(author);
    if (!raw) return { firstName: "", lastName: "", creatorType: type || "author" };
    if (raw.includes(",") || useComma) {
      const idx = raw.indexOf(",");
      if (idx !== -1) {
        const last = trimInternal(raw.slice(0, idx));
        const first = trimInternal(raw.slice(idx + 1));
        return { firstName: first, lastName: last, creatorType: type || "author" };
      }
    }
    const parts = raw.split(/\s+/);
    if (parts.length === 1) {
      return { lastName: parts[0], fieldMode: 1, creatorType: type || "author" };
    }
    const lastName = parts.pop();
    const firstName = parts.join(" ");
    return { firstName, lastName, creatorType: type || "author" };
  }

  function strToISO(str) {
    if (!str) return "";
    const s = trimInternal(str);
    const iso = s.match(/(\d{4})-(\d{1,2})-(\d{1,2})/);
    if (iso) return `${iso[1]}-${iso[2].padStart(2, "0")}-${iso[3].padStart(2, "0")}`;
    const ym = s.match(/(\d{4})[-/](\d{1,2})/);
    if (ym) return `${ym[1]}-${ym[2].padStart(2, "0")}`;
    const y = s.match(/\b(1[5-9]\d{2}|20\d{2})\b/);
    if (y) return y[1];
    const parsed = Date.parse(s);
    if (!Number.isNaN(parsed)) {
      return new Date(parsed).toISOString().slice(0, 10);
    }
    return s;
  }

  function strToDate(str) {
    const iso = strToISO(str);
    const m = iso.match(/^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/);
    if (!m) return { literal: String(str || "") };
    const out = { year: Number(m[1]) };
    if (m[2]) out.month = Number(m[2]) - 1;
    if (m[3]) out.day = Number(m[3]);
    return out;
  }

  function formatDate(d) {
    if (!d) return "";
    if (typeof d === "string") return strToISO(d);
    if (d.year) {
      const y = String(d.year).padStart(4, "0");
      if (d.month !== undefined) {
        const m = String(Number(d.month) + 1).padStart(2, "0");
        if (d.day !== undefined) return `${y}-${m}-${String(d.day).padStart(2, "0")}`;
        return `${y}-${m}`;
      }
      return y;
    }
    return d.literal || "";
  }

  function capitalizeTitle(str) {
    if (!str) return "";
    const small = new Set(["a", "an", "and", "as", "at", "but", "by", "for", "if", "in", "nor", "of", "on", "or", "per", "the", "to", "via", "vs"]);
    return String(str)
      .split(/\s+/)
      .map((w, i, arr) => {
        const lower = w.toLowerCase();
        if (i !== 0 && i !== arr.length - 1 && small.has(lower)) return lower;
        if (/[A-Z]{2,}/.test(w)) return w;
        return w.charAt(0).toUpperCase() + w.slice(1);
      })
      .join(" ");
  }

  function capitalizeName(str) {
    if (!str) return "";
    return String(str).replace(/\b([a-z])/g, (m) => m.toUpperCase());
  }

  function superCleanString(str) {
    return trimInternal(String(str || "").replace(/[^\p{L}\p{N}\s-]/gu, " "));
  }

  function removeDiacritics(str) {
    return String(str || "").normalize("NFD").replace(/[\u0300-\u036f]/g, "");
  }

  function ellipsize(str, maxLength = 80, addEllipsis = true) {
    const s = String(str || "");
    if (s.length <= maxLength) return s;
    return s.slice(0, maxLength) + (addEllipsis ? "…" : "");
  }

  function lpad(str, pad = "0", length = 2) {
    return String(str ?? "").padStart(length, pad);
  }

  function arrayUnique(arr) {
    return Array.from(new Set(Array.isArray(arr) ? arr : []));
  }

  function deepCopy(obj) {
    if (obj === null || typeof obj !== "object") return obj;
    if (typeof structuredClone === "function") {
      try {
        return structuredClone(obj);
      } catch {
        // fallback
      }
    }
    return JSON.parse(JSON.stringify(obj));
  }

  function quotemeta(str) {
    return String(str || "").replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  }

  function makeNSResolver(doc, nsResolver) {
    if (typeof nsResolver === "function") return nsResolver;
    if (nsResolver && typeof nsResolver === "object") {
      return (prefix) => nsResolver[prefix] || null;
    }
    const rootEl = doc?.documentElement;
    const defaultNS = rootEl?.namespaceURI;
    if (defaultNS && defaultNS !== "http://www.w3.org/1999/xhtml") {
      return (prefix) => (prefix === "x" || prefix === "xhtml" ? defaultNS : null);
    }
    return null;
  }

  function xpath(docOrNode, xpathExpr, nsResolver = null) {
    if (!docOrNode) return [];
    const ownerDoc = docOrNode.nodeType === 9 ? docOrNode : docOrNode.ownerDocument;
    if (!ownerDoc || typeof ownerDoc.evaluate !== "function") return [];
    try {
      const resolver = makeNSResolver(ownerDoc, nsResolver);
      const XPathResultCtor = ownerDoc.defaultView?.XPathResult || globalThis.XPathResult;
      const snapType = XPathResultCtor ? XPathResultCtor.ORDERED_NODE_SNAPSHOT_TYPE : 7;
      const result = ownerDoc.evaluate(xpathExpr, docOrNode, resolver, snapType, null);
      const out = [];
      for (let i = 0; i < result.snapshotLength; i++) {
        out.push(result.snapshotItem(i));
      }
      return out;
    } catch {
      return [];
    }
  }

  function xpathText(docOrNode, xpathExpr, nsResolver = null, separator = ", ") {
    const nodes = xpath(docOrNode, xpathExpr, nsResolver);
    if (!nodes.length) return null;
    const parts = [];
    for (const node of nodes) {
      const raw = node.nodeType === 2 ? node.nodeValue : node.textContent;
      const cleaned = trimInternal(raw);
      if (cleaned) parts.push(cleaned);
    }
    if (!parts.length) return null;
    return parts.join(separator === undefined || separator === null ? ", " : separator);
  }

  function getItemArray(doc, rootNode, matchRe, rejectRe) {
    const container = rootNode || doc;
    if (!container?.querySelectorAll) return {};
    const out = {};
    for (const a of Array.from(container.querySelectorAll("a[href]"))) {
      const href = a.href || a.getAttribute("href");
      const label = trimInternal(a.textContent);
      if (!href || !label) continue;
      if (matchRe && !matchRe.test(href)) continue;
      if (rejectRe && rejectRe.test(href)) continue;
      out[href] = label;
    }
    return out;
  }

  function parseContextObject(co, item) {
    if (!co || !item) return false;
    const params = new URLSearchParams(String(co).replace(/^\?/, ""));
    const genre = params.get("rft.genre") || "";
    const valFmt = params.get("rft_val_fmt") || "";
    if (genre === "article" || valFmt.includes("journal")) item.itemType = "journalArticle";
    else if (genre === "book" || valFmt.includes("book")) item.itemType = "book";
    else if (genre === "bookitem") item.itemType = "bookSection";
    else if (genre === "conference" || genre === "proceeding") item.itemType = "conferencePaper";
    else if (genre === "dissertation" || valFmt.includes("dissertation")) item.itemType = "thesis";
    else if (genre === "report") item.itemType = "report";
    else if (params.get("rft.jtitle")) item.itemType = "journalArticle";
    else if (params.get("rft.btitle") || params.get("rft.isbn")) item.itemType = "book";

    const title = params.get("rft.atitle") || params.get("rft.btitle") || params.get("rft.title");
    if (title) item.title = title;
    const jtitle = params.get("rft.jtitle");
    if (jtitle) item.publicationTitle = jtitle;
    if (params.get("rft.date")) item.date = params.get("rft.date");
    if (params.get("rft.volume")) item.volume = params.get("rft.volume");
    if (params.get("rft.issue")) item.issue = params.get("rft.issue");
    const spage = params.get("rft.spage");
    const epage = params.get("rft.epage");
    if (spage) item.pages = epage ? `${spage}-${epage}` : spage;
    if (params.get("rft.issn")) item.ISSN = params.get("rft.issn");
    if (params.get("rft.isbn")) item.ISBN = params.get("rft.isbn");
    if (params.get("rft.pub")) item.publisher = params.get("rft.pub");
    if (params.get("rft.place")) item.place = params.get("rft.place");

    for (const id of params.getAll("rft_id")) {
      if (/doi[:/]/i.test(id)) item.DOI = cleanDOI(id);
    }

    const auList = params.getAll("rft.au");
    const aulast = params.get("rft.aulast");
    const aufirst = params.get("rft.aufirst");
    if (aulast) {
      item.creators.push({ firstName: aufirst || "", lastName: aulast, creatorType: "author" });
    }
    for (const au of auList) {
      item.creators.push(cleanAuthor(au, "author"));
    }
    return Boolean(item.itemType);
  }

  function itemFromCSLJSON(item, csl) {
    if (!item || !csl) return item;
    const map = {
      "article-journal": "journalArticle",
      "paper-conference": "conferencePaper",
      book: "book",
      chapter: "bookSection",
      thesis: "thesis",
      report: "report",
      webpage: "webpage",
      "article-newspaper": "newspaperArticle",
      "article-magazine": "magazineArticle",
      patent: "patent",
      dataset: "dataset",
    };
    item.itemType = map[csl.type] || item.itemType || "journalArticle";
    if (csl.title) item.title = csl.title;
    if (csl["container-title"]) item.publicationTitle = csl["container-title"];
    if (csl.volume) item.volume = String(csl.volume);
    if (csl.issue) item.issue = String(csl.issue);
    if (csl.page) item.pages = String(csl.page);
    if (csl.DOI) item.DOI = cleanDOI(csl.DOI);
    if (csl.URL) item.url = csl.URL;
    if (csl.publisher) item.publisher = csl.publisher;
    if (csl.abstract) item.abstractNote = csl.abstract;
    if (csl.issued?.["date-parts"]?.[0]) {
      item.date = csl.issued["date-parts"][0].map((n, idx) => (idx > 0 ? String(n).padStart(2, "0") : String(n))).join("-");
    }
    if (Array.isArray(csl.author)) {
      for (const a of csl.author) {
        item.creators.push({
          firstName: a.given || "",
          lastName: a.family || a.literal || "",
          creatorType: "author",
        });
      }
    }
    return item;
  }

  function parseHTMLDocument(html, baseUrl) {
    const ParserCtor = globalThis.DOMParser;
    if (!ParserCtor) {
      throw new Error("当前环境缺少 DOMParser");
    }
    const parser = new ParserCtor();
    const doc = parser.parseFromString(html || "", "text/html");
    if (baseUrl && doc.head && !doc.head.querySelector("base")) {
      const base = doc.createElement("base");
      base.setAttribute("href", baseUrl);
      doc.head.insertBefore(base, doc.head.firstChild);
    }
    try {
      Object.defineProperty(doc, "URL", { value: baseUrl || doc.URL, configurable: true });
    } catch {
      // ignore if non-configurable
    }
    if (baseUrl && !doc.location) {
      try {
        Object.defineProperty(doc, "location", { value: new URL(baseUrl), configurable: true });
      } catch {
        // ignore if non-configurable or invalid URL
      }
    }
    return doc;
  }

  function sanitizeCompletedItem(raw) {
    const seen = new WeakSet();
    function cleanVal(v) {
      if (v === null || v === undefined) return v;
      const t = typeof v;
      if (t === "string" || t === "number" || t === "boolean") return v;
      if (t === "function" || t === "symbol") return undefined;
      if (typeof v.nodeType === "number" && (v.querySelectorAll || v.tagName)) {
        return undefined;
      }
      if (seen.has(v)) return undefined;
      seen.add(v);
      if (Array.isArray(v)) {
        return v.map(cleanVal).filter((x) => x !== undefined);
      }
      const out = {};
      for (const [k, val] of Object.entries(v)) {
        if (k === "complete" || k === "document") continue;
        const c = cleanVal(val);
        if (c !== undefined) out[k] = c;
      }
      return out;
    }

    const cleaned = cleanVal(raw) || {};
    if (Array.isArray(raw.attachments)) {
      cleaned.attachments = raw.attachments
        .map((att) => {
          if (!att || typeof att !== "object") return null;
          if (att.document) {
            return {
              title: att.title || att.document.title || "网页快照",
              snapshot: true,
              mimeType: att.mimeType || "text/html",
              url: att.url || att.document.URL || "",
            };
          }
          const copy = {};
          for (const [k, val] of Object.entries(att)) {
            if (k === "document" || k === "complete") continue;
            if (typeof val === "string" || typeof val === "number" || typeof val === "boolean") {
              copy[k] = val;
            }
          }
          return copy;
        })
        .filter(Boolean);
    }
    return cleaned;
  }

  function createZoteroSandbox({
    doc,
    url,
    mode = "execute",
    selectedIds = null,
    transport = {},
  }) {
    const fetchTextImpl = transport.fetchText || defaultProxyFetch;
    const importBridgeImpl = transport.importData || defaultImportBridge;
    const ensureTranslatorImpl = transport.ensureTranslator || defaultEnsureTranslator;

    const collectedItems = [];
    const debugLogs = [];
    const pendingTasks = new Set();
    let multipleItemsSnapshot = null;
    let waitCount = 0;
    let doneResolvers = [];
    let lastDoneArg;
    let detectDoneWaiters = [];

    function trackPromise(p) {
      pendingTasks.add(p);
      p.finally(() => {
        pendingTasks.delete(p);
      });
      return p;
    }

    function checkDone() {
      if (waitCount <= 0 && doneResolvers.length > 0) {
        const list = doneResolvers;
        doneResolvers = [];
        for (const r of list) r();
      }
    }

    async function performRequest(rawUrl, options = {}) {
      const absUrl = resolveURL(url || doc?.location?.href, rawUrl);
      const res = await fetchTextImpl(absUrl, options);
      if (!res || res.error) {
        throw new Error(res?.error || `请求失败: ${absUrl}`);
      }
      return {
        status: res.status || 200,
        responseURL: res.responseURL || absUrl,
        headers: res.headers || {},
        body: res.body ?? res.responseText ?? "",
        responseText: res.responseText ?? res.body ?? "",
      };
    }

    async function request(rawUrl, options = {}) {
      return trackPromise(performRequest(rawUrl, options));
    }

    async function requestText(rawUrl, options = {}) {
      const res = await request(rawUrl, options);
      return res.body;
    }

    async function requestJSON(rawUrl, options = {}) {
      const body = await requestText(rawUrl, options);
      return JSON.parse(body);
    }

    async function requestDocument(rawUrl, options = {}) {
      const res = await request(rawUrl, options);
      return parseHTMLDocument(res.body, res.responseURL || resolveURL(url, rawUrl));
    }

    function attr(docOrEl, selector, attribute, index = 0) {
      if (!docOrEl || !docOrEl.querySelectorAll) return "";
      const list = docOrEl.querySelectorAll(selector);
      const el = list[index || 0];
      if (!el) return "";
      if (attribute === "href" && el.href) return el.href;
      if (attribute === "src" && el.src) return el.src;
      return el.getAttribute(attribute) ?? el[attribute] ?? "";
    }

    function text(docOrEl, selector, index = 0) {
      if (!docOrEl || !docOrEl.querySelectorAll) return "";
      const list = docOrEl.querySelectorAll(selector);
      const el = list[index || 0];
      if (!el) return "";
      return trimInternal(el.textContent);
    }

    function innerText(docOrEl, selector, index = 0) {
      if (!docOrEl || !docOrEl.querySelectorAll) return "";
      const list = docOrEl.querySelectorAll(selector);
      const el = list[index || 0];
      if (!el) return "";
      return trimInternal(el.innerText ?? el.textContent);
    }

    class ZoteroItem {
      constructor(itemType) {
        this.itemType = itemType || "webpage";
        this.creators = [];
        this.tags = [];
        this.notes = [];
        this.attachments = [];
        this.seeAlso = [];
      }

      setExtra(key, value) {
        if (!key || value === undefined || value === null || value === "") return;
        const line = `${key}: ${String(value).trim()}`;
        if (!this.extra) {
          this.extra = line;
          return;
        }
        const lines = String(this.extra).split(/\r?\n/);
        const prefix = `${key}:`;
        const idx = lines.findIndex((l) => l.startsWith(prefix));
        if (idx >= 0) {
          lines[idx] = line;
        } else {
          lines.push(line);
        }
        this.extra = lines.join("\n");
      }

      complete() {
        const snapshot = sanitizeCompletedItem(this);
        if (!snapshot.url && url) {
          snapshot.url = url;
        }
        collectedItems.push(snapshot);
      }
    }

    const ZU = {
      xpath,
      xpathText,
      trim,
      trimInternal,
      cleanAuthor,
      cleanDOI,
      cleanISBN,
      cleanISSN,
      cleanURL,
      cleanTags,
      unescapeHTML,
      text2html,
      strToISO,
      strToDate,
      formatDate,
      capitalizeTitle,
      capitalizeName,
      superCleanString,
      removeDiacritics,
      ellipsize,
      lpad,
      arrayUnique,
      deepCopy,
      quotemeta,
      resolveURL,
      getItemArray,
      parseContextObject,
      itemFromCSLJSON,
      fieldIsValidForType: () => true,
      itemTypeExists: () => true,
      getCreatorsForType: () => ["author", "editor", "contributor"],
      doGet(urls, onDone, onDoneAll, charset) {
        const list = Array.isArray(urls) ? urls : [urls];
        const p = (async () => {
          for (const u of list) {
            const res = await performRequest(u, { method: "GET", responseCharset: charset });
            if (typeof onDone === "function") {
              await onDone(res.body, res, res.responseURL);
            }
          }
          if (typeof onDoneAll === "function") {
            await onDoneAll();
          }
        })();
        return trackPromise(p);
      },
      doPost(targetUrl, body, onDone, headers, charset) {
        const p = (async () => {
          const res = await performRequest(targetUrl, {
            method: "POST",
            body,
            headers,
            responseCharset: charset,
          });
          if (typeof onDone === "function") {
            await onDone(res.body, res, res.responseURL);
          }
        })();
        return trackPromise(p);
      },
      processDocuments(urls, processor, onDone, onError) {
        const list = Array.isArray(urls) ? urls : [urls];
        const p = (async () => {
          for (const u of list) {
            try {
              const res = await performRequest(u, { method: "GET" });
              const subDoc = parseHTMLDocument(res.body, res.responseURL);
              if (typeof processor === "function") {
                await processor(subDoc, res.responseURL);
              }
            } catch (err) {
              if (typeof onError === "function") {
                onError(err);
              }
            }
          }
          if (typeof onDone === "function") {
            await onDone();
          }
        })();
        return trackPromise(p);
      },
      HTTP: {
        request,
        doGet: (...args) => ZU.doGet(...args),
        doPost: (...args) => ZU.doPost(...args),
        processDocuments: (...args) => ZU.processDocuments(...args),
      },
    };

    const Zotero = {
      Utilities: ZU,
      Item: ZoteroItem,
      isBookmarklet: false,
      isServer: false,
      isMLZ: false,
      locale: "zh-CN",
      getHiddenPref() {
        return undefined;
      },
      debug(msg) {
        debugLogs.push(typeof msg === "string" ? msg : JSON.stringify(msg));
      },
      wait() {
        waitCount++;
      },
      done(arg) {
        if (arg !== undefined) {
          lastDoneArg = arg;
        }
        if (detectDoneWaiters.length > 0) {
          const list = detectDoneWaiters;
          detectDoneWaiters = [];
          for (const resolve of list) resolve(lastDoneArg);
        }
        if (waitCount > 0) waitCount--;
        checkDone();
      },
      monitorDOMChanges() {},
      nextItem() {},
      write() {},
      selectItems(itemsMap, callback) {
        if (mode === "preview-multiple") {
          multipleItemsSnapshot = itemsMap || {};
          if (typeof callback === "function") {
            return undefined;
          }
          return Promise.resolve(undefined);
        }
        const selected = {};
        if (itemsMap && selectedIds && Array.isArray(selectedIds)) {
          const wanted = new Set(selectedIds);
          for (const [k, v] of Object.entries(itemsMap)) {
            if (wanted.has(k)) selected[k] = v;
          }
        } else if (itemsMap) {
          Object.assign(selected, itemsMap);
        }
        if (typeof callback === "function") {
          Promise.resolve(callback(selected)).catch(() => {});
          return selected;
        }
        return Promise.resolve(selected);
      },
      loadTranslator(type) {
        const handlers = {};
        let targetTranslatorID = "";
        let inputString = "";
        let inputDoc = doc;
        let searchQuery = null;

        const instance = {
          setTranslator(id) {
            targetTranslatorID = id;
          },
          setString(str) {
            inputString = str;
          },
          setDocument(d) {
            inputDoc = d || doc;
          },
          setSearch(s) {
            searchQuery = s;
          },
          setHandler(name, fn) {
            handlers[name] = handlers[name] || [];
            handlers[name].push(fn);
          },
          getTranslators() {
            return [];
          },
          getTranslatorObject(cb) {
            const p = (async () => {
              // 轻量 RDF 翻译器对象兼容（供 Embedded Metadata 等规则调用）
              if (type === "import" && targetTranslatorID === "5e3ad958-ac79-463d-812b-a86a9235c28f") {
                const statements = [];
                const rdfObj = {
                  defaultUnknownType: "webpage",
                  itemType: "",
                  Zotero: {
                    RDF: {
                      addStatement(subject, predicate, object) {
                        statements.push({ subject, predicate, object });
                      },
                    },
                  },
                  getNodes() {
                    return statements.length > 0 ? [statements[0].subject] : [];
                  },
                  detectType() {
                    return rdfObj.itemType || rdfObj.defaultUnknownType || "webpage";
                  },
                  doImport() {
                    const item = new ZoteroItem(rdfObj.itemType || rdfObj.defaultUnknownType || "webpage");
                    for (const st of statements) {
                      const pred = String(st.predicate || "").toLowerCase();
                      const val = String(st.object || "").trim();
                      if (!val) continue;
                      if (pred.endsWith("title") && !item.title) item.title = val;
                      else if (pred.endsWith("description") && !item.abstractNote) item.abstractNote = val;
                      else if (pred.endsWith("date") && !item.date) item.date = val;
                      else if ((pred.endsWith("creator") || pred.endsWith("author")) && val) {
                        item.creators.push(cleanAuthor(val, "author"));
                      } else if (pred.endsWith("sitename") && !item.websiteTitle) {
                        item.websiteTitle = val;
                      } else if (pred.endsWith("url") && !item.url) {
                        item.url = val;
                      }
                    }
                    if (handlers.itemDone && handlers.itemDone.length > 0) {
                      for (const fn of handlers.itemDone) fn(instance, item);
                    } else {
                      item.complete();
                    }
                    if (handlers.done) {
                      for (const fn of handlers.done) fn(instance, true);
                    }
                  },
                };
                if (typeof cb === "function") await cb(rdfObj);
                return rdfObj;
              }

              const subRegistry = globalThis.__GOTERO_TRANSLATORS__ || {};
              if (targetTranslatorID && !subRegistry[targetTranslatorID]) {
                await ensureTranslatorImpl(targetTranslatorID);
              }
              const factory = targetTranslatorID ? subRegistry[targetTranslatorID] : null;
              const subRuntime = factory ? instantiateTranslator(factory) : {};
              const obj = { ...subRuntime, Zotero, ZU };
              if (typeof cb === "function") await cb(obj);
              return obj;
            })();
            return trackPromise(p);
          },
          translate() {
            const p = (async () => {
              if (type === "import") {
                const res = await importBridgeImpl({
                  data: inputString,
                  translatorID: targetTranslatorID,
                });
                const imported = Array.isArray(res?.items) ? res.items : [];
                for (const rawItem of imported) {
                  const item = new ZoteroItem(rawItem.itemType || "journalArticle");
                  Object.assign(item, rawItem);
                  if (!Array.isArray(item.creators)) item.creators = [];
                  if (!Array.isArray(item.tags)) item.tags = [];
                  if (!Array.isArray(item.notes)) item.notes = [];
                  if (!Array.isArray(item.attachments)) item.attachments = [];
                  if (!Array.isArray(item.seeAlso)) item.seeAlso = [];
                  if (handlers.itemDone && handlers.itemDone.length > 0) {
                    for (const fn of handlers.itemDone) {
                      await fn(instance, item);
                    }
                  } else {
                    item.complete();
                  }
                }
                if (handlers.done) {
                  for (const fn of handlers.done) await fn(instance, true);
                }
                return;
              }

              // web 或 search 嵌套调用
              const subRegistry = globalThis.__GOTERO_TRANSLATORS__ || {};
              if (targetTranslatorID && !subRegistry[targetTranslatorID]) {
                await ensureTranslatorImpl(targetTranslatorID);
              }
              const factory = targetTranslatorID ? subRegistry[targetTranslatorID] : null;
              if (!factory) {
                if (handlers.done) {
                  for (const fn of handlers.done) await fn(instance, false);
                }
                return;
              }
              const subRuntime = instantiateTranslator(factory);
              const beforeCount = collectedItems.length;
              if (type === "search" && typeof subRuntime.doSearch === "function") {
                await subRuntime.doSearch(searchQuery);
              } else if (typeof subRuntime.doWeb === "function") {
                await subRuntime.doWeb(inputDoc || doc, inputDoc?.URL || url);
              }
              if (handlers.itemDone && handlers.itemDone.length > 0) {
                const added = collectedItems.splice(beforeCount);
                for (const rawItem of added) {
                  const item = new ZoteroItem(rawItem.itemType);
                  Object.assign(item, rawItem);
                  for (const fn of handlers.itemDone) {
                    await fn(instance, item);
                  }
                }
              }
              if (handlers.done) {
                for (const fn of handlers.done) await fn(instance, true);
              }
            })();
            return trackPromise(p);
          },
        };
        return instance;
      },
    };
    Zotero.selctItems = Zotero.selectItems;

    function instantiateTranslator(factory) {
      return factory(
        Zotero,
        ZU,
        Zotero,
        request,
        requestText,
        requestJSON,
        requestDocument,
        attr,
        text,
        innerText
      );
    }

    async function awaitAllPending(timeoutMs = 25000) {
      const deadline = Date.now() + timeoutMs;
      while (pendingTasks.size > 0 || waitCount > 0) {
        if (Date.now() > deadline) break;
        if (pendingTasks.size > 0) {
          await Promise.allSettled(Array.from(pendingTasks));
        } else if (waitCount > 0) {
          await new Promise((resolve) => {
            const t = setTimeout(resolve, 200);
            doneResolvers.push(() => {
              clearTimeout(t);
              resolve();
            });
          });
        }
      }
    }

    return {
      Zotero,
      ZU,
      instantiateTranslator,
      awaitAllPending,
      resetDetectDone: () => {
        lastDoneArg = undefined;
        detectDoneWaiters = [];
      },
      getLastDoneArg: () => lastDoneArg,
      waitForDetectDone: (timeoutMs = 1500) => {
        if (lastDoneArg !== undefined) return Promise.resolve(lastDoneArg);
        return new Promise((resolve) => {
          const timer = setTimeout(() => resolve(lastDoneArg), timeoutMs);
          detectDoneWaiters.push((val) => {
            clearTimeout(timer);
            resolve(val);
          });
        });
      },
      getCollectedItems: () => collectedItems,
      getMultipleItems: () => multipleItemsSnapshot,
      getDebugLogs: () => debugLogs,
    };
  }

  root.__GOTERO_SHIM__ = {
    createZoteroSandbox,
    parseHTMLDocument,
    trimInternal,
    cleanAuthor,
    cleanDOI,
    cleanISBN,
    cleanISSN,
    parseContextObject,
    xpath,
    xpathText,
  };
})(globalThis);
