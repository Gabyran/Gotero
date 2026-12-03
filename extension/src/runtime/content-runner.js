// 注入当前网页的执行器：依赖 zotero-shim.js、snapshot.js 与按 URL 命中的静态识别规则文件。

(function (root) {
  function extractPageFallbackTitle(doc) {
    if (!doc) return "";
    const selectors = [
      'meta[name="citation_title"]',
      'meta[property="og:title"]',
      'meta[name="dc.title"]',
      'meta[name="DC.Title"]',
      "h1",
    ];
    for (const sel of selectors) {
      const el = doc.querySelector(sel);
      if (!el) continue;
      const val = el.tagName === "META" ? el.getAttribute("content") : el.textContent;
      const cleaned = String(val || "").replace(/\s+/g, " ").trim();
      if (cleaned) return cleaned;
    }
    return String(doc.title || "").trim();
  }

  async function detectCurrentPage({ candidateIds = [], doc = globalThis.document, url = globalThis.location?.href } = {}) {
    const shim = root.__GOTERO_SHIM__;
    const registry = root.__GOTERO_TRANSLATORS__ || {};
    const pageTitle = extractPageFallbackTitle(doc);

    for (const id of candidateIds) {
      const factory = registry[id];
      if (!factory) continue;
      const sandbox = shim.createZoteroSandbox({ doc, url, mode: "preview-multiple" });
      let instance;
      try {
        instance = sandbox.instantiateTranslator(factory);
      } catch {
        continue;
      }
      if (typeof instance.detectWeb !== "function") continue;

      let detected = false;
      try {
        sandbox.resetDetectDone();
        const ret = await instance.detectWeb(doc, url);
        if (ret !== undefined) {
          detected = ret;
        } else {
          detected = sandbox.getLastDoneArg();
          if (detected === undefined) {
            detected = await sandbox.waitForDetectDone(1200);
          }
        }
      } catch {
        detected = false;
      }
      if (!detected) continue;

      if (detected === "multiple") {
        try {
          await Promise.race([
            Promise.resolve(instance.doWeb(doc, url)),
            new Promise((r) => setTimeout(r, 3000)),
          ]);
        } catch {
          // 忽略预览中断错误
        }
        const multiMap = sandbox.getMultipleItems();
        if (multiMap && Object.keys(multiMap).length > 0) {
          const items = Object.entries(multiMap).map(([idKey, title]) => ({
            id: idKey,
            title: String(title || idKey).replace(/\s+/g, " ").trim(),
          }));
          return {
            matched: true,
            translatorId: id,
            label: instance.meta?.label || id,
            itemType: "multiple",
            title: pageTitle,
            url,
            items,
          };
        }
        continue;
      }

      return {
        matched: true,
        translatorId: id,
        label: instance.meta?.label || id,
        itemType: String(detected),
        title: pageTitle,
        url,
        items: [],
      };
    }

    return {
      matched: false,
      translatorId: "",
      label: "",
      itemType: "webpage",
      title: pageTitle,
      url,
      items: [],
    };
  }

  async function executeCapture({
    translatorId = "",
    selectedIds = null,
    saveSnapshot = false,
    doc = globalThis.document,
    url = globalThis.location?.href,
    transport = {},
  } = {}) {
    const shim = root.__GOTERO_SHIM__;
    const registry = root.__GOTERO_TRANSLATORS__ || {};
    const snapshotApi = root.__GOTERO_SNAPSHOT__;

    let snapshot = null;
    if (saveSnapshot && snapshotApi?.capturePageSnapshot) {
      snapshot = await snapshotApi.capturePageSnapshot(doc, { url, title: doc?.title });
    }

    if (translatorId && registry[translatorId]) {
      const sandbox = shim.createZoteroSandbox({
        doc,
        url,
        mode: "execute",
        selectedIds,
        transport,
      });
      const instance = sandbox.instantiateTranslator(registry[translatorId]);
      if (typeof instance.doWeb === "function") {
        await instance.doWeb(doc, url);
        await sandbox.awaitAllPending();
      }
      const items = sandbox.getCollectedItems();
      if (items.length > 0) {
        return {
          mode: "items",
          translatorId,
          translatorLabel: instance.meta?.label || translatorId,
          url,
          title: doc?.title || items[0]?.title || url,
          items,
          snapshot,
        };
      }
    }

    // 兜底：无匹配规则或规则未解析出条目时，上传当前页面 HTML + URL 由 Gotero internal/webcapture 处理
    return {
      mode: "webcapture",
      translatorId: "",
      translatorLabel: "",
      url,
      title: doc?.title || url,
      html: doc?.documentElement?.outerHTML || "",
      items: [],
      snapshot,
    };
  }

  root.__GOTERO_RUNNER__ = {
    detectCurrentPage,
    executeCapture,
    extractPageFallbackTitle,
  };

  root.__GOTERO_EXEC_TASK__ = async function (task) {
    if (!task || typeof task !== "object") {
      throw new Error("无效的执行任务");
    }
    if (task.action === "detect") {
      return detectCurrentPage({ candidateIds: task.candidateIds || [] });
    }
    if (task.action === "execute") {
      return executeCapture({
        translatorId: task.translatorId || "",
        selectedIds: task.selectedIds || null,
        saveSnapshot: Boolean(task.saveSnapshot),
      });
    }
    throw new Error(`未知任务类型: ${task.action}`);
  };
})(globalThis);
